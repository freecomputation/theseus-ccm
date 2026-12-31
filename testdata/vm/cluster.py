"""Run three isolated QEMU guests on a private Ethernet hub. Linux amd64 only."""
import asyncio
import json
import lzma
import os
from pathlib import Path
import struct
import subprocess
import tempfile

from cold import CODE, IDENTITY, expected, initramfs

MEMBERS = ",".join(f"n{i}=http://10.77.0.{i}:2380" for i in range(1, 4))
INIT = """#!/bin/busybox sh
set -e
/bin/busybox --install -s /bin
export PATH=/bin GOMAXPROCS=2
mount -t proc proc /proc
mount -t sysfs sysfs /sys
mount -t devtmpfs devtmpfs /dev
stty -echo
for m in failover net_failover virtio_net virtio_blk; do insmod /$m.ko; done
ip addr add 10.77.0.$member/24 dev eth0
ip link set eth0 up
ip link set lo up
mount -t ext4 /dev/vda /data
ip=10.77.0.$member
/etcd --name=n$member --data-dir=/data/member --listen-client-urls=http://127.0.0.1:2379 --advertise-client-urls=http://127.0.0.1:2379 --initial-advertise-peer-urls=http://$ip:2380 --listen-peer-urls=http://$ip:2380 --initial-cluster=@MEMBERS@ --heartbeat-interval=600 --election-timeout=6000 --snapshot-count=500 --auto-compaction-mode=revision --auto-compaction-retention=1000 --log-level=warn > /tmp/etcd.log 2>&1 &
echo BOOTED
set +e
while read -r command; do eval "$command"; echo RC=$?; done
sleep 3600
""".replace("@MEMBERS@", MEMBERS)


def make_image(worker):
    files = {"bin/busybox": Path(os.environ["BUSYBOX"]).read_bytes(),
             "etcd": Path(os.environ["ETCD"]).read_bytes(),
             "init": INIT.encode(), "worker": worker, "program": CODE}
    for lib in ("/lib64/ld-linux-x86-64.so.2", "/lib/x86_64-linux-gnu/libc.so.6"):
        files[lib[1:]] = Path(lib).read_bytes()
    for mod in ("failover", "net_failover", "virtio_net", "virtio_blk"):
        path, = Path(os.environ["MODULES"]).rglob(mod + ".ko.xz")
        files[mod+".ko"] = lzma.decompress(path.read_bytes())
    return initramfs(files, ("bin", "sys", "data", "lib", "lib64", "lib/x86_64-linux-gnu"))


class Guest:
    def __init__(self, number, base, peers):
        self.number, self.base, self.peers = number, base, peers
        self.disk = base / f"disk{number}"
        self.connected = True
        self.socket = self.proc = None
        subprocess.run([os.environ.get("MKFS", "mkfs.ext4"), "-q", "-F",
                        str(self.disk), "384M"], check=True)

    async def ethernet(self, reader, writer):
        self.socket = writer
        try:
            while True:
                size = await reader.readexactly(4)
                count, = struct.unpack(">I", size)
                if count > 65536:
                    raise ValueError(count)
                frame = await reader.readexactly(count)
                for peer in self.peers:
                    if (self.connected and peer is not self and peer.connected
                            and peer.socket and not peer.socket.is_closing()):
                        peer.socket.write(size+frame)
        except (asyncio.IncompleteReadError, ConnectionError):
            pass
        finally:
            writer.close()
            if self.socket is writer:
                self.socket = None

    async def start(self):
        server = await asyncio.start_server(self.ethernet, "127.0.0.1", 0)
        port = server.sockets[0].getsockname()[1]
        try:
            cmd = [os.environ.get("QEMU", "qemu-system-x86_64"), "-machine", "pc,accel=tcg",
                   "-cpu", "max", "-m", "384", "-no-reboot", "-display", "none",
                   "-monitor", "none", "-serial", "stdio", "-kernel", os.environ["KERNEL"],
                   "-initrd", str(self.base/"initrd"), "-append",
                   f"console=ttyS0 quiet panic=1 rdinit=/init member={self.number}",
                   "-netdev", f"socket,id=v,connect=127.0.0.1:{port}",
                   "-device", f"virtio-net-pci,netdev=v,mac=52:54:00:77:00:0{self.number}",
                   "-drive", f"file={self.disk},format=raw,if=virtio"]
            self.proc = await asyncio.create_subprocess_exec(
                *cmd, stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.STDOUT)
            await asyncio.wait_for(self.read("BOOTED"), 180)
            print("booted", self.number)

        finally:
            server.close()

    async def read(self, prefix):
        lines = []
        while True:
            raw = await self.proc.stdout.readline()
            if not raw:
                raise RuntimeError((self.number, lines[-12:]))
            line = raw.decode(errors="replace").strip()
            if line.startswith(prefix):
                return lines, line
            if "panic" in line:
                print(self.number, line)
            lines.append(line)

    async def sh(self, command, check=True):
        self.proc.stdin.write((command+"\n").encode())
        await self.proc.stdin.drain()
        lines, status = await asyncio.wait_for(self.read("RC="), 30)
        if check and status != "RC=0":
            raise RuntimeError((self.number, command, lines, status))
        return "\n".join(lines)

    async def kill(self):
        if self.proc and self.proc.returncode is None:
            self.proc.kill()
            await self.proc.wait()


async def main():
    with tempfile.TemporaryDirectory() as directory:
        base = Path(directory)
        subprocess.run(["go", "build", "-ldflags=-s -w", "-o", str(base/"worker"),
                        "./cmd/theseus-ccm"], check=True,
                       env=dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH="amd64"))
        (base/"initrd").write_bytes(make_image((base/"worker").read_bytes()))
        guests = []
        try:
            for number in range(1,4):
                guests.append(Guest(number, base, guests))
            await asyncio.gather(*(g.start() for g in guests))
            await trial(guests)
        finally:
            await asyncio.gather(*(g.kill() for g in guests))


async def configure(g, fast=False):
    cfg = dict(endpoint="http://127.0.0.1:2379", node=f"n{g.number}",
               id=IDENTITY.hex(), budget=333 if fast else 10, ttl_seconds=12,
               interval_ms=0 if fast else 400)
    await g.sh(f"echo '{json.dumps(cfg)}' >/tmp/config")


async def start_worker(g):
    await g.sh("/worker cluster run /tmp/config </dev/null >/tmp/w 2>&1 & echo $! >/tmp/pid")


async def status(g):
    text = await g.sh("/worker cluster status /tmp/config", False)
    for line in text.splitlines():
        if line.startswith('{"halted"'):
            v = json.loads(line)
            if v["steps"] >= 2 and bytes.fromhex(v["snapshot"]) != expected(v["steps"]):
                raise RuntimeError(("wrong machine state", v))
            return v
    return None


async def wait_for(g, test, label, seconds=180):
    end = asyncio.get_running_loop().time()+seconds
    last = None
    while asyncio.get_running_loop().time() < end:
        last = await status(g)
        if last and test(last):
            print(label, last["owner"], "steps", last["steps"], "revision", last["revision"])
            return last
        await asyncio.sleep(1)
    print(await g.sh("tail -4 /tmp/etcd.log; cat /tmp/w; echo", False))
    raise RuntimeError((label, last))


async def trial(guests):
    await asyncio.gather(*(configure(g) for g in guests))
    first = guests[0]
    for i in range(35):
        result = await first.sh("/worker cluster seed /tmp/config /program; echo seeded=$?")
        if "seeded=0" in result or "seeded=12" in result:
            break
        await asyncio.sleep(2)
    await wait_for(first, lambda v: v["steps"] == 0, "seeded")
    await asyncio.gather(*(start_worker(g) for g in guests))
    v = await wait_for(first, lambda s: s["steps"] > 0 and s["owner"], "owner")
    old = guests[int(v["owner"][1:])-1]
    old.connected = False
    peers = [g for g in guests if g is not old]
    w = await wait_for(peers[0], lambda s: s["owner"] and s["owner"] != v["owner"]
                       and s["steps"] > v["steps"]+10, "replacement after partition")
    if await status(old) is not None:
        raise RuntimeError("isolated member returned a linearizable read")
    old.connected = True
    await wait_for(old, lambda s: s["steps"] > w["steps"], "former owner caught up")
    active = await wait_for(peers[0], lambda s: s["owner"], "before VM death")
    victim = guests[int(active["owner"][1:])-1]
    await victim.kill()
    live = [g for g in guests if g is not victim]
    w = await wait_for(live[0], lambda s: s["owner"] and s["owner"] != active["owner"]
                       and s["steps"] > active["steps"]+10, "replacement after VM death")
    live[0].connected = False
    await asyncio.sleep(13)
    reads = await asyncio.gather(*(status(g) for g in live))
    if any(reads):
        raise RuntimeError(("read succeeded without quorum", reads))
    print("no quorum: both reads unavailable")
    live[0].connected = True
    recovered = await wait_for(live[0], lambda s: s["steps"] > w["steps"], "quorum restored")
    if recovered["halted"]:
        raise RuntimeError("trial halted too early")
    await asyncio.gather(*(g.kill() for g in live))
    print("cold restarting all three persistent disks")
    await asyncio.gather(*(g.start() for g in guests))
    await asyncio.gather(*(configure(g, True) for g in guests))
    await wait_for(first, lambda s: s["steps"] >= recovered["steps"]
                   and int(s["revision"]) >= int(recovered["revision"]), "durable restart")
    await asyncio.gather(*(start_worker(g) for g in guests))
    for g in guests:
        await wait_for(g, lambda s: s["halted"] and s["steps"] == 4003 and not s["owner"],
                       f"member {g.number} final")
    print("PASS: replicated handoff, partition, VM loss, no quorum and full cold restart")


if __name__ == "__main__":
    asyncio.run(main())

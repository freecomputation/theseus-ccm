"""Two isolated boots. Only canonical state and the fixed program cross boots."""
import hashlib
import os
from pathlib import Path
import re
import struct
import subprocess
import tempfile

CODE = bytes.fromhex("010003e8 01010001 02020000 04030200 03000100 05000002 07000000")
IDENTITY = bytes.fromhex("00112233445566778899aabbccddeeff")


def expected(steps):
    # Independent closed-form control flow for this one test program.
    n, phase = divmod(min(steps - 2, 4000), 4)
    terms = range(1000, 1000 - n, -1)
    total = check = 0
    for i in terms:
        total += i
        check ^= total
    if phase >= 1:
        total += 1000 - n
    if phase >= 2:
        check ^= total
    r0 = 1000 - n - int(phase == 3)
    head = b"TCCM0001" + hashlib.sha256(CODE).digest() + IDENTITY
    head += struct.pack(">QII4Q", steps, 6 if n == 1000 else 2 + phase,
                        int(steps == 4003), r0, 1, total, check)
    return head + hashlib.sha256(head).digest()


def initramfs(files, extra_dirs=()):
    buf = bytearray()

    def pad():
        buf.extend(bytes(-len(buf) % 4))

    def entry(name, mode, data=b""):
        fields = (len(buf)+1, mode, 0, 0, 1, 0, len(data),
                  0, 0, 0, 0, len(name)+1, 0)
        buf.extend(("070701" + "".join("%08x" % v for v in fields) + name).encode()+b"\0")
        pad()
        buf.extend(data)
        pad()

    for directory in ("dev", "proc", "run", "tmp", *extra_dirs):
        entry(directory, 0o40755)
    for name, data in files.items():
        entry(name, 0o100700, data)
    entry("TRAILER!!!", 0)
    return buf


def boot(tmp, files, name):
    archive = tmp / "initrd"
    archive.write_bytes(initramfs(files))
    cmd = [os.environ.get("QEMU", "qemu-system-x86_64"), "-machine", "pc,accel=tcg",
           "-cpu", "max", "-m", "384", "-no-reboot", "-nic", "none", "-display", "none",
           "-monitor", "none", "-serial", "stdio", "-kernel", os.environ["KERNEL"],
           "-initrd", str(archive), "-append", "console=ttyS0 quiet panic=1 rdinit=/init"]
    # The serial console is output-only. Leave the caller's input untouched.
    output = subprocess.run(cmd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                            stderr=subprocess.STDOUT, check=True, timeout=180).stdout
    print(output.decode(errors="replace"), flush=True)
    matches = re.findall(rb"CCM-SNAPSHOT=([a-f0-9]{272})", output)
    if len(matches) != 1 or output.count(b"\nPASS") < 2 or b"Kernel panic" in output:
        raise RuntimeError("guest tests or checkpoint publication failed")
    value = bytes.fromhex(matches[0].decode())
    if "RESULTS" in os.environ:
        (Path(os.environ["RESULTS"]) / name).write_bytes(value)
    return value


def main():
    with tempfile.TemporaryDirectory() as directory:
        tmp = Path(directory)
        files = {"run/program": CODE}
        for name, args, pkg in [
            ("init", ["build"], "./testdata/vm/init_linux.go"),
            ("worker", ["build"], "./cmd/theseus-ccm"),
            ("tests", ["test", "-c"], "."),
            ("scheduler-tests", ["test", "-c"], "./cmd/theseus-ccm"),
        ]:
            subprocess.run(["go", *args, "-ldflags=-s -w", "-o", str(tmp/name), pkg],
                           env=dict(os.environ, GOOS="linux", GOARCH="amd64", CGO_ENABLED="0"),
                           check=True)
            files[name] = (tmp/name).read_bytes()
        state = boot(tmp, files, "first")
        if state != expected(777):
            raise RuntimeError("wrong first checkpoint")
        files["run/state"] = state
        if boot(tmp, files, "last") != expected(4003):
            raise RuntimeError("wrong final checkpoint")
        print("PASS: two cold boots, 777 -> 4003, all 136 bytes matched")


if __name__ == "__main__":
    main()

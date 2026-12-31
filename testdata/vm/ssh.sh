#!/usr/bin/env bash
# Linux test only. Temporary non-root loopback server, ephemeral keys, no user config.
set -euo pipefail
umask 077
test "$(id -u)" -ne 0 || { echo "Run as an ordinary user" >&2; exit 1; }
# Keep the authorized key under a private home for sshd's path checks.
d=$(mktemp -d "$HOME/.ccm-ssh.XXXXXXXX")
pid=
cleanup() {
 if [[ -n $pid ]]; then kill "$pid" 2>/dev/null || true; wait "$pid" || true; fi
 rm -rf -- "$d"
}
trap cleanup EXIT
for arch in amd64 arm64 386 s390x; do
 GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o "$d/$arch" ./cmd/theseus-ccm
done
for cpu in aarch64 i386 s390x; do
 ln -s "$(command -v "qemu-$cpu")" "$d/qemu-$cpu"
done
export PYTHONPATH="$PWD/testdata/vm"
cd "$d"
mkdir machine
python3 - <<'PY'
from cold import CODE, expected, Path
Path("machine/program").write_bytes(CODE)
Path("machine/state").write_bytes(expected(777))
PY
for k in server client; do ssh-keygen -q -t ed25519 -N '' -f "$k"; done
port=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
echo "[127.0.0.1]:$port $(cat server.pub)" >known
cat >sshd.conf <<CONF
ListenAddress 127.0.0.1
Port $port
HostKey $d/server
AuthorizedKeysFile $d/client.pub
PidFile $d/sshd.pid
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM no
DisableForwarding yes
PermitTTY no
ForceCommand $d/worker
CONF
cat >client.conf <<CONF
Host lost arm intel ibm
  HostName 127.0.0.1
  Port $port
  User $(id -un)
  IdentitiesOnly yes
  IdentityFile $d/client
  UserKnownHostsFile $d/known
  GlobalKnownHostsFile /dev/null
CONF
cat >ssh <<SH
#!/bin/sh
echo "\$@" >>"$d/calls"
exec /usr/bin/ssh -F "$d/client.conf" "\$@" 2>>"$d/err"
SH
cat >worker <<SH
#!/bin/sh
set -eu
cd "$d"
echo job >> jobs
i=\$(wc -l < jobs)
cat > input.\$i
case \$i in
 1) ./amd64 slice < input.1 > dropped; exit 1 ;;
 2) ./qemu-aarch64 ./arm64 slice < input.2 > result.2 ;;
 3) ./qemu-i386 ./386 slice < input.3 > result.3 ;;
 4) ./qemu-s390x ./s390x slice < input.4 > result.4 ;;
 *) exit 1 ;;
esac
cat result.\$i
SH
chmod 700 ssh worker
/usr/sbin/sshd -D -e -f "$d/sshd.conf" >log 2>&1 &
pid=$!
: >hosts
# Pause on an empty inventory, then publish four aliases atomically.
(sleep .5; printf 'lost\narm\nintel\nibm\n' >new; mv new hosts) &
PATH="$d:$PATH" timeout 45 ./amd64 run machine 1200 hosts || { cat log err; exit 1; }
cmp input.1 input.2
cmp dropped result.2
python3 - <<'PY'
from cold import Path, expected
for i, steps in [(2,1977),(3,3177),(4,4003)]:
    if Path(f"result.{i}").read_bytes()[32:] != expected(steps):
        raise RuntimeError(f"wrong reply at {steps}")
if Path("machine/state").read_bytes() != expected(4003):
    raise RuntimeError("wrong committed result")
if [s.split()[-3] for s in Path("calls").read_text().splitlines()] != ["lost","arm","intel","ibm"]:
    raise RuntimeError("unexpected dispatch order")
print("PASS: lost reply replayed exactly, ARM64 -> i386 -> s390x, step 4003")
PY

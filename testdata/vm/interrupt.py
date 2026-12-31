"""Force termination while a worker owns a live transaction on Linux."""
import fcntl
from pathlib import Path
import subprocess
import sys
import tempfile
import time

with tempfile.TemporaryDirectory() as d:
    root = Path(d)
    exe = str(Path(sys.argv[1]).resolve())
    (root / "program").write_bytes(bytes.fromhex("01000001 05000001 07000000"))
    subprocess.run([exe, "init", d, "01"*16], check=True)
    for i in range(10):
        before = (root / "state").read_bytes()
        p = subprocess.Popen([exe, "resume", d, str(2**60)])
        try:
            deadline = time.monotonic() + 10
            with (root / "lock").open("rb") as f:
                while True:
                    time.sleep(0.01)
                    if p.poll() is not None or time.monotonic() > deadline:
                        raise RuntimeError("worker did not hold the lock")
                    try:
                        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    except BlockingIOError:
                        break
                    fcntl.flock(f, fcntl.LOCK_UN)
            if subprocess.run([exe, "resume", d, "1"], timeout=10).returncode != 1:
                raise RuntimeError("second writer admitted")
        finally:
            p.kill()
            p.wait(timeout=10)
        if (root / "state").read_bytes() != before:
            raise RuntimeError("uncommitted state leaked")
        if subprocess.run([exe, "resume", d, "17"], timeout=10).returncode != 10:
            raise RuntimeError("lock remained held")
        if int.from_bytes((root / "state").read_bytes()[56:64], "big") != (i+1)*17:
            raise RuntimeError("wrong recovery step")
    print("PASS 10 forced terminations, 10 contended writes, 10 recoveries")

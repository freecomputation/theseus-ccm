"""Kill a continuous Linux coordinator during normal publication, then restart."""
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time

from cold import CODE, IDENTITY, expected

exe = str(Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory() as d:
    root = Path(d)
    (root / "program").write_bytes(CODE)
    subprocess.run([exe, "init", d, IDENTITY.hex()], check=True)

    def steps():
        return int.from_bytes((root / "state").read_bytes()[56:64], "big")

    previous = 0
    for i in range(10):
        # 1,000 additions, budget one. Every instruction is a checkpoint.
        with subprocess.Popen([exe, "run", d, "1"]) as process:
            try:
                deadline = time.monotonic() + 5
                while steps() < previous + 7:
                    if process.poll() is not None or time.monotonic() > deadline:
                        raise RuntimeError("coordinator did not progress")
                process.send_signal(signal.SIGKILL)
            finally:
                process.kill()
            if process.wait(timeout=5) != -signal.SIGKILL:
                raise RuntimeError("coordinator exited before cut")
        visible = steps()
        subprocess.run([exe, "recover", d], check=True)
        recovered = steps()
        if recovered not in (visible, visible+1) or recovered <= previous:
            raise RuntimeError("generation skipped or rolled back")
        if (root / "state").read_bytes() != expected(recovered):
            raise RuntimeError("inconsistent recovery")
        previous = recovered
    subprocess.run([exe, "run", d, "111"], check=True, timeout=15)
    if (root / "state").read_bytes() != expected(4003):
        raise RuntimeError("wrong final state")
    print("PASS: 10 coordinator deaths, monotonic recovery, exact step 4003")

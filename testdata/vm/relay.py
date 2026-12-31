"""Linux user-mode emulation after importing the NetBSD checkpoint."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from cold import CODE, expected


def main():
    with tempfile.TemporaryDirectory() as d:
        root = Path(d)
        state = root / "state"
        state.write_bytes(Path(sys.argv[1]).read_bytes())
        (root / "program").write_bytes(CODE)
        steps = 2156
        if state.read_bytes() != expected(steps):
            raise ValueError("expected the 2156-step NetBSD fixture")
        for arch, emulator, budget in (("arm64", "aarch64", 333),
                                       ("386", "i386", 444),
                                       ("s390x", "s390x", 1070)):
            exe = root / arch
            subprocess.run(["go", "build", "-o", str(exe), "./cmd/theseus-ccm"],
                           env=dict(os.environ, GOOS="linux", GOARCH=arch, CGO_ENABLED="0"),
                           check=True)
            p = subprocess.run(["qemu-"+emulator, str(exe), "resume", d, str(budget)],
                               timeout=30)
            steps += budget
            if p.returncode != (0 if steps == 4003 else 10) or state.read_bytes() != expected(steps):
                raise RuntimeError(f"{arch} failed at {steps}, status {p.returncode}")
            print(f"PASS {arch} step {steps}")


if __name__ == "__main__":
    main()

"""Replay the portable fixture through a fresh binary worker per slice."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys

if len(sys.argv) != 2:
    raise SystemExit("usage: python3 testdata/handoff.py PATH_TO_WORKER")

case = json.loads(Path(__file__).with_suffix(".json").read_text())
program = bytes.fromhex(case["program"])
initial = b"TCCM0001" + sha256(program).digest() + bytes.fromhex(case["id"]) + bytes(48)
state = initial + sha256(initial).digest()

for item in case["slices"]:
    budget = item["budget"].to_bytes(8, "big")
    request = b"TCCMW001" + budget + state + program
    reply = subprocess.run([sys.argv[1], "slice"], input=request, stdout=subprocess.PIPE,
                           timeout=10, check=True).stdout
    if reply != sha256(request).digest() + bytes.fromhex(item["checkpoint"]):
        raise SystemExit(f"unexpected reply for budget {item['budget']}")
    state = reply[32:]

print(sha256(state).hexdigest())

# Standalone operation of theseus-ccm

For automatic coordinator replacement see [replicated operation](ownership.md).

A **coordinator** owns one private local directory and holds its exclusive
lock for the entire run. **Executors** evaluate bounded arithmetic slices.
A worker receives program bytes and a portable state. It cannot commit
through the protocol. An unreachable machine can be replaced between slices
without transferring an open file, process image or disk lock.

## Commands

Build the same Go executable for each participant's native OS and CPU.
The Go library has no external module dependencies. Only remote execution
requires an existing OpenSSH client and configured SSH accounts. All paths
below are relative to the caller unless absolute.

| Invocation | Behavior |
| --- | --- |
| `theseus-ccm init DIR ID` | Create generation zero in an existing private directory holding a validated program. ID is 32 hex digits. |
| `theseus-ccm resume DIR N` | Recover and execute one positive, unsigned 64-bit instruction budget. |
| `theseus-ccm recover DIR` | Reconcile journal and export without executing any instructions. |
| `theseus-ccm run DIR N` | Repeatedly execute locally and commit until halted or interrupted. |
| `theseus-ccm run DIR N FILE` | Use the authorized executor inventory in FILE. |
| `theseus-ccm slice` | Read a single binary work request on stdin and write its reply to stdout. |

For run and slice, N ranges from 1 through 10,000,000. A YIELD ends
the current slice. In run mode the next slice can begin immediately on a
different executor. Use resume for externally paced intermittent work.
A halted run is idempotent. Interrupt or terminate a running coordinator
to stop scheduling. An in-flight local slice can take up to its budget
to stop. An interrupted publication may finish before exit.

Exit 0 means success. Exit 10 means a suspended resume or graceful
cancellation. Exit 1 indicates failure, including lock contention, a missing
file or invalid state. Exit 64 indicates invalid arguments. Consult the
Go API for error details. Discard returned state on error. A publication
error leaves the outcome unknown. Call recover before inspecting the
exported state. Never retry init as an automatic recovery action.

## Retrying a scheduled slice

For a queue that can deliver a job twice, capture the input once with
`Recover`. Save its 136-byte snapshot and budget with the job. Restore
the input with `Program.Restore` and reuse that budget on every retry.

```go
next, err := ccm.ResumeIf(dir, input, budget)
```

The worker recovers, compares the entire input and commits under one lock.
`ccm.ErrStale` means the input no longer matches. Reconcile the current
state before scheduling new work. A mismatch alone cannot tell you which
job advanced it. A retry with a fresh input is a new job. Plain `Resume`
always requests the next slice.

The [meter example](../example_test.go) drops each reply and retries the
same job. Run it with
`go test -run '^ExampleResumeIf$' -v .`.

## Start and restart

Work as an ordinary user in a checkout with a built worker and no
existing `run` directory. This example uses the ID of the recorded
experiment. Choose a fresh 16-byte ID for each independent computation.

```sh
(
  set -eu
  mkdir -m 700 run
  python3 - <<'PY'
import json
from pathlib import Path
case = json.loads(Path("testdata/handoff.json").read_text())
Path("run/program").write_bytes(bytes.fromhex(case["program"]))
PY
  ./theseus-ccm init run 00112233445566778899aabbccddeeff
  rc=0
  ./theseus-ccm resume run 777 || rc=$?
  test "$rc" -eq 10
  ./theseus-ccm run run 333
)
```

To resume after reboot, configure the host process manager to invoke the
same run command against the same directory. The optional Linux user unit
in [examples](../examples/theseus-ccm.service) expects the binary under
`~/.local/bin` and an initialized directory at `~/.local/state/theseus-ccm`.
It retries failures with rate limiting and stops on normal completion.
Use a BSD supervisor or Windows scheduled task with the same arguments
on those systems. The executable never installs itself or enables a service.

## Automatic host handoff

Use a dedicated unprivileged account on each authorized host. Install the
matching executable on its noninteractive PATH. Configure SSH aliases,
host keys and authentication separately. Restrict the account to the
fixed command `theseus-ccm slice` with no forwarding or PTY. Send no shell
startup output on stdout. The entire computation is visible to each worker.
Use workers you trust with these data. Both coordinators replay each
successful proposal locally and compare the complete state before
publication. A wrong register, early stop or incorrect halt fails the
comparison. This costs an extra evaluation, including for a local worker.
Use `resume` for a single local evaluation.

Create a private plain-text inventory outside DIR. For example, the
following configuration prefers rotating through two SSH aliases and the
coordinator itself.

```text
lab-a
lab-b
local
```

```sh
./theseus-ccm run run 100000 ./hosts
```

The alias local is reserved. Omit it to require remote execution.
Host names may contain ASCII letters, digits, underscores, hyphens and
dots and cannot start with a hyphen. Blank lines and full-line comments
beginning with # are ignored. The file limit is 16 KiB. Publish updates
with a same-directory rename. The coordinator rereads the inventory
between slices and retry rounds. Removing a peer affects subsequent
rounds. It does not revoke a request already dispatched.

Each request uses one SSH process, a 30-second deadline, batch mode,
strict host key checking and no connection sharing. Failed requests
advance to the next executor using the same candidate input. A failed
round or empty inventory waits 1, 2, 4, 8, 16, then 30 seconds between
checks. A missing or malformed inventory stops the run. Use an empty
file to pause. No network enumeration or peer solicitation occurs.

## Binary protocol

Send one request to `theseus-ccm slice` and close stdin. Integers are
big-endian. Each request occupies 152 bytes plus the [program](machine.md#program).

| Stream | Fields in order |
| --- | --- |
| stdin | ASCII `TCCMW001`, 8-byte budget (1–10,000,000), 136-byte checkpoint, program through EOF |
| stdout | 32-byte SHA-256 of the entire request, 136-byte successor checkpoint |

Require exit 0 and exactly 168 reply bytes. The digest identifies the
request. SSH supplies peer authentication. See the [checkpoint layout](machine.md#checkpoint).

The [host example](../testdata/handoff.py) reads a [test vector](../testdata/handoff.json).
Decode the program, ID and checkpoints from hex. Start at step zero and
use each checkpoint as the input to the next request. Each worker exits
after one reply. The host chooses the next worker and owns publication.
Verify the request digest and complete result before committing.
Go hosts can call `Program.VerifySlice` to replay a proposed transition.
Publish only while the request's input remains current. An identical
reply to a repeated request must not advance the computation twice.

The three replies decode as follows. The last budget exceeds the
remaining instruction count.

| Budget | Steps | PC | Registers in order | Halted |
| ---: | ---: | ---: | --- | --- |
| 777 | 777 | 5 | 806, 1, 175279, 90855 | No |
| 1379 | 2156 | 4 | 462, 1, 394009, 317982 | No |
| 5000 | 4003 | 6 | 0, 1, 500500, 207088 | Yes |

## Limits and recovery

There is one publication authority. A lost reply may repeat pure
arithmetic, while only one successor is committed. The same program must
remain in place for the entire session. Never use two independently copied
directories as active coordinators. Standalone mode relies on the local
disk and a separate backup. A coordinator with no available workers waits.

To relocate the coordinator, disable automatic restarts, stop it, run
recover successfully and copy only program and state into an empty
private directory on the destination. Confirm the ID and counter before
resuming. Retain the source offline. Never mix old workers with a
journal-enabled directory. A previous version can modify state without
updating the journal.

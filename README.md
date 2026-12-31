# theseus-ccm

Continuous Computation Machine is a backend experiment in preserving a
computation across changes of process, kernel and hardware. No desktop,
dashboard, network listener or privileged service is required.

## Milestone 3 — replicated ownership

Three candidate processes can now share one computation through an existing
three-voter etcd cluster. One holds a temporary lease. Every checkpoint
transaction checks that ownership and the exact input revisions still hold.
If the coordinator disappears, a surviving candidate resumes automatically
after lease expiry. Without quorum the cluster cannot commit a successor.

[Deployment and safety model](docs/ownership.md) · [Failure experiments](docs/milestone-3.md)

```sh
# Once, using a private config and an unused computation ID
./theseus-ccm cluster seed cluster.json run/program

# On each host, using that host's configuration
./theseus-ccm cluster run cluster.json

# From a separate process
./theseus-ccm cluster status cluster.json
```

Use a private configuration per host, a shared ID and a single trusted
cluster. The [loopback example](examples/cluster.json) assumes an isolated
local gateway. Never point candidates for one ID at independent clusters.
Ordinary local execution and SSH worker rotation do not require etcd.

## Continuous and intermittent operation

A single coordinator can execute locally, rotate through authorized SSH
workers or wait for a worker to return. Each successful slice commits a
recoverable generation. Restart the coordinator against the same private
directory to continue. The portable checkpoint remains 136 bytes.

| Mode | Command |
| --- | --- |
| Continuous local execution | `theseus-ccm run DIR 100000` |
| Automatic worker handoff | `theseus-ccm run DIR 100000 HOSTS` |
| One scheduled slice | `theseus-ccm resume DIR 100000` |
| Recover without advancing | `theseus-ccm recover DIR` |

[Operating guide](docs/operation.md) · [Recovery and handoff trials](docs/milestone-2.md)

## Milestone 1 — interrupted execution

Take a deterministic program and its input state. Execute bounded slices,
stop the worker, move the checkpoint and program to a fresh machine and
continue. Compare **every byte** of the final checkpoint against a single
uninterrupted run. Repeat at different cut points, including explicit
yields. Reject malformed programs, incompatible state and competing writers.
A stopped machine does no work. Time away must not alter the result.

Trinity demonstrated guest conversion and worker replacement. Here the
continuity boundary is the program's own instruction pointer, registers,
identity and step count. No live OS process, open descriptor, wall clock
or host address belongs in that state. This deliberately limits the claim
to programs written for this machine. Native process migration and live
kernel replacement remain open problems.

## Implementation decisions

Use Go for both the portable evaluator and the short-lived system process.
A single standard-library build with CGO disabled needs no installed
interpreter or C ABI. Fixed-width unsigned arithmetic and explicit byte
order define the experiment independently of Go's memory layout. Keep
filesystem locking and publication in small platform-specific files.
Go's runtime requires a supported host OS and sufficient memory. Bare metal
and arbitrary embedded targets are outside this milestone.

The initial instruction set has no I/O or external calls. That makes it
safe to repeat uncommitted arithmetic after a crash. Exactly-once external
effects would require a separate protocol. In standalone mode the coordinator
owns publication. Stop it before relocating its directory. Independently copied checkpoints
can fork.

Licensed under the GNU Affero General Public License v3. See LICENSE.

[![theseus-ccm Go source for Advance, Snapshot and Restore, with the 136-byte checkpoint layout](docs/theseus-ccm-core.png)](docs/theseus-ccm-core.png)

[Full-resolution poster (PNG, 3600 × 3548)](https://freecomputation.org/downloads/theseus-ccm-core.png) · [Source code](machine.go)

## Running an experiment

Go 1.23 or later builds the backend. Python 3 is used only in the research
harness and this example. Run as an ordinary account in a private local
directory. Use a different 16-byte ID for each independent computation.
The fixed ID here reproduces the measured run.

```sh
go test ./...
CGO_ENABLED=0 go build -o theseus-ccm ./cmd/theseus-ccm
mkdir -m 700 run
python3 -c 'from pathlib import Path; Path("run/program").write_bytes(bytes.fromhex("010003e8 01010001 02020000 04030200 03000100 05000002 07000000"))'
./theseus-ccm init run 00112233445566778899aabbccddeeff
./theseus-ccm resume run 777
echo "$?"     # 10, intentionally suspended
./theseus-ccm resume run 5000
echo "$?"     # 0, halted
```

The local commands are silent. The resume command takes one positive
instruction budget per invocation. Exit 10 means more work remains after a yield or exhausted
budget. Exit 0 means successful initialization or a halted machine. Exit 64
means invalid arguments. Exit 1 indicates an operational failure. Inspect the
returned Go error through the library for diagnostics. No scheduler, startup
task, privileged hooks or network service are installed.

To transfer, stop all writers, run `theseus-ccm recover run` and copy only `program` and `state` to
a new private directory. Use the destination's native worker and call
`resume` there. Never reinitialize an existing computation. An absent or
damaged checkpoint fails closed. Keep a separate backup before experiments.

For embedded use, call `ccm.Decode`, then `Program.Start` or
`Program.Restore`, followed by `Program.Advance` and `State.Snapshot`.
Use `ccm.Initialize` and `ccm.Resume` for the same file transactions as
the worker. Use `ccm.Run` with a context and an inventory for continuous
execution. Discard returned state on error.

- [Execution rules and checkpoint layout](docs/machine.md)
- [Milestone 1 trials and replication](docs/milestone-1.md)
- [Native checks](https://github.com/freecomputation/theseus-ccm/actions)

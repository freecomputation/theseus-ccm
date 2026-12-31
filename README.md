# theseus-ccm

Continuous Computation Machine is a backend experiment in preserving a
computation across changes of process, kernel and hardware. No desktop,
dashboard, network listener or privileged service is required.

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
effects would require a separate protocol. The operator owns transfer and
must stop the source before starting the destination. Two independently
copied checkpoints can fork.

Licensed under the GNU Affero General Public License v3. See LICENSE.

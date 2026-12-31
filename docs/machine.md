# theseus-ccm machine specification, version 1

A computation has a caller-supplied 128-bit identity, one immutable program,
four unsigned 64-bit registers, an instruction index, a 64-bit instruction
counter and a halt flag. Initial registers, index, counter and flag are zero.
The machine has no access to host time, memory addresses, randomness, files
or system calls. Its execution cost is bounded by the caller's instruction
budget. There is no wall-clock deadline.

## Program

Each instruction is four bytes, numbered from zero by instruction.
All multibyte integers are big-endian. A stream contains 1 through 65,536
instructions and ends with HALT. Decode validates even unreachable code.
A and B below are register numbers 0 through 3. H and L are the high and
low bytes of an unsigned immediate. Literal zero bytes are mandatory.

| Bytes in hexadecimal | Effect |
| --- | --- |
| 01 A H L | Set register A to 256 H + L |
| 02 A B 00 | Add register B to A modulo 2^64 |
| 03 A B 00 | Subtract B from A modulo 2^64 |
| 04 A B 00 | Replace A with A XOR B |
| 05 A H L | If A is nonzero jump to absolute instruction 256 H + L, which must exist |
| 06 00 00 00 | Advance to the following instruction and suspend |
| 07 00 00 00 | Set halted and keep the index on this instruction |

Every instruction, including YIELD and HALT, increments the counter once.
Fall through to the next instruction unless a taken branch or halt overrides it.
Budget exhaustion returns at an instruction boundary. A halted machine
accepts positive budgets without changing. Counter overflow rejects the
whole slice. Register overflow is intentional. Loops may be infinite.

## Checkpoint

Exactly 136 bytes. Offsets are decimal and ranges are inclusive.

| Offset | Field |
| --- | --- |
| 0–7 | ASCII TCCM0001 |
| 8–39 | SHA-256 of the complete program bytes |
| 40–55 | Computation ID, opaque bytes |
| 56–63 | Total committed instructions |
| 64–67 | Instruction index |
| 68–71 | 0 runnable, 1 halted |
| 72–103 | Registers 0 through 3, eight bytes each |
| 104–135 | SHA-256 of bytes 0 through 103 |

Restore verifies size, version, checksum, program binding, flag, index,
initial state constraints and the halt instruction. This checks structural
consistency. It does not prove that a state is reachable or authentic.
The caller must protect the files and verify the identity and expected
generation on transfer. No authentication, replay protection or global
ownership protocol is provided. A modified program requires a new experiment
or an explicit future migration protocol.

## Publication and failure model

This section covers standalone execution. The optional [replicated
coordinator](ownership.md) stores the same program and checkpoint in etcd
and uses revision-checked transactions instead of the local journal.

One directory represents one machine. Use a local filesystem and trusted
paths with no symlinks or concurrent external edits. All writers must honor
the stable lock file. Never unlink that file while workers may run. Unix uses
nonblocking flock and Windows uses a handle with no sharing. Process death
releases ownership. A stale lock filename alone does not imply ownership.

Generation zero needs only state. Each further transition publishes a
272-byte journal containing the preceding and succeeding snapshots, in
that order, then replaces state with the new portable snapshot. The
journal replacement is the commit point. Both files use a flushed, closed
temporary file in the same directory followed by rename. Unix also syncs
the directory after each rename. An unchanged halted state needs no write.

On startup each command that consumes state validates the export and,
when present, both journal snapshots. They must describe the same program
and identity, with a strictly increasing instruction count and a runnable
predecessor. If the export matches the predecessor, recovery republishes
the successor. If it matches the successor, recovery does nothing. An
unrelated, missing or corrupt export or invalid journal stops the operation.
With no journal a valid standalone snapshot is accepted for import or
legacy migration. Protect the journal against deletion. A valid older pair
can be replayed by a writer with access to the directory.

A post-rename error can leave a committed transition. Recover before
export or retry. Uncommitted arithmetic may be repeated. Orphan
.pending-* files are ignored. Remove them only with all writers stopped.

This model relies on the local filesystem's replacement semantics. Windows
has no directory flush in this adapter. Do not assume atomic replacement
on every filesystem or survival of physical power loss. Network shares,
concurrent replicas, hostile inputs from untrusted writers and exactly-once
external I/O are outside the model.

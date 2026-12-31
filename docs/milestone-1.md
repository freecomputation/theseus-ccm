# Milestone 1 — intermittent execution across hosts

On December 31, 2026, a Linux guest stopped after 777 instructions in a
countdown loop. The next instruction was a conditional jump. A NetBSD
guest resumed from those bytes and reached the same final state as a
second Linux guest. A separate branch of the experiment used three CPU
emulators to finish from the intermediate NetBSD state.

This is continuity of a deterministic abstract machine at commit boundaries.
The operator transferred the program and checkpoint. No host stack, guest
RAM, VM saved state, process ID or operating system service crossed hosts.
The test does not demonstrate uninterrupted physical execution, automatic
failover, arbitrary binary migration, or global uniqueness of the computation.

## Result

The program adds integers from 1000 down to 1 and XORs each running sum
into register 3. The reference calculation in testdata/vm/cold.py derives
registers and control flow directly from the term count and loop phase.
The Go tests also compare sliced runs with uninterrupted evaluation.

| Execution environment | Input step | Output step | Result |
| --- | ---: | ---: | --- |
| Linux amd64 VM A | 0 | 777 | matched |
| Fresh Linux amd64 VM B | 777 | 4003 | matched |
| NetBSD 11.1 amd64 VM | 777 | 2156 | matched |
| Same NetBSD VM, new worker | 2156 | 4003 | matched |
| Linux ARM64 user-mode emulation | 2156 | 2489 | matched |
| Linux i386 user-mode emulation | 2489 | 2933 | matched |
| Linux s390x user-mode emulation | 2933 | 4003 | matched |

All comparisons use the entire 136-byte record. The final instruction
index is 6, halted, with registers [0, 1, 500500, 207088]. SHA-256 of
the final checkpoint is
`befc3695521865dfa11abb92ce3e08f4f8e02f72a3e587d4f26202472fa6e038`.

[Native CI replay](https://github.com/freecomputation/theseus-ccm/actions/runs/53017056618)
passed on Windows, macOS and Ubuntu. Each runner loaded the Linux capture,
reproduced the NetBSD intermediate state and reached the same final bytes
through the file-backed library. This was a fixture replay on each runner.
FreeBSD and OpenBSD amd64 were cross-built only.

## Replication

Local tools were Go 1.24.4 and QEMU 10.0.13 with software CPU emulation.
Use an isolated working tree. The example below assumes a Linux host with
Python 3 and a bootable amd64 kernel with serial console, procfs, devtmpfs,
initramfs and ACPI poweroff support. We used Debian 6.12.117+deb13-cloud-amd64.
No network or host disk is attached to either Linux VM.

```sh
go vet ./...
go test -count=10 -cover ./...
go test -race ./...
go test -fuzz=FuzzMachine -fuzztime=15s -parallel=2 .
go build -o theseus-ccm ./cmd/theseus-ccm
python3 testdata/vm/interrupt.py ./theseus-ccm
mkdir -p results
KERNEL=/path/to/vmlinuz RESULTS="$PWD/results" python3 testdata/vm/cold.py
```

The Linux harness builds two independent RAM disks and waits for the first
VM to exit before starting the second. It exports the first and last states
as results/first and results/last. The harness runs the evaluator, storage
and scheduler tests on each boot. Both cold boots were repeated after adding
the captured checkpoint test.

For the NetBSD leg we used a disposable copy of the fcbsd alpha1 installer
booted into a single-user shell with a private tmpfs. The transfer medium
was a separate scratch disk. An ordinary writable NetBSD VM works for
repeating the worker calls. Prepare files on the build host as follows.

```sh
GOOS=netbsd GOARCH=amd64 CGO_ENABLED=0 go build -o results/worker ./cmd/theseus-ccm
GOOS=netbsd GOARCH=amd64 CGO_ENABLED=0 go test -c -o results/tests .
PYTHONPATH=testdata/vm python3 -c 'from cold import CODE, Path; Path("results/program").write_bytes(CODE)'
```

Copy worker, tests, program and first to a fresh private directory in the
guest. Run the following from that directory. The first resume must exit
10 and the second must exit 0.

```sh
chmod 700 worker tests
./tests -test.v
cp first state
./worker resume . 1379
echo "$?"
cp state bsd-mid
./worker resume . 5000
echo "$?"
cp state bsd-final
```

Return bsd-mid and bsd-final to results on the Linux host. With qemu-aarch64,
qemu-i386 and qemu-s390x in PATH, run the alternate continuation.

```sh
cmp results/last results/bsd-final
python3 testdata/vm/relay.py results/bsd-mid
```

For a lightweight reproduction, run `go test -run TestGuestHandoff .`.
The three captured records are embedded in handoff_test.go.

## Failure checks

- Ten Linux process kills while the worker held the lock. Each rejected a
  competing process, preserved the prior state and allowed a fresh worker
  to advance exactly 17 instructions. This tests interruption during
  evaluation, not a power cut during a disk write.
- The test suite rejects changed programs, every truncated record length,
  single-bit changes at each byte position, invalid indices and flags, and
  counter overflow. It checks register wraparound, yields, halted retries,
  abandoned temporary files and ten slice sizes including single steps.
- Linux race tests and vet passed. A 15-second evaluator fuzz run completed
  162,718 executions without a failure. Local statement coverage was 93.5%
  in the library and 95.0% in the command.

## Next experiment

Test the publication boundary under injected I/O failures. Stop workers
before and after replacement, then verify that recovery selects exactly
one complete generation. Separately study ownership transfer under network
partitions before enabling any autonomous remote execution.

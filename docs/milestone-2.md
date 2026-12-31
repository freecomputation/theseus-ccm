# Milestone 2 — recoverable execution and worker replacement

Measured December 31, 2026 with Go 1.24.4 and QEMU 10.0.13. The
[coordinator revision](https://github.com/freecomputation/theseus-ccm/commit/84e75af59386682d231167de5dd48516a42d6abf)
preserves the original 136-byte format. A separate 272-byte local journal
records one transition. See the [operating guide](operation.md) and
[publication rules](machine.md#publication-and-failure-model).

## Experimental result

A Linux VM produced the original step-777 checkpoint and shut down.
A fresh Linux VM resumed in continuous mode with a budget of 333.
A separate NetBSD 11.1 amd64 guest booted from a disposable fcbsd image,
loaded the same input in tmpfs, ran both Go test binaries, ran the worker
with the same budget, recovered the halted state, and exported it via
a scratch virtual disk. Both guests passed the publication failure and
child process termination tests. Both final exports matched all 136 bytes
of the reference at step 4003.

SHA-256 of the final export was
`befc3695521865dfa11abb92ce3e08f4f8e02f72a3e587d4f26202472fa6e038`.

A separate OpenSSH test used four aliases and one temporary loopback
server. A native Linux worker completed its first request but discarded
the reply. The coordinator resubmitted exactly the same request to
an emulated ARM64 worker. Its entire reply matched the discarded result.
The next two successful workers used i386 and big-endian s390x emulation.

| Executor | Start | End | Published |
| --- | ---: | ---: | --- |
| amd64, dropped reply | 777 | 1977 | No |
| ARM64, replay | 777 | 1977 | Yes |
| i386 | 1977 | 3177 | Yes |
| s390x | 3177 | 4003 | Yes |

The test checked intermediate states independently. It exercised actual
SSH framing and user-mode CPU emulation on one Linux host. The VM trial
used operator-assisted checkpoint transfer. Neither trial demonstrates
a distributed election or physical host replacement.

## Additional checks

- Ten forced coordinator deaths during one-instruction commits. Each
  recovery yielded the visible or immediately following step. The
  final result matched the independent reference.
- Ten long-running processes killed under lock. Each rejected another
  writer and allowed a fresh process to resume.
- Simulated failures on both sides of journal and state replacement.
  Three successive recoveries at each cut returned the same generation.
  An actual subprocess also exited after journal publication and before
  export replacement.
- Four refused SSH connections in a separate loopback trial, followed
  by four successful fallback jobs and the same final state.
- Local Linux tests repeated ten times. Vet, race checks and 117,933
  evaluator fuzz executions passed. FreeBSD and OpenBSD amd64 were
  cross-built only.
- [Native CI for this revision](https://github.com/freecomputation/theseus-ccm/actions/runs/53024560522)
  covers host adapters and subprocess exchange. The live SSH experiment
  runs separately on Linux.

## Repeat the experiments

Run from the project root on Linux. Use a disposable ordinary account.
The restart and interruption tests kill only the workers they start.

```sh
go build -o theseus-ccm ./cmd/theseus-ccm
go vet ./...
go test -count=10 ./...
go test -race ./...
go test -fuzz=FuzzMachine -fuzztime=10s -parallel=2 .
python3 testdata/vm/interrupt.py ./theseus-ccm
python3 testdata/vm/restart.py ./theseus-ccm
bash testdata/vm/ssh.sh
```

The SSH harness requires Linux amd64, Python 3, bash, GNU timeout,
OpenSSH client and server, ssh-keygen, qemu-aarch64, qemu-i386 and
qemu-s390x. The test account needs a private, writable home directory.
The harness creates a temporary directory there for fresh keys, a forced
worker command and a private inventory. The server binds to loopback.
The harness removes its files at exit and leaves SSH configuration alone.

Repeat the [cold-boot procedure](milestone-1.md#replication). The second
Linux guest now uses run with a 333-instruction budget. For the NetBSD
branch use the same input files as milestone 1 and additionally build
`GOOS=netbsd GOARCH=amd64 CGO_ENABLED=0 go test -c -o results/cmdtests ./cmd/theseus-ccm`.
In the private guest directory execute the following.

```sh
chmod 700 worker tests cmdtests
./tests -test.v
./cmdtests -test.v
cp first state
./worker run . 333
./worker recover .
cmp state last
```

Copy last from the second Linux run for comparison, or export state and
compare the two on the build host. These tests cover process failure on
a functioning filesystem. They do not certify power-loss durability.

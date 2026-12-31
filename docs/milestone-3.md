# Milestone 3 — automatic coordinator replacement

This trial uses the [replicated mode](ownership.md) at
[2dc33dc](https://github.com/freecomputation/theseus-ccm/commit/2dc33dcafc5490cfc5d97103c14cbfd59b27dddc).
Each guest runs a separate Linux kernel, etcd voting member, private
ext4 disk and theseus-ccm candidate. No shared filesystem or writable
host checkpoint participates. Each candidate only contacts its own
local etcd endpoint. The network harness forwards Ethernet frames and
injects faults. It never selects the next owner or supplies a successor.

## Failure sequence

One observed run on December 31, 2026 is recorded below. These are
samples of committed progress. Election order, timings, revision numbers
and intermediate steps can vary between runs.

| Observation | Owner | Steps | State revision |
| --- | --- | ---: | ---: |
| Seeded once | none | 0 | 2 |
| First reported progress | n1 | 10 | 4 |
| Isolated n1, surviving pair takes over | n2 | 40 | 9 |
| Reconnected n1 reads the new lineage | n2 | 130 | 18 |
| Killed n2 VM, surviving pair takes over | n3 | 150 | 22 |
| Separated the two survivors | no authoritative read | — | — |
| Restored communication | n3 | 170 | 24 |
| All three cold-booted, before candidates restarted | none | 170 | 24 |
| All three reported the same halted result | none | 4003 | 38 |

[Captured trial output](milestone-3-run.txt). Each successful status sample
was checked against an independent Python calculation of this workload.
All three final exports matched the same 136 bytes, including the machine
ID, program digest, instruction index, registers, count and checksum.

Final SHA-256: `befc3695521865dfa11abb92ce3e08f4f8e02f72a3e587d4f26202472fa6e038`.

The original candidate was still running when its virtual network was
disconnected. The surviving pair chose the successor without a command
from the harness. The second fault killed the active VM, including its
voter. The next partition left only isolated voters. Both status calls
failed to obtain an authoritative view. The trial sampled reads during
this interval. It did not inspect all uncommitted Raft log entries.

For the complete outage, the harness killed both surviving VMs. It booted
all three from the original disks and restarted the candidate processes
after checking persisted progress. It never reseeded the computation.
The first phase used ten instructions per slice, a 400 ms interval and
a 12-second lease. After the reboot the budget increased to 333 with no
artificial delay. This tests application and guest failure, not loss of
the physical host's write cache.

## Fencing and lost replies

The [integration test](../internal/quorum/store_test.go) starts a temporary
local etcd process. Two contenders with the same node label race for
ownership. Exactly one succeeds. After its lease expires, the other
acquires ownership **before the input checkpoint has changed**. The
former owner's transaction fails. This isolates the ownership check from
the input revision check.

The test then discards a successful publication response, observes the
committed state, rejects the duplicate proposal, and verifies a lease
renewal, rejection of a wrong worker result and final owner removal.
This test passed with etcd 3.4.23 and 3.5.30. The three-guest trial used
3.5.30. Separate tests exercised the TLS client with test credentials,
invalid configuration, malformed responses and the original local worker.

## Reproduction

From a checkout with Go, run the ordinary tests and then set ETCD to an
absolute path to the server executable for real transaction tests.

```sh
go test ./...
go vet ./...
ETCD=/usr/bin/etcd go test -count=1 -race ./...
```

The integration test uses temporary data and loopback ports. Without
ETCD the real lease test is explicitly skipped. The [VM harness](../testdata/vm/cluster.py)
also needs Python 3.11+, QEMU x86 system emulation, mkfs.ext4, a static
BusyBox, a Debian-compatible amd64 Linux kernel and its matching module
tree. Use an isolated Linux amd64 environment with trusted binaries.
The measured configuration used QEMU 10.0.13 TCG, Go 1.24.4 and Debian
6.12.117+deb13-cloud-amd64. Each guest has 384 MiB RAM and a sparse
384 MiB scratch disk. Allow extra space for ext4 journals and the Go cache.

```sh
export ETCD=/usr/bin/etcd
export BUSYBOX=/usr/bin/busybox
export QEMU=/usr/bin/qemu-system-x86_64
export MKFS=/usr/sbin/mkfs.ext4
export KERNEL=/boot/vmlinuz-6.12.117+deb13-cloud-amd64
export MODULES=/usr/lib/modules/6.12.117+deb13-cloud-amd64
python3 -u testdata/vm/cluster.py
```

Use a kernel with built-in ext4, virtio PCI, devtmpfs and serial console
support. The harness expects failover, net_failover, virtio_net and
virtio_blk as .ko.xz modules. The initramfs includes the host's amd64
glibc and loader for the Debian etcd binary. BusyBox supplies sh, ip,
mount, insmod and stty. The private Ethernet hub uses local TCP sockets
between QEMU and Python. There is no route to an external network. The
harness deletes its scratch disks at exit.

The trial demonstrates survival of single-voter failure and resumption
after a full restart with preserved quorum disks. A majority is required
for progress. No physical multi-host or Byzantine-fault claim is made.

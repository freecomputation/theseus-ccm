# theseus-ccm

The **Continuous Computation Machine** carries a computation across
processes, kernels and processor architectures. Transfer the immutable
program and a **136-byte checkpoint**. The caller sets an instruction budget.

For a fixed program and starting state, the committed instruction count
determines every checkpoint byte. A [machine-checked proof](proof/Continuity.v)
establishes agreement and safe retries in the model. The [experiments](docs/milestone-4.md)
compare Go with an independent interpreter and guest captures.

## Running an experiment

The library and worker use Go 1.23+ and the standard library. The example
host uses Python 3. It launches a fresh worker three times and checks
all 136 bytes at steps 777, 2,156 and 4,003.

```sh
go test -count=1 ./...
CGO_ENABLED=0 go build -o theseus-ccm ./cmd/theseus-ccm
python3 testdata/handoff.py ./theseus-ccm
```

The final checkpoint has this SHA-256 digest.

```text
befc3695521865dfa11abb92ce3e08f4f8e02f72a3e587d4f26202472fa6e038
```

## Embed

In Go, [decode the program](machine.go), then call `Start` or `Restore`,
`Advance` and `Snapshot`. For a [local job queue](docs/operation.md#retrying-a-scheduled-slice),
keep the original input and budget with each job.

```go
next, err := ccm.ResumeIf(dir, input, budget)
```

A retry compares against the recovered checkpoint under the same lock.
If the input changed, it returns `ccm.ErrStale`. The [meter example](example_test.go)
computes 12 Wh from a day of synthetic readings with every job delivered
twice.

| Use | Entry point |
| --- | --- |
| Scheduled slice | [`resume DIR N`](docs/operation.md#start-and-restart) |
| Continuous local or SSH work | [`run DIR N [HOSTS]`](docs/operation.md#automatic-host-handoff) |
| Recover without advancing | [`recover DIR`](docs/operation.md#limits-and-recovery) |
| External host | [`slice` over stdin and stdout](docs/operation.md#binary-protocol) · [test vector](testdata/handoff.json) |
| Coordinator replacement | [`cluster` commands](docs/ownership.md) with three existing etcd voters |

## Evidence

| Trial | Observation |
| --- | --- |
| [1 · Handoff](docs/milestone-1.md) | Linux and NetBSD guests reached the same final bytes. |
| [2 · Recovery](docs/milestone-2.md) | A replacement recovered the committed generation after a writer died. |
| [3 · Ownership](docs/milestone-3.md) | A surviving majority took over after isolation and VM loss. |
| [4 · Agreement](docs/milestone-4.md) | 128,000 schedules, 255,000 byte-for-byte checkpoint comparisons. |

The [seven instructions](docs/machine.md) operate on four unsigned
64-bit registers. Programs have no I/O or clock. Pure work may repeat.
A checkpoint carries no native process image. Use one publication
authority per computation. Independent active copies can fork.
[Stop all writers before moving a directory](docs/operation.md#limits-and-recovery).

[Core poster](docs/theseus-ccm-core.png) · [Full resolution](https://freecomputation.org/downloads/theseus-ccm-core.png) · [Native checks](https://github.com/freecomputation/theseus-ccm/actions) · [Cite](CITATION.cff) · [AGPL v3](LICENSE)

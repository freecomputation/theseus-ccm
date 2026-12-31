# Milestone 4 — Agreement after interruption

**Claim.** Fix a valid program and a trusted starting checkpoint.
Two histories of accepted slices that commit the same number of
instructions have identical machine states and the same 136 bytes.

Equal total budgets alone are insufficient. For `YIELD, HALT`,
one request with budget two stops at the yield. Two requests with
budget one reach the halt.

## Argument

Let $D$ execute one instruction and let $x$ be the starting state.
At count $n$ the invariant is $s = D^n(x)$.

1. A slice follows $D$ until the budget, a yield or a halt stops it.
   If it executes $k$ instructions it returns $D^k(s)$. Yield and halt
   each cost one. An already halted input costs zero.
2. A successful publication extends the prefix to $D^{n+k}(x)$.
   A rejected proposal or an interruption before commit adds zero.
   A lost reply after commit leaves the longer prefix in place.
3. Induction over publications gives agreement at equal counts. Counts
   never decrease. After a positive advance, a job for the old input
   stays stale, even if the program revisits the same instruction.
4. Let $a$ be the input and $b$ its successor. Before the journal
   replacement, recovery returns $a$. After replacement it returns $b$
   whether the export still holds $a$ or already holds $b$. Retrying
   the original job from either outcome leaves $b$ if no other job
   intervenes.

The [Coq development](../proof/Continuity.v) checks these statements
for a deterministic step function and arbitrary finite schedules.
`slice_progress` covers a runnable input with positive budget.
`continuity` preserves the invariant, `agreement` compares two schedules
and `stale_forever` covers delayed retries. `redelivery` proves the
last step under atomic replacement of each file.

## Connection to the implementation

| Model | Implementation |
| --- | --- |
| One step | One of [seven opcodes](machine.md#program) with fixed-width registers and no external effects |
| Sliced execution | [Advance](../machine.go) discards the whole slice on counter overflow |
| Proposed successor | [VerifySlice](../coordinator.go) recomputes the result before either coordinator accepts it |
| One publication | [Local journal replacement](machine.md#publication-and-failure-model) or a [fenced etcd transaction](ownership.md#transaction-protocol) |
| Expected count | [ResumeIf](../worker.go) compares the full recovered state under lock. Replicated commits also check ownership and revisions. |

The proof assumes one ordered history, valid records and a faithful
checkpoint round trip. Tickets carry a count relative to the same
start. Within that history equal counts imply equal states. Go also
checks the state itself. The model uses natural numbers and treats
failed advances as pauses. It excludes counter overflow, rollback,
forks, torn files and external effects. It gives no liveness guarantee.
The experiments exercise the Go implementation, filesystem and etcd.
The proof covers the model.

## Checks

The [recorded run](https://github.com/freecomputation/theseus-ccm/actions/runs/53034052000)
at [d4c59a9](https://github.com/freecomputation/theseus-ccm/commit/d4c59a94a260a212ce3bb6992379b0cdad035dae)
passed on Linux, macOS and Windows. Linux also ran the Python host,
interruption trials and the proof checker. Go's race detector covered
the package tests and the live etcd fencing trial.

- [Every cut](../continuity_test.go) enumerates three slots over ten
  literal words followed by HALT. Each of the 1,000 programs gets all
  128 ordered partitions of eight requested instructions. Sharing
  prefixes gives 255,000 complete byte comparisons and restores.
  This finite test uses a separate interpreter and encoder.
- [Meter](../example_test.go) integrates 17,280 synthetic five-second
  readings. Twelve hours at 250 mW and twelve at 750 mW give **12 Wh**,
  or 43,200,000 mJ. A budget of 1,441 can cut between the load and add.
  All 24 replies are discarded. All 24 retries return `ErrStale`.
- [Publication failures](../journal_test.go) cover both sides of each
  file replacement. A retry repeats the arithmetic only if the writer
  failed before replacing the journal.
- [Process death](../coordinator_test.go) stops a writer after publishing
  the journal at step 123. Redelivery recovers step 123 and rejects the
  old input. A separate test rejects a checksummed but arithmetically
  incorrect result.
- [Host replay](../testdata/handoff.py) launches a new Go process at
  each cut. The Python caller checks both the request digest and every
  output byte against the [guest captures](milestone-1.md).

### Guest replay

The [isolated run](https://github.com/freecomputation/theseus-ccm/actions/runs/53034977950)
used this [recipe](https://github.com/freecomputation/theseus-ccm/blob/1cf8411ee590381076ddda3336b85812a6731a0f/.github/workflows/test.yml).
Go 1.27.5 built the NetBSD worker. The Linux lab used kernel
`6.12.123+deb13-cloud-amd64`, Go 1.24.4, QEMU 10.0.13 and etcd 3.5.16.
All VMs ran on one host.

| Trial | Observation |
| --- | --- |
| Two Linux boots | The second boot resumed at 777 and matched all 136 final bytes. |
| NetBSD 11.1 amd64 | Resumed at step 777, exported step 2,156 and halted at step 4,003. |
| Linux CPU emulation | ARM64 reached 2,489, i386 reached 2,933 and big-endian s390x reached 4,003. |
| Loopback SSH | After a dropped amd64 reply, ARM64 returned the same 168 bytes. |
| Three voters | A majority took over after isolation and VM loss. Both reads failed without quorum. The recovered state survived a cold restart at step 420. All three halted at 4,003, revision 62. |

The package tests also passed with Go 1.23.12. A 30-second [fuzz run](../machine_test.go)
completed 1,161,064 executions, including inputs rejected by the decoder.

Two setup failures affected earlier attempts. QEMU consumed shell input
and skipped later trials. OpenSSH rejected a key under a shared directory.
The recipe isolates stdin, keeps test keys in a private home and requires
a completion marker from each trial.

## Reproduction

Run from the repository root. The Go tests require Go 1.23 or later.
The host example uses Python 3. The proof was checked with Coq 8.20.1.

```sh
go test -count=1 -v ./...
CGO_ENABLED=0 go build -o theseus-ccm ./cmd/theseus-ccm
python3 testdata/handoff.py ./theseus-ccm
(cd proof && coqc -q Continuity.v && coqchk -silent Continuity)
```

The host prints the [original final digest](milestone-3.md#failure-sequence).
Coq reports all five results closed under the global context. The
[native checks](../.github/workflows/test.yml) require those five reports.

## Context

[Trinity's Ship of Theseus experiment](https://github.com/freecomputation/trinity#live-system-conversion)
asks how a computation can outlast the software supporting it. CCM
tests worker replacement at committed instruction boundaries.

[Surbatovich, Jia and Lucia (2020)](https://arxiv.org/abs/2007.15126)
study equivalence under intermittent execution, including input effects.
CCM fixes all inputs before execution. Replicated publication relies on
[etcd's transaction guarantees](https://etcd.io/docs/v3.5/learning/api_guarantees/).

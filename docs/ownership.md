# Milestone 3 safety contract

Three independent etcd voting members replicate one immutable program, one
portable state and one temporary ownership record per computation ID.
Ordinary arithmetic workers remain stateless. The replicas must belong
to the same trusted cluster. No independent copies of the namespace may
be active. Membership management and permanent disk replacement belong
to the etcd operator.

1. Seeding creates program and state together only when the namespace is
   unused. A contender cannot implicitly initialize or reset a computation.
2. A candidate acquires an absent owner key by transaction. Each acquisition
   uses a fresh random token and a server-managed lease.
3. Every successor transaction compares the current owner token, program
   revision and input state revision before replacing state. A lease timeout,
   old reply, stale program or lost race prevents publication. A local timer
   never grants authority.
4. The owner key alone expires. One valid majority can resume from the last
   committed checkpoint. Without a majority, computation may be attempted
   but no new successor can be committed.
5. A lost commit response has an unknown outcome. Discard the proposed
   successor and reread authoritative state before attempting more work.
   Pure computation may repeat. External effects remain outside the model.

The experiment must exercise concurrent acquisition, coordinator loss,
a disconnected former owner, loss and restoration of quorum, and a full
restart from persistent replica disks. Compare resulting bytes with the
independent milestone 1 reference. The safety property is one committed
lineage. It does not require that only one CPU ever executes a slice.

## Deployment

Use three voting members in a **single** etcd cluster with persistent,
independent data volumes. The backend speaks the v3 JSON gateway using Go's
standard library. It does not install etcd, change its membership or expose
a server. See the [etcd operations guide](https://etcd.io/docs/v3.5/op-guide/clustering/)
and [gateway API](https://etcd.io/docs/v3.5/dev-guide/api_grpc_gateway/).
Use a private cluster with peer authentication, network isolation, exclusive
write access and a tested backup procedure. Configure etcd revision
compaction and monitor quota. A high checkpoint rate consumes storage and
consensus bandwidth.

Run a candidate beside each voter and point it at that local voter.
Alternatively use mutually authenticated HTTPS to a trusted gateway.
All endpoints **must** lead to the same cluster. The backend does not join
clusters, discover networks or share any local state directory. This mode
requires a quorum on the server side. Pointing it at a single standalone
etcd server does not provide replication.

Copy [cluster.json](../examples/cluster.json) for each candidate. Replace
the example ID with one unique to this computation, and use a different
node label on every host. All candidates use the same ID and should use
the same budget and executable version.

| Field | Contract |
| --- | --- |
| endpoint | One origin with no path, credentials or query. Plain HTTP is limited to numeric loopback addresses inside a trusted host. |
| ca, cert, key | For HTTPS, paths to a trusted PEM CA, client certificate and private key. Protect these files. The certificate must match the endpoint. No proxy or redirects. |
| id | 32 hexadecimal digits identifying the computation. |
| node | 1–64 ASCII letters, digits, dots, underscores or hyphens. A diagnostic label only. |
| budget | Positive instruction count up to 10,000,000 per proposal. |
| ttl_seconds | Integer 5–3600. Size for worker latency, verification and consensus under load. |
| interval_ms | Optional delay after a commit, between zero and one quarter of the lease duration. |

The example uses loopback on an isolated research machine. For remote
operation, set endpoint to an HTTPS origin, add all three certificate paths,
and protect access to the gateway itself. The protocol trusts the service
behind the endpoint. It does not implement etcd username or token login.
The gateway's client certificate handling must suit the deployment.

### Bootstrap and execution

Build one native binary on each platform with `go build ./cmd/theseus-ccm`.
Use the program bytes from the [example](operation.md#start-and-restart)
and a fresh computation ID. Seed once from one machine after etcd is healthy.

```sh
./theseus-ccm cluster seed cluster.json run/program
```

For migration from a standalone machine, stop its supervisor, keep the
source offline, run `theseus-ccm recover run`, and supply `run/state` as
the last argument to seed. The configuration must use that state's ID.
Do not run both seed commands. An existing namespace rejects a second
seed. If the first response was lost, use status to verify the snapshot
before proceeding.

Start the following process on all three machines after seeding.

```sh
./theseus-ccm cluster run cluster.json
```

Run uses local arithmetic by default. An optional third argument after
run and the configuration path supplies the [SSH inventory](operation.md).
The coordinator independently repeats every successful candidate slice to
verify the proposed state. This trades extra CPU for verification. Size
the lease for the entire sequence of attempts, including 30 seconds per
unreachable SSH executor. A slow candidate can lose ownership safely
without making progress. Use the host supervisor to restart failed
candidate processes. A surviving candidate takes over automatically.
There is no automatic provisioning of destroyed hosts.

### Inspection and export

```sh
./theseus-ccm cluster status cluster.json
./theseus-ccm cluster snapshot cluster.json > checkpoint.new
```

Status returns one JSON record with owner label, owner modification
revision, state modification revision, instruction count, halt flag and
hexadecimal checkpoint. Revisions are decimal strings. The owner revision
also changes on renewal. The instruction count is the work counter.
Snapshot writes exactly 136 binary bytes on success. Use binary-safe
redirection to a fresh file and check the exit status before using it.
Never redirect directly over a live checkpoint. Export is a read, not
a transfer of authority. Retain the original program separately.

Zero denotes success. Exit 10 indicates cancellation, 12 a seed conflict,
64 invalid arguments or configuration, and 1 another failure. Run waits
through transient transport loss and retries conflicts. Missing or invalid
records fail closed. A completed machine releases ownership in the final
state transaction and all candidates exit when they observe the halt.

## Transaction protocol

Keys live at `/theseus-ccm/v1/<lowercase-id>/`. The program and state
keys are permanent. The owner value combines the node label and a fresh
128-bit random acquisition token encoded as 32 lowercase hex digits.
A single linearizable transaction reads all three. The client checks the
returned keys, the owner format and the lease assignment. A halted state
must have no owner. A candidate that sees no owner grants a lease, then compares
all three observed revisions before attaching its token to the absent key.
The cluster serializes competing proposals.

A successor transaction checks the exact owner value, its modification
revision, the program revision and the input state revision. It publishes
the new state and, when renewal is due, attaches the same token to a
fresh lease in that transaction. Unused leases expire. Renewal is attempted
after one third of the requested TTL, only on successful work. No separate
heartbeat keeps a stalled worker in control. A stopped process need not
release its key. Its replacement waits until the quorum removes that key.
The TTL is not a failover deadline. Election and scheduling delays apply.

A partitioned candidate can continue calculating locally but its stale
transaction cannot displace a newer owner. After ambiguous replies the
candidate reads again. If a successful acquisition reply was lost, that
lease may have to expire first. If a commit reply was lost, the durable
state already identifies the next input. No process may substitute its
cached state when the cluster cannot answer.

## Boundary

This is a crash-fault model for trusted participants. Losing two of three
voters suspends progress. Loss or malicious replacement of the quorum,
administrator rollback, two separate clusters seeded with the same ID,
and exactly-once external effects are outside the guarantee. Never restore
a second live copy of the cluster while the original can still accept
writes. The local journal is used only by standalone mode.

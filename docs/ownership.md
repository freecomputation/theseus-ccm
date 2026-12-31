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

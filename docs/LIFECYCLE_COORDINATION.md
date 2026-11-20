# Local lifecycle coordination

The checkout-owned CLI `up` and `down` transaction is coordinated on macOS and
Linux. This is an unreleased capability; use a build containing this change until
a release includes it. It does not change the version 1 read-only `resolve` API.

## Coordination domain and order

All participating processes using the same user home acquire the permanent
`~/.config/grove/lifecycle/transaction.lock` advisory lock. The domain deliberately
includes all configured projects and local Docker contexts for that user, even
when they could safely run independently. Keep this directory on a local filesystem
with working advisory locks. Never remove or replace the lock file to unblock a
waiting operation.

Order: user lifecycle lock → Docker inspection/shared claim registry → project
ledger locks. No caller holds a ledger lock while waiting for the lifecycle lock.
The lifecycle lock covers inspection, allocation/adoption, reservation persistence,
Compose startup/teardown, verification, and release. It is released after the
transaction, not held for the runtime's lifetime. Coordinated startup requires the
default detached mode; `--detach=false` fails before Compose startup.

Compose inherits the open lock descriptor. If Grove alone is killed, its Compose
child retains coordination until it exits. Cancellation while waiting is supported;
once Compose starts, Grove waits for it rather than releasing coordination while
its child can still mutate Docker. A hung child therefore blocks subsequent
lifecycle operations. Killing the entire client process tree can leave Docker
server work in flight: the durable claim remains reserved, and retry requires fresh
inspection. This is not a Docker daemon transaction or a distributed lock.

## Pool and ownership

The default slot pool is the canonical (symlink-resolved) external Compose root.
Projects with different roots but shared slot-indexed resources must explicitly
set the same `[plugins.docker.external.agent] pool_path`. It names an existing
shared directory; relative values resolve against the canonical main project root,
not the invocation directory or template directory. Symlink aliases identify the
same pool. Distinct pools may reuse numbers, but may never claim the same Compose
project namespace within this user's registry.

`~/.config/grove/lifecycle/claims.json` is machine-local versioned state containing
canonical checkout, pool, ledger, slot, and Compose project identities. It must not
be committed or shared as a public diagnostic attachment. A shared claim is written
atomically before the project ledger and before Compose starts. Failed starts keep
both the claim and reservation. A retry can restore a missing local write from its
matching shared claim. Configuration or ownership disagreement fails closed.

Teardown releases only the caller's exact claim, after Docker reports no remaining
project containers and the local reservation is cleared. An interruption between
these writes conservatively retains the shared claim; retry repairs the local
reservation before repeating teardown. Corrupt registries, duplicate ownership,
unknown Docker state, and changed namespaces do not trigger automatic deletion.
`resolve` and normal status queries do not repair or enroll claims.

## Adoption and remaining boundaries

Before enabling concurrent upgraded clients on an existing pool, serialize an
upgraded lifecycle operation for each participating existing ledger. Canonical
reservations in that ledger are enrolled during allocation; an existing checkout's
verified reservation is enrolled during its own up/down. Reservations in an unseen
old ledger, especially failed starts with no containers, cannot be inferred from
Docker. Legacy basename-only reservations need verified adoption first. Retain the
ledger, intent sidecar, and shared claims together; do not reset one to free slots.
Explicit stale-claim reconciliation is a follow-up, not a time-based expiry policy.

All participants sharing resources must agree on the pool and use this coordinated
CLI. Different users/homes, different machines, older Grove binaries, manual
Compose, templates that ignore slot separation, and external changes can bypass
coordination. Remote Docker endpoints remain unsupported for checkout ownership.
Windows coordinated lifecycle fails closed until equivalent child-held locking is
implemented. Hooks, switch/remove, logs, restart, and automatic cleanup still have
their prior routing in this increment and must not be used as coordinated
alternatives to CLI up/down. No shared stacks, unknown containers, or volumes are
reclaimed by the claim registry. Database and network isolation depend on templates.

## Verification

Fresh-process tests gate Compose entry deterministically, including after killing
its Grove parent. They exercise distinct ledgers sharing a pool, concurrent starts
of one checkout, up/down contention, failed startup, and daemon errors. Disposable
Docker coverage uses slot-indexed container names to make duplicate allocation a
real resource conflict, checks stable runtime IDs, and preserves a separate
sentinel. Unit tests cover interrupted registry/ledger writes, pool aliases,
namespace conflicts across pools, cancellation, and invalid state. These tests do
not establish distributed coordination or atomicity against manual Docker clients.

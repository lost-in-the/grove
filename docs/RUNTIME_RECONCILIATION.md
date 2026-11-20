# Metadata-only runtime reconciliation

This is an unreleased local CLI capability for macOS/Linux coordinated external
agent stacks. Use a verified build containing `reconcile`; do not assume an
installed release supports it. Resolver schema version 1 is unchanged.

## Diagnose, select, apply

Run from any subdirectory of a registered checkout:

```sh
umask 077
plan=$(mktemp "${TMPDIR:-/tmp}/grove-plan.XXXXXX")
grove reconcile --json > "$plan"
# Inspect actions and blocked reasons in the JSON; select exact action_id values.
grove reconcile --json --apply "$plan" --select '<action-id>,<action-id>'
```

Diagnosis always emits JSON with `schema_version: 1`, `plan_id`, `scope`,
`evidence`, `actions`, `blocked`, and optional `pending`. It does not create locks,
update notices, logs, exclusions, state, or configuration. It reads canonical Git
registrations, configuration/templates, local reservations and stopped intents,
shared claims/holds, and Docker inspection evidence. Inherited Git location/config
overrides cannot redirect its Git probes. Two consecutive equal observations are
required, with at most three pairs; failure to obtain a coherent snapshot is an
error. This is a bounded observation, not a transaction against external writers.

A registered path that exists but fails a Git identity probe stops diagnosis before
Docker discovery. The local error names its canonical registration and distinguishes
probe failure from a successful root/common-directory mismatch; mismatches include
the observed identity. Inspect that registration and filesystem identity before
retrying. Diagnosis never prunes or repairs it. These path-bearing errors are private
machine-local diagnostics, not public attachments.

An actionable plan may contain blocked rows. Diagnose exits zero when it can
produce that plan; automation must examine `actions`, `blocked`, and `pending`.
Daemon/configuration/corruption/coherence errors and refused application return
nonzero with structured JSON stderr. Apply returns `schema_version: 1`,
`state` (`applied`, `already_applied`, or `nothing_selected`), and `transaction_id`.
It never invokes Compose, hooks, container/volume deletion, or shared-env writes.

| Action | Required evidence and effect |
| --- | --- |
| `retire_intent` | Canonical path absent, Git registration absent, no related runtime or shared claim; forget only this zero-slot intent |
| `release_empty_reservation` | Individually selected canonical reservation with no related runtime; release its exact claim and reservation while preserving zero-slot retry intent |
| `hold_conflict` | Individually selected inconsistent reservation with uniquely verified live/stopped registered checkout bind, service, slot and exact permitted stack directory; set aside its record into a non-owning hold |
| `retire_hold` | Individually selected hold whose protected namespaces, observed checkout runtime, container identities and slot occupancy are absent |

`--select proven` selects only provably orphaned zero-slot intents. Docker emptiness
never makes a registered checkout's positive failed-start reservation automatically
stale. Empty legacy records without canonical identity remain blocked: name, age,
or slot number alone cannot establish ownership.

A historical namespace or a legacy name differing from the mounted checkout can
produce `hold_conflict`. The hold retains the original record, occupied pool/slot,
expected and observed namespaces, and witnessed runtime identities. It grants no
checkout ownership and cannot be promoted implicitly. This can unblock other free
slots without restarting another checkout. Owned lifecycle operations still refuse
the held runtime. A hold is not an instruction to delete or relabel that runtime.

## Relevance and exclusion proof

“Complete inventory” means every container returned by Docker's all-container
`com.docker.compose.project` label filter, followed by inspection of every returned
ID. It does not include containers without that label. A disappearing/uninspectable
ID is an error. Group all members by exact Compose project before classification.

A group is relevant if any member has a protected expected/claimed/held namespace,
a slot-shaped `-agent-N` namespace, a permitted stack directory, a canonical bind
related to a protected/registered checkout or pool (including ancestor/descendant
paths), or a bind whose canonical Git common directory is the protected repository.
Missing service/working-directory labels do not erase positive occupancy evidence;
they can prevent ownership proof and block an affected action.

A group is disjoint only when all of these hold: its namespace is neither protected
nor slot-shaped; every bind source and target is well formed, each source exists
and resolves canonically outside protected paths; no supplied working-directory
label has permitted stack affinity or an unresolved path; and at least one bind
positively identifies an existing registered checkout with a different canonical
Git common directory. Repository names, remotes, literal `.git` paths, and different
project names alone are never exclusion witnesses. Linked worktrees and symlink
aliases of the protected repository remain relevant. Failed Git probes, unresolved
sources, unknown mount types or absent independent witnesses leave uncertainty.

Incomplete relevant evidence can be excluded from an individual action only with
verified canonical checkout separation, known paths, and no slot, namespace or
stack affinity to that action. The entire selected batch is revalidated before any
write, including shared capacity and namespace conflicts. Uncertain groups block.
Only groups proven disjoint are omitted from safety hashes. The full queried
inventory is inspected and classified again on apply and pending retry: new members,
changed binds, namespaces or Git identity can invalidate a formerly safe plan.
Genuinely disjoint churn does not. This proof concerns Grove metadata ownership;
it promises no isolation for arbitrary ports, volumes, databases or networks.

A missing source requires independent evidence of what filesystem the daemon used
and whether that source still exists. An unresolved canonical path requires a valid,
inspectable path/symlink chain. A Git identity failure requires an accessible,
consistent registration/common-directory identity. None authorizes automatic
cleanup. Fixing ambient historical containers/configuration is a separate task;
uncertainty can block adoption even when the selected project is otherwise valid.

## Coordination, interruption and compatibility

Apply takes the user lifecycle lock before any project ledger lock, derives all
write targets from the current verified configuration, and revalidates the saved
plan and complete selection. A changed plan/evidence or substituted identity is
refused. A durable shared pending journal protects the transaction before local
writes. Intents are replaced atomically, the locked ledger is rewritten and synced,
and the final shared registry clears the journal. No container lifetime lock is used.

If interrupted, retain the exact private plan and selection and repeat the same
apply command. Pending recovery takes precedence over ordinary stale-plan checks.
Only recognized before/after/partial-ledger images are retryable. Grove reconstructs
and validates the entire original batch and current Git/configuration/Docker safety;
changed evidence retains protection and refuses blind completion or rollback.
Diagnosis can describe pending recovery without discarding it. Coordinated startup,
teardown, restart, typed execution and managed removal refuse pending transactions.
Read-only resolve/logs/status never finish a journal or repair metadata; logs/status
may refuse pending ownership rather than attribute it arbitrarily.

Ordinary lifecycle operations retain registry version 1. The first nonempty explicit
apply upgrades shared state to version 2, retaining history and holds. All cooperating
clients sharing that user home must understand version 2 before applying. Older
coordinated P0/P1 binaries refuse that version in up/down without changing ownership
or runtimes; this does not make older uncoordinated commands safe. There is no
automatic downgrade. The registry affects every configured project under that home.

Plans and registry history contain sensitive canonical local paths and runtime
identities. Save plans outside repositories with private permissions as above; such
files are outside Git, not public fixtures or attachments. Diagnosis intentionally
does not write ignore rules. The user lifecycle directory is also machine-local.

Different users/homes, machines, manual Docker/Compose/Git, trusted shell hooks,
older clients, and externally changed configuration can bypass coordination.
Remote Docker endpoints are unsupported. A successful filtered fixture test proves
only that fixture view; unfiltered diagnosis/refusal and unfiltered end-to-end apply
must be reported separately. A clean independent local-socket daemon can validate
unfiltered apply without changing a user's existing runtime metadata.

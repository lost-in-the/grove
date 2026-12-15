# Metadata-only runtime reconciliation

This is an unreleased local CLI capability for macOS/Linux coordinated external
agent stacks. Use a verified build containing `reconcile`; do not assume an
installed release supports it. Resolver schema version 1 is unchanged.

Named-routing builds include the separate routing registry in safety snapshots and
retain its protections through all metadata operations. The
`/named-routing-1/vm-host-service-1/hold-sidecar-1` safety boundary rejects earlier
saved/pending plans in either direction without changing schema2/evidence2.
Regenerate plans; pending work requires its creator artifact and exact saved plan.
Completed slot-registry 1/2 state remains compatible. Reconciliation does not
release names or shared base-domain reservations.

## Diagnose, select, apply

Run from any subdirectory of a registered checkout:

```sh
umask 077
plan=$(mktemp "${TMPDIR:-/tmp}/grove-plan.XXXXXX")
grove reconcile --json > "$plan"
# Inspect actions and blocked reasons in the JSON; select exact action_id values.
grove reconcile --json --apply "$plan" --select '<action-id>,<action-id>'
```

Diagnosis always emits JSON with `schema_version: 2`, `plan_id`, `scope`,
`evidence` (including `model_version: 2`), `actions`, `blocked`, and optional `pending`. It does not create locks,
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
nonzero with structured JSON stderr. Apply returns `schema_version: 2`,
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

A new topology exclusion route does not require a foreign Git checkout. It requires
all members to have stable inspected states, service labels, existing canonical
working directories outside protected stack/pool/path affinity, a nonprotected and
non-slot namespace, and complete mount topology. Either there are no bind mounts,
or every bind source exists, canonicalizes outside protected roots/administration
paths, and has no protected common-Git affiliation. Ordinary non-Git files and
directories qualify; a failed Git probe is different from a successful
not-a-repository result. Linked-worktree and symlink aliases remain relevant.
The existing different-registered-Git-witness route retains its previous bounds
for incomplete-label projects. Positive relevance wins over either route.

Topology is not inferred from Docker `Mounts` alone. Strict reconciliation inspection
requires explicit container identities/state, a present `Mounts` array, `HostConfig`
with mandatory `Binds`/`VolumesFrom` fields, and image-volume declarations. It corroborates
configured binds/volumes against observed destinations and incorporates
`HostConfig.Tmpfs` and configured tmpfs mounts, including options. Docker may omit
unused `HostConfig.Mounts` and `HostConfig.Tmpfs`; missing required structures, malformed values,
contradictory channels and incomplete IDs refuse. Inspected masked/readonly paths
and device destinations also remain explicit; checkout targets overlapping
Docker-managed system paths are unsupported. This describes inspected configured
mount channels, not arbitrary mounts introduced later inside a container or by
noncooperating runtime extensions.

A bind resolving to the independently verified common Git administration directory
(or another repository's `.git` administration directory where `git rev-parse
--show-toplevel` reports `must be run in a work tree` and `--git-common-dir`
resolves cleanly) supplies `git_metadata` affiliation, not executable checkout
identity. A `.git` basename alone supplies no proof. Corrupt, unresolved or
contradictory metadata remains blocked where it can affect safety.

Model 2 records typed mount evidence: container/service, configured target or null,
raw and canonical sources, resolution state, destination relationship, role,
channel/options and Git affiliation. Equal/ancestor/descendant targets are not
auxiliary. Known descendant data/volume/tmpfs overlays remain explicit without a
claim that all files below the root come from the checkout. Unresolved overlapping
binds and foreign checkout subdirectories/aliases contradict a hold's identity.
Metadata affiliation does not excuse an overlapping destination. For a hold, a
configured lifecycle service must still uniquely establish checkout-root ownership;
unmanaged zero-bind sidecars (for example Redis) and unmanaged same-checkout
subdirectory sidecars (verified via Git witness against the managed owner, with no
foreign overlap or ancestor/equal overlay) also pass hold mount-topology proof,
while foreign checkouts, arbitrary unresolved binds, and unmanaged ownership still
fail closed.

Absent Docker Desktop / OrbStack VM virtual host-service sockets directly under
`/run/host-services/*.sock` (non-empty socket stem, clean ENOENT path outside all
protected paths, and strictly outside configured checkout targets) are classified as
`SourceState: "vm_host_service"` / `Role: "vm_host_service"` rather than
`auxiliary_unresolved` so running macOS slots and unrelated projects mounting
`/run/host-services/ssh-auth.sock` do not globally block reconciliation. They still
fail closed if they exist as host symlinks, overlap protected paths, or mount at,
above, or inside a checkout target. Broad VM host-mount prefixes (such as
`/run/desktop/mnt` or `/host_mnt`) are never allowed.

For all other paths, only an individually selected `hold_conflict` can retain a
narrowly unresolved auxiliary bind: its source is well formed and absent with a
canonical existing ancestor (ENOENT), its service/target is explicitly configured,
and its destination is strictly outside the checkout target. Permission/I/O errors,
symlink loops, unknown targets and malformed paths do not qualify. Exact unique
checkout-root/service/project/stack proof is still required. All relevant groups and
unknown auxiliary facts stay visible and fingerprinted. The resulting hold preserves
the selected pool/slot, expected and observed namespaces, original record and
whole-project container IDs; it does not grant ownership or free capacity.

The auxiliary exception never applies to `release_empty_reservation`,
`retire_intent` or `retire_hold`. Safety-relevant unresolved sources still block
absence-based release. A mixed batch with an invalid release fails before pending
writes, even if its hold action is valid. Existing holds may therefore remain
protected until further evidence supports retirement.

Only wholly proven-disjoint groups are omitted from safety hashes. Every queried
project is inspected and classified again on apply and pending retry. New members,
namespace/slot/stack affinity, source resolution or Git identity, configured targets,
and tmpfs/topology changes invalidate stale safety. Genuinely disjoint churn does
not. The complete selected batch is revalidated against shared capacity/namespaces.
This proof concerns Grove metadata ownership, not isolation of arbitrary ports,
volumes, databases or networks. No container exec/probe, Compose invocation or
write occurs during diagnosis.

## Plan compatibility

Reconciliation plan/result schema 2 and evidence model 2 are the only application
contract supported by this build. Resolver v1, capability envelope v1,
lifecycle/verified-entrypoints v1 and completed registry v2 hold semantics remain
unchanged. The offline declaration advertises `reconcile.schema_versions: [2]`.
Consumers requiring reconciliation v1 must refuse this candidate until explicitly
updated and independently validated; no silent binary substitution or released
version floor is implied.

Regenerate old saved plans. An old-model pending transaction requires its original
saved plan and a compatible creator artifact; there is no schema 1 evaluator or
automatic journal migration. Pending storage does not identify the creator artifact
or model, so diagnosis does not invent that provenance from an opaque hash.
Domain-separated model-2 safety plus exact plan/input hashes prevent cross-model
completion. New pending state still blocks older coordinated mutations, and older
application refuses the new plan. Completed holds keep their existing registry2
shape and protection; compatibility claims require tests of the actual older
binary, not a blanket assertion about old clients.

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

## Explicit root targets outside managed services

An exact `external.mount_dests[service]` entry can establish a reconciliation
root target for an otherwise unmanaged service only when that container has a
unique inspected bind at the target, resolving exactly to an independently
verified registered Git checkout root. A default/global target or
`non_blocking_services` entry alone does not qualify. An unused target, subtree,
file, unresolved root, or contradictory overlay cannot supply this proof.

This is the existing cross-command root-target declaration, not observation-only
configuration. It changes neither lifecycle service membership nor hold-owner
discovery. Every member of a selected hold project still must agree with the
managed service's verified owner; foreign roots and overlays refuse. The auxiliary
exception remains capacity-preserving and hold-only. Explicit `mount_dests` entries
still require exact checkout-root binds (no subtree interpretation for configured
root targets); unmanaged same-checkout subdirectory sidecars are verified separately
through hold topology and final checkout-project validation without granting
ownership. An explicit `/app` entry preserves resolve's existing default `/app`
behavior; other target values can change resolve's identity checks.

The schema remains 2, and safety hashes distinguish the
`/explicit-root-target-1/named-routing-1/vm-host-service-1/hold-sidecar-1` proof
revision. Pre-fix saved plans must regenerate. Pending transactions must finish
using their exact creator artifact and saved plan; old/new artifacts refuse each
other's pending safety rather than reinterpret it. Completed registry2 holds keep
the same representation and protection.

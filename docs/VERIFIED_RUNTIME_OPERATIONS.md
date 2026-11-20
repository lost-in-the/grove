# Checkout-owned runtime operations

This unreleased capability extends [local lifecycle coordination](LIFECYCLE_COORDINATION.md)
to native operations and managed worktree paths. It applies when external agent
stacks are enabled with a template. Projects without agent stacks retain their
local/shared behavior. The version 1 `resolve` contract remains read-only and unchanged.

The offline [capability declaration](RUNTIME_CAPABILITIES.md) names this included
and refused surface as `verified_entrypoints.contract_version = 1`. It describes
implemented behavior, not current project readiness, other-client safety, or
interactive dashboard validation.

## Ownership contract and entrypoint inventory

Every applicable entrypoint uses the canonical caller or explicitly selected Git
worktree path. Shell slot/project exports and directory names cannot select a
runtime. Service bind mounts, Compose labels, expected namespace and stack directory,
local reservations, and shared claims must agree. Lost local metadata can use a
unique verified runtime; conflicting, ambiguous, corrupt, or unknown evidence fails
closed. The entrypoints below never silently fall back to the shared stack in an
agent-enabled project. Direct CLI plain `up` with no isolated evidence retains
its previously documented shared-mode behavior; use `up --isolated` for first
isolated allocation.

| Entrypoint | Previous selection | Current behavior |
| --- | --- | --- |
| `logs [service]` | Basename slot lookup or shared Compose | Verified running or stopped container ID; select one service for follow, or `--follow=false` for all configured services |
| `kick` / `restart [services...]` | Basename slot lookup or shared Compose | Verify every selected service is running before restarting immutable IDs under the lifecycle lock |
| Typed `docker:compose`, `mode = "exec"` hook | Compose project/service or shared fallback | Require the hook's target checkout and a configured service; execute its verified running ID under coordination |
| `to` / `switch`, including dashboard switch | Strategy chosen by shell agent mode | Existing switch policy gates coordinated source down and destination up; actual previous checkout identity controls auto-stop |
| Self-switch | Shared env's configured checkout | Resume the current checkout without stopping it first |
| Creation/fetch/adoption auto-up, including dashboard | Raw strategy up | Coordinated resume; no first shared fallback; explicit agent mode still establishes isolated intent |
| `rm`, `trim` / `clean`, dashboard delete | Warn on teardown failure, release by basename, then delete | Required hook failures abort; verify identity, stop only owned runtime, then remove Git checkout under one lifecycle lock |
| Direct plugin pre-remove hook | Raw teardown/release | Refuse unless the managed removal guard owns teardown |
| Typed `docker:compose`, `mode = "run"`; service-backed `grove test` | Ephemeral Compose container | Refuse in agent-enabled projects until ephemeral ownership has a coordinated contract |
| Typed `docker:exec` named-container hook | Mutable container name | Refuse; migrate to `docker:compose` with `mode = "exec"` and a configured service |
| CLI/dashboard rename | Move checkout path without runtime migration | Refuse in agent-enabled projects pending explicit identity migration |
| Herdr external removal event; orphan-state `repair` | Drop state after checkout disappeared | Retain metadata and report reconciliation required; `repair --dry-run` remains diagnostic |

Use `grove up --isolated` once in a new checkout. Later plain `up`, enabled
switch auto-start, and auto-up can resume its known intent. `new --up` without
prior intent or explicit agent mode reports failure and retains the new checkout;
run `up --isolated` there. `container_switch` remains off by default, `--up`
overrides that gate, and `--peek` skips switch hooks. `auto_stop` is off by default
for checkout-owned stacks; enabling it stops only the actual source checkout.
A switch is two coordinated operations, not an atomic transfer: destination
failure can leave the source stopped, with its intent retained for retry.

Required typed hooks return failure to the invoking command. Optional hook failure
policy still applies, but a refused Docker action is never executed. Trusted shell
hooks and non-container test commands remain arbitrary user code, outside the
cooperative runtime guarantee; migrate Docker mutations to supported typed hooks.

## Removal and recovery boundaries

Main and Git-locked worktrees are rejected before runtime teardown. Managed removal
holds the user lifecycle lock through inspection, teardown, release, and Git removal.
Mutating Git children inherit the lock descriptor, just as Compose does. A concurrent
Grove startup waits until removal completes and then fails if the checkout is gone.
A failed teardown retains both checkout and reservation. A failed Git removal after
successful teardown leaves stopped intent: retry removal or resume with plain `up`.
Only successful Git removal clears that checkout's zero-slot intent.

An interrupted metadata cleanup can leave conservative stopped intent after Git
removal. Already-missing checkouts, manual Git/editor/Herdr removals, historical
namespace mismatches, and inconsistent legacy ledgers use the separate explicit
[reconciliation contract](RUNTIME_RECONCILIATION.md); insufficient proof still blocks.
Repeated `down` is idempotent; repeated `rm` reports that the target
is missing and does not infer ownership or delete other state. Unknown containers
and volumes are never reclaimed. External shell hooks, manual Compose/Git clients,
older binaries, other users/homes, and other machines can bypass coordination.

Logs perform read-only ownership inspection without creating coordination files
and use only the captured ID. Concurrent teardown may end logs or report that ID
missing; it cannot retarget
a replacement container. Restart and exec hold coordination until their client
exits, including if Grove alone is killed. There is no lifetime lease or distributed
transaction. Remote endpoints and unsupported platform locking still fail closed.

## Validation boundaries

Fresh-process disposable Docker tests cover subdirectory/stale-env routing,
lost-ledger logs/restart, stopped logs, corrupt state, required typed exec hooks,
unsupported hook refusals, self-switch, automatic stop/resume, first-allocation
refusal, failed teardown, Git-locked removal, and gated removal/start contention.
An unrelated sentinel and shared env remain unchanged. Unit tests cover ambiguous,
foreign, unknown, and corrupt ownership refusals. Dashboard paths share these
helpers and have package regression coverage; interactive dashboard behavior is
not established by the Docker CLI tests. Resolver and coordinated up/down tests
remain separate regression gates. No stale-state repair is implemented here.

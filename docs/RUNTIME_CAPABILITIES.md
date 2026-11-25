# Offline runtime capability preflight (unreleased)

`grove capabilities --json` declares the contracts compiled into this binary. It
works outside Git without reading project/configuration/registry state, probing
Git/Docker, starting subprocesses, contacting a network, or writing files. Explicit
`--check-update`, logging selectors and stale slot/project exports do not change
that behavior. It does not establish project readiness or authorize any mutation.

Success is always JSON on stdout with empty stderr, including `--help`, `help capabilities`, and
`--json=false`. There are no positional arguments. Invalid flags/arguments exit 4
with the existing `{error, code, message, suggestions}` JSON error on stderr and
empty stdout. Logging is configured with `GROVE_LOG`; there is no `--log` flag.
This command has no installation, migration, startup or update side effect.

## Schema version 1

An example with unavailable VCS metadata:

```json
{
  "schema_version": 1,
  "build": {
    "version": "0.10.0-dev",
    "revision": null,
    "modified": null,
    "os": "darwin",
    "arch": "arm64"
  },
  "capabilities": {
    "checkout_identity": {
      "schema_versions": [1],
      "read_only": true,
      "normalization": "grove_short_name_dns_v1",
      "platform_supported": true
    },
    "named_routing": {
      "contract_version": 1,
      "registry_version": 1,
      "activation": "configured_startup",
      "collision_scope": "local_user_home_domain_named_clients",
      "older_clients_guarded": false,
      "platform_supported": true
    },
    "resolve": {
      "schema_versions": [1],
      "read_only": true,
      "identity": "container_id",
      "platform_supported": true
    },
    "lifecycle": {
      "contract_version": 1,
      "coordination": "local_user_home",
      "registry_read_versions": [1, 2],
      "registry_write_versions": [1, 2],
      "registry_upgrade": "explicit_reconcile_apply",
      "platform_supported": true
    },
    "verified_entrypoints": {
      "contract_version": 1,
      "platform_supported": true
    },
    "reconcile": {
      "schema_versions": [2],
      "diagnosis_read_only": true,
      "apply": "selected_metadata_only",
      "platform_supported": true
    }
  }
}
```

Every shown property is required. `revision` is an embedded full Git object ID or
null; `modified` is an embedded boolean or null. Missing, malformed or conflicting
Go VCS metadata produces null for the affected field, never an inference from a version label or an
injected display commit. A clean label does not imply a clean build. `os` and
`arch` describe the compile target. No local paths, remote URLs, hostnames, config,
environment dump, current registry contents or runtime identities are included.

`platform_supported` declares implemented/documented support for macOS and Linux
local-socket workflows. It is false on other compile targets, including Windows;
the declaration still succeeds there. It never reports daemon availability,
project configuration, permissions or ownership. Capabilities and embedded
provenance are declarations, not build attestation or a checksum policy.

## Full-workflow consumer gate

Before invoking any mutating operation, a consumer must reject nonzero command
exit, malformed/trailing JSON, unknown envelope schema, missing required fields,
wrong field types or incompatible required contracts. Unknown unrelated additional
fields are tolerated at every object level. Do not parse help/version text, choose
a different binary silently, or fall back to shared mode on a failed preflight.

For the complete coordinated workflow, require:

| Property | Required value/type |
| --- | --- |
| `schema_version` | Integer 1 |
| `build.version`, `build.os`, `build.arch` | Nonempty strings |
| `build.revision`, `build.modified` | Present, respectively full hexadecimal Git ID or null; boolean or null |
| `resolve.schema_versions` | Integer array containing 1 |
| `resolve.read_only`, `resolve.platform_supported` | Boolean true |
| `resolve.identity` | String `container_id` |
| `lifecycle.contract_version` | Integer 1 |
| `lifecycle.coordination` | String `local_user_home` |
| `lifecycle.registry_read_versions`, `lifecycle.registry_write_versions` | Integer arrays containing 2 |
| `lifecycle.registry_upgrade` | String `explicit_reconcile_apply` |
| `lifecycle.platform_supported` | Boolean true |
| `verified_entrypoints.contract_version` | Integer 1 |
| `verified_entrypoints.platform_supported` | Boolean true |
| `reconcile.schema_versions` | Integer array containing 2 |
| `reconcile.diagnosis_read_only`, `reconcile.platform_supported` | Boolean true |
| `reconcile.apply` | String `selected_metadata_only` |

Capability rows are under `capabilities`. Version arrays contain positive integers;
additional advertised versions do not remove support for the required known one.
Strings such as `"1"`/`"true"`, numeric booleans, and null required contracts are
not coercible substitutes. A consumer can require a smaller documented subset
for a narrower read-only task; it must not infer omitted mutation support.

The opt-in [named routing workflow](CHECKOUT_NAMED_ROUTING.md) additionally requires
every `checkout_identity` and `named_routing` field with the exact types/values shown
above. Their registry version refers to the **separate routing file**, not the slot
registry. `older_clients_guarded: false` is an explicit limitation: older native
clients remain usable but ignore name protection. Baseline lifecycle preflight alone
is insufficient for this workflow. The endpoint remains offline; `identity` itself
reads local Git/configuration/claims and cannot promise DNS/TLS readiness.

Generic [response fixtures](../testdata/capabilities/preflight.json) cover valid,
additive, missing, wrong-type, unknown-contract and unsupported-platform responses.
The [test-only consumer](../internal/capabilities/preflight_test.go) demonstrates
rejection before a mutation callback. These are protocol examples, not a shipped
adapter or proof that an arbitrary downstream client enforces the contract.

## What the contract versions cover

- Resolver schema 1: read-only canonical checkout/service/bind identity snapshot;
  execute only `state = running` using the captured immutable container ID.
  Stopped/missing/ambiguous/unknown are not executable states. The snapshot is not
  a runtime lease or application health check.
- Lifecycle contract 1: [same-user/home coordination](LIFECYCLE_COORDINATION.md),
  canonical durable claims, allocation/start/teardown ordering, failed-start retry
  reservations and exact ownership routing. Registry versions describe formats
  understood, not the current on-disk format. Ordinary operations preserve v1;
  only selected explicit reconciliation upgrades to v2.
- Verified entrypoints contract 1: the complete included/refused surface in
  [verified runtime operations](VERIFIED_RUNTIME_OPERATIONS.md). Native logs may
  use stopped immutable identity; restart and supported typed exec require
  verified running IDs. Switch/auto-start/auto-stop and managed removal/cleanup use
  coordinated canonical ownership. Pending reconciliation and held ownership block
  applicable mutation. Unsupported ephemeral/named execution, rename and unknown
  orphan cleanup refuse. Arbitrary shell hooks/manual commands are outside this
  contract; the declaration is not an interactive dashboard acceptance claim.
- Reconciliation schema 2 / evidence model 2: [read-only plans and selected metadata-only apply](RUNTIME_RECONCILIATION.md),
  non-owning holds, revalidated batch selection and protected pending recovery.
  No container/volume deletion, relabeling, registration pruning or shared-env
  changes. Invalid Git registrations and uncertain inventory still block.

## Minimum build and rollout

No released-version minimum is claimed for this unreleased capability. The local
preflight baseline is the first independently accepted exact P3 artifact, recorded
with its checksum at acceptance. The previously accepted P2 build has no endpoint. The earlier capability-enabled
local baseline advertised reconciliation1; it does not satisfy this candidate
model2 workflow. Existing consumers requiring1 intentionally refuse this build
until schema2 is coordinated and independently accepted.
A version label or arbitrary newer commit is not proof of these contracts. A
released floor can be documented only after a release actually contains them.
Checksum allowlisting is a separate downstream deployment policy.

Before explicit apply upgrades the shared registry, every cooperating client using
that home must support v2. Known older coordinated up/down refusal does not make
other old commands safe, and probing an unknown old binary cannot retrofit this
endpoint's guarantees into it. No configuration migration is introduced here.
Distributed installed-skill publication/version bump remains gated on the release
that ships the capability; unreleased docs are not installation instructions.

After preflight, use `up --isolated` for first allocation. Later plain `up` can
resume verified runtime/reservation/intent. Fresh plain `up` still follows existing
local/shared semantics; capability reporting does not establish isolation intent.
Use `down` for safe owned teardown, `ps --json` for listing, and
`logs <service> --follow=false` for an ID-based snapshot. No slot/project exports
are needed for checkout identity. Multiplexer suppression is a separate concern.

Treat actual command errors as failures and inspect local structured diagnostics.
Do not start, repair or migrate automatically because capability checks passed.
Same-user/home cooperative clients and local sockets remain the supported boundary;
manual/older clients, different users/machines and out-of-band changes can bypass it.
Database, network, port and volume sharing are determined by templates, not by
`--isolated` or this declaration.

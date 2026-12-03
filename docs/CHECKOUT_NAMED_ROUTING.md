# Checkout names and local routing (unreleased)

Named routing uses Grove's short checkout alias, independently of branch and slot.
For example, `sample-feature` displayed as `feature` gets `feature.example.test`.
It is routing metadata, never authorization to execute in or stop a container.
Resolver schema 1 and numeric Compose project/slot identities are unchanged.

## Configuration and preflight

Enable explicitly in the main checkout's configuration or local overlay:

```toml
[plugins.docker.external.agent]
url_pattern = "https://app.{domain}"

[plugins.docker.external.agent.named_routing]
base_domain = "example.test"
```

The base must be a lowercase ASCII DNS domain without a scheme, port, wildcard,
trailing dot or empty label. Existing external agent/template/service configuration
is still required. No configuration or installed binary is migrated automatically.
Require the additional [capability fields](RUNTIME_CAPABILITIES.md) before using this
workflow. Older binaries remain compatible with slot registry versions 1/2, but
**do not enforce named-route claims**. Capability/checksum enforcement belongs to
the invoking client; Grove does not silently substitute another binary.

## Read identity before preparing TLS

From a linked checkout or any subdirectory:

```sh
grove identity --json
```

```json
{
  "schema_version": 1,
  "checkout": {"path": "/workspace/sample-feature", "name": "feature", "is_main": false},
  "dns": {"label": "feature", "prefix": "feature.", "suffix": ".feature", "domain": "feature.example.test"}
}
```

All fields are required and typed as shown. Main reports `name: "root"`,
`is_main: true`, empty label/prefix/suffix, and the configured base as domain.
Identity reads canonical Git registrations, naming configuration and shared claims.
Git location/config overrides are sanitized. It never queries Docker, creates
locks, writes files, migrates state/excludes, runs hooks, logs, or checks updates.
Successful invocation emits JSON stdout; invalid input/configuration/identity or
conflicting/corrupt claims return exit 4 with structured JSON stderr and empty stdout.
Help remains ordinary command help. The result is a snapshot, not a reservation,
DNS/TLS readiness check, or runtime lease. Startup revalidates under coordination.

Normalization `grove_short_name_dns_v1` lowercases ASCII letters, collapses runs of
`.`/`_`/`-` to one hyphen, and removes leading/trailing separators. Other characters,
an empty result, labels longer than 63 bytes and full domains longer than 253 bytes
are rejected. There is no transliteration, truncation, hash suffix, branch-derived
name, or slot-derived name. A raw Git worktree unmatched by the naming pattern
keeps its directory basename, just as Grove's short-name display does. Normalized
collisions among registered linked checkouts fail before routing, even before startup.

## Authoritative template inputs

Configured lifecycle Compose invocations receive these values from verified local
identity, replacing inherited `GROVE_CHECKOUT_*` exports:

| Variable | Linked example | Shared main |
| --- | --- | --- |
| `GROVE_CHECKOUT_NAME` | `feature` | `root` |
| `GROVE_CHECKOUT_IS_MAIN` | `false` | `true` |
| `GROVE_CHECKOUT_DNS_LABEL` | `feature` | empty |
| `GROVE_CHECKOUT_DNS_PREFIX` | `feature.` | empty |
| `GROVE_CHECKOUT_DNS_SUFFIX` | `.feature` | empty |
| `GROVE_CHECKOUT_DOMAIN` | `feature.example.test` | `example.test` |

Use `${GROVE_CHECKOUT_DOMAIN:?required}` as the application base domain and, for
example, `app.${GROVE_CHECKOUT_DOMAIN}` for an application host. TLS helpers must
consume the same `dns.domain`, not independently normalize names or reconstruct
the domain from inherited application environment. In named mode, inherited
`AGENT_SLOT`/`COMPOSE_PROJECT_NAME` do not retarget shared main; isolated commands
still receive their verified numeric slot and explicit Compose project argument.
Unnamed Compose invocations clear routing exports rather than trusting stale values.

URLs support `{domain}`, `{name}` (normalized DNS label), `{name_prefix}`,
`{name_suffix}`, and the existing `{slot}`. Startup and status use recorded checkout
identity; unresolved named URLs are omitted rather than guessed from a slot/basename.

## Lifecycle and collision protection

First linked startup requires `grove up --isolated`. Later plain `up` resumes
canonical isolated runtime/reservation/intent. A named linked checkout never falls
back to the shared stack. Shared main uses plain `up`; isolated main is refused.
Down, switch teardown and removal reuse the recorded name or refuse identity drift.
Restart/typed execution retain verified running immutable-ID routing. Read-only logs
and resolver keep their existing runtime identity contracts.

Configured startup (`activation: "configured_startup"`) writes a separate version 1
`$HOME/.config/grove/lifecycle/routing.json` under the same host/user lifecycle lock,
before Compose. It records exclusive full-domain claims with canonical checkout and
Git common-directory identity, and reserves shared base domains against linked-route
shadowing. Shared base reservations are namespace protection, not ownership. There
is no implicit pairing of linked projects: equal full domains conflict across pools
and projects. Different configured base domains may yield distinct domains for the
same alias. Protection covers previously recorded cooperating clients and the current
repository's registered names; identity cannot discover every never-started project.

The lock is held through the lifecycle transaction, including live mutating children,
not the container lifetime. Name persistence precedes slot/local writes, so interrupted
or failed startup retains retry intent. Name/base claims survive down, slot reallocation,
and removal. Alias/base/common-identity drift fails closed; restore the recorded
configuration for retry. Automatic rename, pairing and stale-name release are outside
this increment. An absent checkout is not evidence that its name is safe to reassign.
Do not delete or hand-edit claims to bypass a conflict.

The separate file does **not** upgrade slot registry versions 1/2 or make older,
manual, different-user/home, or cross-machine clients safe. Use named-capable clients
for every participant in named routing. No claim is made about arbitrary proxy rules,
ports, volumes, DNS, TLS or application health. Templates still determine database and
resource sharing. Interactive dashboard acceptance is separate from native CLI proof.

Reconciliation includes routing claims in its safety snapshot and never releases
them. Saved/pending plans from before the `/named-routing-1` safety boundary are not
reinterpreted; regenerate fresh plans, or finish pending recovery with its creator
artifact and exact saved plan before startup. Routing state, saved plans and history
contain sensitive machine-local paths; keep them private and out of public fixtures.

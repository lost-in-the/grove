# Isolated Docker Slots

Read this file when running multiple agents in the same repository simultaneously, when you need each agent to have its own Docker stack with unique ports, or when `grove ps` output needs interpretation.

## What Isolated Slots Are

Isolated slots are separate Docker Compose stacks, one per agent session, running in parallel within the same repository. Each slot gets a unique port offset so services don't conflict. Database, volume, network, and routing isolation depend on the template; resources may remain shared.

Slots are numbered from 1. The main (non-isolated) stack is not a slot (slot 0 means "none").

In agent mode (`GROVE_AGENT_MODE=1` with agent stacks enabled), `grove to` never moves the stack. With `--up`, a worktree without a slot gets an `agent mode:` notice on stderr, so start an isolated stack for it with `grove up --isolated`.

## Starting an Isolated Stack

**Allocate the next free slot automatically:**

```bash
grove up --isolated
```

Grove picks the lowest free slot, starts the stack, and prints the slot number. There is no flag to request a specific slot.

## Stopping an Isolated Stack

```bash
grove down               # stop and release the current worktree's isolated stack
grove down feature-auth  # stop and release another worktree's isolated slot from any checkout
```

Without an argument, run it from the worktree. Passing `[worktree]` resolves that worktree and stops/releases its isolated slot from any checkout (verify support via `grove down --help` on older builds); the named form is restricted to isolated slots and is refused in local mode or in external mode without enabled agent stacks. In v0.12.0+ builds with checkout-owned lifecycle support, when agent stacks are enabled, teardown requires verified checkout ownership and never falls through to the shared stack. For a canonical local reservation with `containers: 0` (and `foreign` omitted), `grove down [worktree]` releases the stale slot; for a legacy reservation without a verified checkout path and with `containers: 0`, `grove down` refuses and `grove reconcile --json` should be used to inspect it. For a reconciliation hold (`held: true`), `grove down` cannot retire the hold: remove any remaining containers from their owning checkout first, then retire the hold via `grove reconcile --json` (or retire directly via `grove reconcile --json` when `containers: 0`). For an ordinary foreign stopped slot (`foreign: true`, `held` omitted, `running: false`), run coordinated `grove down` from the owning checkout rather than raw `docker compose` removal.

## Inspecting Active Slots

```bash
grove ps --json
```

Output schema (one object per active slot):

```json
[
  {
    "slot": 1,
    "worktree": "project-feature",
    "compose_project": "project-agent-1",
    "url": "http://localhost:3100",
    "running": true,
    "containers": 2
  },
  {
    "slot": 2,
    "worktree": "project-stale",
    "compose_project": "project-agent-2",
    "url": "http://localhost:3200",
    "running": false,
    "containers": 0
  },
  {
    "slot": 3,
    "foreign": true,
    "held": true,
    "running": false,
    "containers": 0
  }
]
```

- `slot` — 1-based slot number
- `worktree` — full worktree name (`{project}-{name}`); omitted for `foreign: true`
- `compose_project` — Docker Compose project name (`{project}-agent-{N}`); omitted for empty reconciliation holds (`held: true`, `containers: 0`)
- `url` — service URL if configured; omitted if not applicable or `foreign: true`
- `foreign` — `true` when held by another grove project sharing the same compose stack or by a reconciliation hold (omitted otherwise)
- `held` — `true` when the slot is set aside by a reconciliation hold (omitted when `false`); retire via `grove reconcile --json` rather than `grove down`
- `running` — `true` if at least one container in the slot's compose project is running right now
- `containers` — non-optional integer count of Docker containers currently present for the compose project (`0` for a local reservation or empty reconciliation hold with no containers; `>= 1` when running or stopped containers exist). Before relying on `containers` or `held` on older builds, inspect a nonempty JSON response or consult documentation for the installed build. An empty array cannot establish field support; `ps --help` and capabilities do not declare individual JSON fields.

## Configuration

Cap the number of concurrent isolated slots in `.grove/config.toml`:

```toml
[plugins.docker.external.agent]
max_slots = 4
```

Attempting `grove up --isolated` when all slots are occupied returns an error.

## Port Offset Scheme

Each slot receives a unique port offset applied to all services in the stack. The exact offset values and base ports are repo-specific — see [`docs/AGENT_GUIDE.md`](https://github.com/lost-in-the/grove/blob/main/docs/AGENT_GUIDE.md) §7 for the complete port allocation pattern and how to read the offset for a given slot.

## Recommended Agent Setup Block

```bash
export GROVE_AGENT_MODE=1
export GROVE_NONINTERACTIVE=1
export GROVE_TUI=0

# Start the isolated stack (grove allocates the slot)
grove up --isolated

# ... do work ...

# Tear down when done
grove down
```

## Further Reading

See [`docs/AGENT_GUIDE.md`](https://github.com/lost-in-the/grove/blob/main/docs/AGENT_GUIDE.md) §7 for the complete multi-agent Docker pattern, including port offset tables and coordination strategies for agent teams.


In v0.12.0+ builds with checkout-owned lifecycle support, plain `grove up`
resumes known isolated intent; `grove down` refuses unknown ownership instead of
falling through to shared teardown. Successful teardown remembers intent without
holding a numbered slot. Keep `.slots.json` and `.slots.json.intents` machine-local.
Older releases do not provide these guarantees.

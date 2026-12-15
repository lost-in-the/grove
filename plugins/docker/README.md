# Docker Plugin

Unreleased [checkout named routing](../../docs/CHECKOUT_NAMED_ROUTING.md) provides
read-only identity before startup and authoritative domain exports for configured
Compose templates. It preserves resolver v1 and numeric project/slot identities.

The Docker plugin provides automatic container lifecycle management for Grove worktrees. It supports two modes: **local** (each project has its own compose file) and **external** (services defined in a shared, central compose setup).

## Features

- **Stack management**: `grove up` and `grove down` bring the stack to the worktree you are in and stop it. `grove to` moves you only; add `--up` (or set `container_switch = "auto"`) to bring the stack as you move
- **Multi-compose file support**: Supports docker-compose.yml, docker-compose.yaml, compose.yml, compose.yaml
- **Service-level control**: Manage individual services or all at once
- **Log streaming**: Tail logs from running containers
- **Modern Docker Compose**: Uses `docker compose` (Compose v2)
- **External compose mode**: Manage projects whose Docker services live in a shared orchestrator directory

## Commands

### `grove up`

Bring the stack to the worktree you are in, and start it. In external mode this writes `env_var` to the env file first.

```bash
grove up              # Bring the stack up in the background (default)
grove up --detach=false  # Bring the stack up in the foreground
```

**Options:**
- `-d, --detach` - Run containers in the background (default: true)

### `grove down [worktree]`

Stop the stack. In external mode without agent stacks, `grove down` (without arguments) stops the one shared stack and, when it is on another worktree, says so first. With agent stacks enabled, passing `[worktree]` stops and releases that worktree's isolated slot from any checkout. The named form (`grove down <worktree>`) is restricted to isolated slots and is refused in local mode or in external mode without enabled agent stacks.

```bash
grove down                # Stop the current worktree's stack
grove down feature-auth   # Stop and release feature-auth's isolated slot
```

### `grove logs [service]`

View logs from running containers.

```bash
grove logs           # Show logs from all services
grove logs web       # Show logs from 'web' service only
grove logs -f=false  # Show logs without following
```

**Options:**
- `-f, --follow` - Follow log output (default: true)

### `grove restart [service]`

Restart container services.

```bash
grove restart        # Restart all services
grove restart web    # Restart 'web' service only
```

## Modes

### Local Mode (default)

Each worktree has its own `docker-compose.yml`. Commands run in the worktree directory. This is the default behavior when no `mode` is specified.

### External Mode

For projects whose Docker services are defined in a shared, external compose setup (e.g., a central `shared-infra` directory that orchestrates multiple apps). In this mode:

- Commands run in the **external compose directory**, not the worktree
- Grove writes an **environment variable** (e.g., `APP_DIR=./myapp-feature`, relative to the compose directory) to an **env file** in the compose directory, then passes `--env-file` to every `docker compose` call so compose reads the correct worktree path
- Only the **configured services** are managed (shared infra like MySQL/Redis is untouched)
- `grove down` uses `docker compose stop` (not `down`) to preserve the shared network
- `grove new` **copies credentials** and **creates symlinks** from the main worktree
- `auto_stop` defaults to **true** (prevents stale services pointing to the wrong worktree)

### Isolated Stack Mode

Isolated stacks allow multiple independent Docker environments to run simultaneously for the same worktree. Each slot has a separate Compose project. Database, volume, network, and routing isolation depend on the template; these resources may still be shared.

**Starting an isolated stack:**

```bash
grove up --isolated          # Allocate the lowest free slot and start services
```

Discovery includes running and stopped containers labeled with the external root or
the first template's directory. `grove ps` and isolated startup fail when Docker
cannot be queried or multiple Compose projects claim one slot. `grove ps --json`
always reports a non-optional `containers` count alongside `running` and an optional
`held: true` boolean for reconciliation holds (omitted when `false`), distinguishing
stopped existing-container stacks (`running: false`, `containers > 0`), local
reservations with no containers (`foreign` omitted, `running: false`, `containers: 0`),
and empty reconciliation holds (`foreign: true`, `held: true`, `containers: 0`, omitting
`worktree`, `url`, and `compose_project`). In human output, canonical zero-container
reservations appear as stale and can be released with `grove down <worktree>`, whereas
legacy zero-container reservations without a verified checkout path are refused by
`grove down` and point to `grove reconcile --json`. Reconciliation holds (`held: true`)
display as `reconciliation hold (no containers)`, `(stopped; reconciliation hold)`, or
`(reconciliation hold)` and must be retired via `grove reconcile --json` (after separately
removing any remaining containers from their owning checkout). Ordinary stopped foreign
stacks recommend running coordinated `grove down` from the owning checkout.

CLI `up` resumes verified checkout-owned isolated intent even in fresh processes.
CLI `down` requires verified isolated ownership when agent stacks are enabled,
retains intent after freeing the slot, and never falls through to shared teardown.
See [checkout-owned lifecycle](../../docs/COMMAND_SPECIFICATIONS.md#checkout-owned-isolated-lifecycle)
for recovery and ledger compatibility, and [lifecycle coordination](../../docs/LIFECYCLE_COORDINATION.md)
for cross-project pool configuration and transaction limits.

The slot is allocated automatically (lowest free, numbered from 1); there is no
`--slot` flag. Each isolated stack gets:
- A unique compose project name (`{project}-agent-{N}`, where N is the slot)
- Its own set of containers with port offsets based on the slot number
- Database and volume separation as defined by the template

**Checking active stacks:**

```bash
grove agent-status           # Human-readable table of active isolated stacks
grove agent-status --json    # Machine-readable JSON output
```

**Stopping an isolated stack:**

```bash
grove down                   # Auto-detects and stops the current worktree's stack
grove down feature-auth      # Stops and releases feature-auth's isolated slot from any checkout
```

#### Configuration

Configure isolated stacks in `.grove/config.toml`:

```toml
[plugins.docker.external.agent]
max_slots = 5           # Maximum concurrent isolated stacks (default: 5)
network = "shared"      # Docker network for isolated stacks
url_pattern = "http://localhost:30{slot}0"  # URL template; {slot} is substituted
```

#### Agent Config Reference

| Field | Default | Description |
|-------|---------|-------------|
| `max_slots` | `5` | Maximum number of concurrent isolated stacks |
| `network` | `"shared"` | Docker network name for inter-service communication |
| `url_pattern` | `""` | URL template; `{slot}` is replaced with the allocated slot number |

#### Example Workflow

```bash
# Developer is working normally
grove to feature-x
grove up                     # Start dev stack

# Agent 1 needs its own environment
grove up --isolated          # Gets slot 1, starts services on offset ports

# Agent 2 also needs an environment
grove up --isolated          # Gets slot 2, different ports

# Check what's running
grove agent-status
# SLOT  PROJECT            STATUS   PORTS
# 1     myapp-agent-1      running  3101, 3111
# 2     myapp-agent-2      running  3102, 3112

# Clean up — run from each worktree, or remove the worktree with grove rm
grove down
```

## Hook Integration

The Docker plugin integrates with Grove's hook system. The switch hooks below run only when the stack follows a move: `grove to --up` (or `grove last --up`), or `[switch] container_switch` set to `auto` or `prompt`. With the default `container_switch = "off"` they do not run at all, so a plain `grove to` writes no env file, emits no `env:` directive, and starts or stops nothing.

### Post-Switch Hook (Auto-Start)

**Local mode**: Starts containers if a docker-compose file exists in the worktree and auto-start is enabled (default: true).

**External mode**: Writes the new worktree path to the env file (e.g., `APP_DIR=/home/user/myapp-feature-x` → `.env.local`), then runs `docker compose --env-file .env.local up -d <services>` in the external compose directory.

### Pre-Switch Hook (Auto-Stop)

**Local mode**: Optionally stops containers (default: false).

**External mode**: Runs `docker compose stop <services>` to stop the app services (default: true).

### Post-Create Hook

**Local mode**: No-op.

**External mode**: Copies configured credential files and creates symlinks from the main worktree into the new worktree. It does not touch the env file: after `grove new`, the stack stays on the worktree it was on. Run `grove up` in the new worktree or `grove to <name> --up`, create with `grove new <name> --up`, or set `auto_up = true`.

### Config-Driven Action Types

In addition to the automatic plugin hooks above, the Docker plugin registers two action types you can use directly in `.grove/hooks.toml`. These are useful when a setup command needs to run *inside* a container rather than on the host (e.g. `bundle install`, `npm install`).

```toml
# Run a command in a docker compose service
[[hooks.post_create]]
type    = "docker:compose"
service = "app"
command = "npm install"

# Exec into an externally-managed container by name
[[hooks.post_create]]
type      = "docker:exec"
container = "shared-app-1"
command   = "bundle install"
```

`grove init` auto-generates `docker:compose` hooks for `bundle install`/`npm install`/`pip install` when it detects a `docker-compose.yml` alongside Rails/Node/Python markers, so most users get this routing for free. See [docs/CONFIGURATION_REFERENCE.md](../../docs/CONFIGURATION_REFERENCE.md#docker-compose) for the full action-type reference (all fields, defaults, error handling).

These action types are registered via `hooks.RegisterActionHandler` — see [docs/PLUGIN_DEVELOPMENT.md](../../docs/PLUGIN_DEVELOPMENT.md) if you want to add your own.

## Configuration

### Local Mode

Configure in `~/.config/grove/config.toml` or `.grove/config.toml`:

```toml
[plugins.docker]
enabled = true
auto_start = true
auto_stop = false
```

### External Mode

Configure in your project's `.grove/config.toml`:

```toml
[plugins.docker]
enabled = true
auto_start = true
auto_stop = true
mode = "external"

[plugins.docker.external]
# Path to the shared compose directory. Absolute, ~/-prefixed, or relative
# to the project root (parent of .grove/). Use a relative path like "../"
# when the orchestrator lives one level above the app, so the same config
# works for teammates with different parent directory layouts.
path = "~/projects/shared-infra"

# Environment variable that the compose YAML reads to find this app
env_var = "APP_DIR"

# File to write env_var to (default: ".env"). Grove writes e.g.
# APP_DIR=/home/user/myapp-feature-x to this file, then passes
# --env-file to every compose command. Set to ".env.local" to
# avoid dirtying a git-tracked .env in the compose directory.
env_file = ".env.local"

# Services to start/stop/restart (only these, not shared infra)
services = [
  "app", "app_worker", "app_esbuild",
]

# Files to copy from main worktree on grove new (credentials, config)
copy_files = [
  "config/credentials/development.key",
  "config/credentials/test.key",
  "config/master.key",
  "config/settings.local.yml",
]

# Directories to symlink from main worktree on grove new
symlink_dirs = [
  "vendor/bundle",
  "node_modules",
]
```

### External Mode Config Reference

| Field | Required | Description |
|-------|----------|-------------|
| `path` | Yes | Path to the external compose directory. Accepts absolute paths, `~/`-prefixed paths (expanded against `$HOME`), and relative paths (resolved against the project root — i.e., the parent of `.grove/`). For example, `path = "../"` in `<app>/.grove/config.toml` points to the directory containing the app — useful for committed configs shared across teammates with different parent layouts. |
| `env_var` | Yes | Environment variable name the compose YAML reads |
| `env_file` | No | Filename in the compose directory where grove writes the `env_var` value (default: `.env`). For example, with `env_var = "APP_DIR"` and `env_file = ".env.local"`, grove writes `APP_DIR=/abs/path/to/worktree` to `.env.local` and passes `--env-file .env.local` to compose. Set to `.env.local` to avoid dirtying a git-tracked `.env`. See [Env File Loaders](#env-file-loaders-direnv--mise) for optional loader setup. |
| `services` | Yes | List of service names to manage |
| `copy_files` | No | Files to copy from main worktree on `grove new` |
| `symlink_files` | No | Files to symlink from main worktree on `grove new` (changes propagate instantly) |
| `symlink_dirs` | No | Directories to symlink from main worktree on `grove new` |

### Defaults

**Local mode:**
- `enabled`: true (if docker is available)
- `auto_start`: true
- `auto_stop`: false

**External mode:**
- `enabled`: true (if docker is available)
- `auto_start`: true
- `auto_stop`: true

### Env File Loaders (direnv / mise)

#### Why this exists

By default, grove writes to `.env` in the compose directory — Docker Compose reads this automatically. But many shared compose setups **track `.env` in git** (for default values, shared config, etc.). When grove writes the active worktree path there, it dirties git status. Setting `env_file = ".env.local"` avoids this.

#### Do I need a loader?

**For grove commands** (`grove up`, `grove down`, `grove restart`, etc.): **No.** Grove passes `--env-file .env.local` to every compose call automatically.

**For manual `docker compose` commands** in the compose directory: **Yes.** If you `cd ~/projects/shared-infra && docker compose logs app`, compose only reads `.env` by default — it won't see `.env.local` unless you pass `--env-file` yourself or configure a loader to inject the variables into your shell.

#### Setup

#### Option A: direnv

[direnv](https://direnv.net/) automatically loads environment files when you `cd` into a directory.

1. Install direnv: `brew install direnv` (or see [direnv.net](https://direnv.net/docs/installation.html))
2. Add the hook to your shell (if not already done):
   ```bash
   # ~/.zshrc
   eval "$(direnv hook zsh)"
   ```
3. Create `.envrc` in the compose directory:
   ```bash
   # ~/projects/shared-infra/.envrc
   dotenv_if_exists .env.local
   ```
4. Allow the file: `cd ~/projects/shared-infra && direnv allow`

#### Option B: mise

[mise](https://mise.jdx.dev/) is a polyglot tool manager that also supports env file loading.

1. Install mise: `brew install mise` (or see [mise.jdx.dev](https://mise.jdx.dev/getting-started.html))
2. Add the hook to your shell (if not already done):
   ```bash
   # ~/.zshrc
   eval "$(mise activate zsh)"
   ```
3. Create `.mise.toml` in the compose directory:
   ```toml
   # ~/projects/shared-infra/.mise.toml
   [env]
   _.file = ".env.local"
   ```
4. Trust the file: `cd ~/projects/shared-infra && mise trust`

#### Verification

Run `grove doctor` to check that your loader is detected and configured correctly. The checks will show:

```
✓ Env file target (.env.local)
✓ Env file loader (direnv found in PATH)
✓ Env file loader configured (configured)
```

## Requirements

The Docker plugin requires:

- **Docker with Compose V2**: `docker compose` command available

The standalone `docker-compose` (Compose v1) binary is not supported — v1 is
EOL and only accepts a single `--env-file`, which breaks grove's `.env`
layering for non-default `env_file` settings.

## How It Works

### Local Mode

1. **Detection**: The plugin looks for docker-compose files in your worktree directory
2. **Command Execution**: Runs docker-compose commands in the worktree directory
3. **Hook Integration**: Registers hooks to run at appropriate lifecycle events

### External Mode

1. **Configuration**: Reads `mode = "external"` and the `[plugins.docker.external]` table
2. **Env file write**: Writes `ENV_VAR=/abs/path/to/worktree` to the configured `env_file` (default `.env`) in the compose directory
3. **Command execution**: Runs `docker compose --env-file <env_file> <command> <services>` in the compose directory — the `--env-file` flag tells compose where to read the variable, so no external tools are needed for grove commands
4. **Service scoping**: Only manages the configured services, leaving shared infrastructure running
5. **Worktree setup**: On `grove new`, copies credentials and creates symlinks from the main worktree

## Supported Compose Files (Local Mode)

The plugin looks for these files (in order):
- `docker-compose.yml`
- `docker-compose.yaml`
- `compose.yml`
- `compose.yaml`

In external mode, the compose file is expected to exist in the external compose directory.

## Examples

### Local Mode: Basic Workflow

```bash
# Create a new worktree with a docker-compose.yml
grove new feature-api

# Move to it, then bring its stack up (or: grove to feature-api --up)
grove to feature-api
grove up

# Check logs
grove logs

# Restart a specific service
grove restart api

# Move back (the stack keeps running)
grove last

# Manually stop containers in a worktree
cd ~/projects/feature-api
grove down
```

### External Mode: Multi-App Development

```bash
# Create a new worktree — credentials are copied, symlinks created
grove new feature-x
#   copied config/credentials/development.key
#   copied config/master.key
#   symlinked vendor/bundle
#   symlinked node_modules

# Move to it and bring the stack:
#   1. grove stops app services (auto_stop)
#   2. grove writes APP_DIR=/home/user/myapp-feature-x to .env.local
#   3. grove runs: docker compose --env-file .env.local up -d app app_worker
# Plain `grove to feature-x` only moves you and prints "Stack: on main (not here)".
grove to feature-x --up

# Check app logs from the external compose
grove logs app

# Move back to main and bring the stack: now APP_DIR=/home/user/myapp
grove to main --up

# Manually stop app services
grove down
```

### Local Mode: Development Workflow

```bash
# Start working on a feature
grove new feature-auth --up
grove to feature-auth

# The stack is already up (from --up)
# Make code changes...

# Check logs for your service
grove logs auth-service

# Restart after configuration changes
grove restart auth-service

# Move to a different task (the stack keeps running)
grove to bugfix-login

# Come back later
grove to feature-auth
# The stack is still running, ready to go
```

## Troubleshooting

### "docker not found"

The plugin is automatically disabled if `docker` is not found in your PATH.
The standalone `docker-compose` (v1) binary does not count — Compose v2 is required.

**Solution**: Install Docker (with Compose v2) and ensure it's in your PATH.

### "no docker-compose file found"

In local mode, the plugin requires a docker-compose file in the worktree directory.

**Solution**: Add a `docker-compose.yml` file to your worktree, or configure external mode if services are defined elsewhere.

### Containers don't start automatically

Check that auto-start is enabled in your configuration.

**Solution**: 
1. Check your `~/.config/grove/config.toml` file
2. Ensure `auto_start = true` (or omit it for the default)
3. Or manually start containers with `grove up`

Example config:
```toml
[plugins.docker]
auto_start = true
```

## Port Conflicts

When working with multiple worktrees that run containers, you may encounter port conflicts. Best practices:

1. **Use unique ports per worktree**: Modify your docker-compose.yml to use different ports
2. **Stop the stack when not in use**: Use `grove down` before you move away
3. **Enable auto-stop**: Set `auto_stop = true` in your config:
   ```toml
   [plugins.docker]
   auto_stop = true
   ```

## Multi-Container Troubleshooting

### Services fail to start after `grove to --up`

If the stack fails to come up after `grove to --up`, check:

1. **`auto_stop` is enabled** — without it, stale containers from the previous worktree may hold ports or volumes. Set `auto_stop = true` in `[plugins.docker]`.
2. **Orphan containers** — run `docker compose down --remove-orphans` in the compose directory to clean up containers from renamed or removed services.
3. **(External mode only) Env file stale** — verify `grove doctor` shows the env file is correctly written. Run `cat <compose-dir>/.env.local` to check the `APP_DIR` value matches the current worktree.

### One service starts but another fails

This is usually a dependency ordering issue:

1. Check `docker compose logs <failing-service>` for connection errors
2. Services that depend on databases may fail if the DB isn't ready — add `depends_on` with `condition: service_healthy` in your compose file
3. Run `grove restart <service>` to retry the individual service after dependencies are up

### Network not found in isolated mode

Isolated stacks require a pre-existing Docker network (default: `shared`):

```bash
docker network create shared
```

If using a custom network name, ensure it matches the `network` field in `[plugins.docker.external.agent]`. Run `docker network ls` to verify.

## grove test Integration

The Docker plugin integrates with `grove test` to run test commands in an ephemeral container without switching your active dev stack. Configure a service name in `.grove/config.toml`:

```toml
[test]
command = "bin/rails test"
service = "app"   # Docker service to run tests in
```

When `service` is set, `grove test <worktree>` spawns a fresh container in the target worktree's Docker environment. This lets you run tests against a feature branch while your current worktree's containers remain active.

## Planned Features

- [ ] Multi-app external mode: Extend external compose support to additional apps
- [ ] Port conflict detection and automatic prevention
- [x] Environment variable persistence via `env_file` + `--env-file` flag
- [ ] Status command to show running containers per worktree
- [ ] Advanced port allocation strategy to prevent conflicts automatically

## Plugin API

The Docker plugin implements the `plugins.Plugin` interface:

```go
type Plugin interface {
    Name() string
    Init(cfg *config.Config) error
    RegisterHooks(registry *hooks.Registry) error
    Enabled() bool
}
```

See the [Plugin Development Guide](../../docs/PLUGIN_DEVELOPMENT.md) for more information on creating plugins.

## License

Apache 2.0 - see [LICENSE](../../LICENSE)

For native logs/restart, switch/creation hooks, managed removal, and explicit
unsupported-path refusals, see [verified runtime operations](../../docs/VERIFIED_RUNTIME_OPERATIONS.md).

## Explicit metadata reconciliation

`grove reconcile --json` diagnoses reservations, intents, claims and runtime evidence
without writes. Selected application can retain historical conflicts as non-owning
holds while preserving containers and shared resources. See the unreleased
[reconciliation contract](../../docs/RUNTIME_RECONCILIATION.md) for selection,
registry version 2 compatibility, relevance bounds and interrupted-write recovery.

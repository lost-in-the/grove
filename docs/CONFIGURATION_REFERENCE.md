# Grove Configuration Reference

Single source of truth for all Grove configuration options. For command behavior, see
[COMMAND_SPECIFICATIONS.md](COMMAND_SPECIFICATIONS.md). For shell integration, see
[SHELL_INTEGRATION.md](SHELL_INTEGRATION.md).

---

## File Locations

| File | Purpose |
|------|---------|
| `~/.config/grove/config.toml` | Global config — applies to all projects |
| `~/.config/grove/hooks.toml` | Global hooks — run in every project |
| `.grove/config.toml` | Project config — overrides global |
| `.grove/config.local.toml` | Per-developer overlay — overrides project config (gitignored) |
| `.grove/hooks.toml` | Project hooks — merged with (or replaces) global hooks |
| `.grove/state.json` | Per-project runtime state managed by grove — do not edit |

**Load order:** defaults → global config → project config → project local overlay → environment variable overrides.

Each layer overrides the one before it for scalar fields. For `[protection]` lists,
later entries are unioned with earlier ones (earlier protections always apply).

**`GROVE_CONFIG`** overrides the global config file path at runtime:
```sh
GROVE_CONFIG=~/code/shared-grove.toml grove ls
```

### Per-developer overlay (`.grove/config.local.toml`)

`.grove/config.local.toml` is an optional, gitignored overlay that lets a single
developer override values committed to `.grove/config.toml` without touching the
team baseline. The file is missing for most users — there's no harm in not
having one.

Example: the repo commits `[tmux] mode = "auto"` for the team, but you don't
want grove to manage tmux for you. Create `.grove/config.local.toml`:

```toml
[tmux]
mode = "off"
```

Your grove invocations now see `mode = "off"`. Other developers, who don't have
the file, still see the committed `auto`. The file matches the same schema as
`.grove/config.toml` — only the fields you set are overridden, everything else
falls through.

No `.gitignore` entry is needed: grove records `.grove/config.local.toml`
(along with its other machine-local files — `state.json`, `ui_prefs.json`,
`.envrc`) in the repository's shared exclude file
(`$GIT_COMMON_DIR/info/exclude`) during `grove init` and worktree bootstrap.
The project-level `.grove/config.toml` and `.grove/hooks.toml` are deliberately
NOT excluded — commit those to share them with your team.

---

## Complete .grove/config.toml Reference

### Top-Level Fields

```toml
# Human-readable project name. Used as the prefix in worktree directory names.
# Defaults to: git remote origin repo name, or the repo directory name.
# Example: "my-app" produces worktrees named "my-app-feature", "my-app-main", etc.
project_name = "my-app"            # string

# Directory where worktrees are created as siblings of the main repo.
# Default: ~/projects
projects_dir = "~/projects"        # string

# Default Base for a new branch in the TUI's New Worktree form.
# Default: "main"
default_base_branch = "main"       # string
```

---

### [switch]

Controls what `grove to` and `grove last` do when the worktree you are leaving has uncommitted changes. Uncommitted files stay in the worktree you leave, so the default only tells you about them.

```toml
[switch]
# What to do when the worktree you are leaving has uncommitted changes.
# "warn"       : print one line on stderr (`feature has 3 uncommitted files`),
#                then move (default)
# "ignore"     : say nothing, move
# "prompt"     : ask before moving; with no terminal to ask on, refuse
# "refuse"     : stop the move
# "auto-stash" : stash the changes, then move. The stash stays parked after the
#                move: run `git stash pop` in that worktree to get the changes
#                back. Git stashes are shared across all worktrees. The stash is
#                restored for you only if the move aborts.
dirty_handling = "warn"            # string: warn | ignore | prompt | refuse | auto-stash

# Whether `grove to` and `grove last` bring the Docker stack along with you.
# "off"    — a move never touches the stack: no env file write, no start, no stop,
#            in every Docker mode (default). Use `grove up` or `grove to <name> --up`.
# "auto"   — the stack follows every move (honors auto_start/auto_stop)
# "prompt" — ask before the stack follows (falls back to auto in non-interactive)
# `--up` on `grove to` / `grove last` forces "auto" for that one call.
container_switch = "off"           # string: off | auto | prompt
```

---

### [naming]

Controls how worktree **directories** are named.

```toml
[naming]
# Template for worktree directory names.
# Placeholders: {project} (project name), {name} (short worktree name).
# Rules: each placeholder exactly once; literal characters limited to
# [A-Za-z0-9._-]. Invalid patterns warn on stderr and fall back to default.
# Default: "{project}-{name}"
pattern = "{project}-{name}"       # string
```

Follows standard config layering (global → project → `config.local.toml`), the
same value `grove config` displays. Set it in the project's `.grove/config.toml`
in shared repos — worktree naming is a repo-level convention, and a personal
override changes how existing directory names are parsed for display.

Tmux session names always use the canonical `{project}-{name}` form regardless
of this pattern; they are internal keys and stay stable across pattern changes.
Worktrees created under a previous pattern keep working: directory names that
don't match the current pattern are displayed as-is (full directory name).

---

### [mux]

Selects which terminal multiplexer grove drives.

```toml
[mux]
# Which multiplexer manages worktree sessions.
# "auto"  — prefer the multiplexer grove is already running inside; otherwise
#           use whichever binary is installed, herdr winning ties (default)
# "tmux"  — always drive tmux
# "herdr" — always drive herdr (https://herdr.dev)
# "off"   — disable session management entirely
backend = "auto"                   # string: auto | tmux | herdr | off
```

Under `auto`, grove checks `HERDR_ENV` then `TMUX` to see where it is running,
because relocating a client in a multiplexer the user is not looking at does
nothing useful. Outside both, grove uses whichever binary is installed, and
herdr when both are. Set `backend = "tmux"` to keep tmux on a machine that has
both.

Inside a pane of the herdr desktop app (`HC_TERMINAL_ID` is set) and outside
both multiplexers, `auto` resolves to `off`. The app runs on herdr-core, which
grove cannot drive yet. See [Herdr Integration](HERDR_INTEGRATION.md).

An explicit backend is honored even when its binary is missing — grove reports
that rather than silently driving a different multiplexer than you asked for.

**herdr differences.** herdr has no `tmux -CC` control mode, so `control_mode`
below is ignored. herdr has no popup placement grove can use, so `[session]
popup` falls back to a full-window workspace switch. Session status reads
`active` / `open` rather than `attached` / `detached`: herdr's focus is one
server-wide "current workspace" that says nothing about whether anyone is
looking. In exchange, herdr reports each worktree's coding-agent state
(`idle`/`working`/`blocked`/`done`), which `grove ls` shows in an AGENT column
and the dashboard shows as a badge. tmux cannot report this, so the column is
hidden under tmux.

grove talks to the herdr session it is running in (or `HERDR_SESSION`, or the
default one). A worktree already open in another named session is adopted
there rather than duplicated, and `grove rm` closes its workspace in every
running session.

Grove keeps ownership of worktree lifecycle under both backends: it creates the
checkout itself and asks herdr only to adopt it, and it never invokes herdr's
own `worktree create` / `worktree remove`.

---

### [tmux]

Controls session behavior. `mode` and `on_switch` apply to whichever backend
`[mux] backend` selected; `control_mode` is tmux-only. The section name
predates herdr support.

```toml
[tmux]
# When to attach/create sessions.
# "auto"   — create and attach sessions automatically (default)
# "manual": never auto-attach; use `grove join` explicitly
# "off"    — disable session management entirely (also forces [mux] backend off)
mode = "auto"                      # string: auto | manual | off

# DEPRECATED/INERT: parsed and shown by `grove config`, but never applied.
# Tmux session names always use the canonical "{project}-{name}" form
# regardless of this value (see the [naming] section above).
prefix = ""                        # string (no effect)

# How grove handles directory drift when switching sessions.
# "reset"  — cd the session to the worktree root on switch (default)
# "warn"   — warn if the session is not in the expected directory
# "ignore" — do nothing; leave the session wherever it is
on_switch = "reset"                # string: reset | warn | ignore

# Enable tmux -CC (control mode) for iTerm2 native window integration.
# When true (default) and TERM_PROGRAM=iTerm2, grove uses `tmux -CC attach`
# instead of `tmux attach`. Set to false to always use standard tmux attach.
# Ignored by the herdr backend, which has no control protocol.
# Default: true
control_mode = true                # bool
```

---

### [test]

Configures `grove test` command behavior.

```toml
[test]
# Command to run when `grove test` is invoked.
# Supports shell syntax. Runs in the worktree root by default.
# Example: "bin/rspec" or "go test ./..."
command = "go test ./..."          # string

# Docker Compose service name to run tests inside.
# When set, grove runs the command in an ephemeral container via
# `docker compose run --rm <service> bash -cil <command>`
# (with --no-deps unless include_deps is set, and -v when bind_mount is set).
# Requires the docker plugin to be configured.
service = "app"                    # string

# When false (the default), grove passes `--no-deps` to `docker compose run`
# so a failing one-shot init service in the shared stack doesn't block tests.
# Set true if your test command genuinely needs depends_on services started.
# Override per-invocation via `grove test --with-deps`.
include_deps = false               # bool

# Container path to bind-mount the worktree at, e.g. "/app". Empty disables.
# Useful in external-mode setups where parallel `grove test` runs would
# otherwise race on a shared env-var pointing the stack at one worktree.
# Override per-invocation via `grove test --bind <path>`.
bind_mount = ""                    # string
```

**Why `include_deps` defaults to `false`:** one-shot init services (asset precompile, DB seed) in a shared external-mode stack would otherwise abort every test run when they fail. Set `include_deps = true` if your test command genuinely requires another service to be running first.

**When to set `bind_mount`:** if you run multiple worktrees in parallel against the same external compose stack, the env-var-based path resolution can race. Pinning a bind-mount makes each `grove test` invocation read code from its own worktree regardless of the shared env var's current value. The path you specify must match the compose service's `WORKDIR` (or the path source code expects to live at).

---

### [session]

Configures `grove open` command behavior (opening a shell session in a worktree).

```toml
[session]
# Shell or command to launch in the worktree.
# Default: $SHELL
command = "/bin/zsh"               # string

# The placement: where you land when you open a worktree.
#   "session" : the worktree's own session. Grove creates it if needed and
#               moves you to it. Under tmux that is its tmux session; under
#               herdr its workspace.
#   "here"    : the shell or pane you are in. Grove only changes directory.
#               No session is created, nothing is switched.
# Default: "session"
open_in = "session"                # "session" | "here"

# Whether to open the session in a tmux popup instead of a new window.
# Default: false
popup = false                      # bool

# Width of the tmux popup (tmux-style: pixels or percentage).
# Default: "80%"
popup_width = "80%"                # string

# Height of the tmux popup.
# Default: "80%"
popup_height = "80%"               # string
```

**`open_in` vs `[tmux] mode` vs the flags.** They answer different questions:

| | Question it answers |
|---|---|
| `[tmux] mode` | *Whether* grove manages sessions at all (`auto` / `manual` / `off`) |
| `[session] open_in` | *Where you land* on every run: `session` or `here` |
| `--here` | Land `here` for one run |
| `--no-hooks` | Skip hooks and the dirty check for one run |
| `--peek` | Short for `--here --no-hooks` |

`open_in = "here"` and `--here` still fire pre/post-switch hooks and still run
Docker side effects. Only the placement changes. The full table, per backend,
is in [COMMAND_SPECIFICATIONS.md](COMMAND_SPECIFICATIONS.md#placement).

**Old values.** `open_in = "new"` means `"session"` and `open_in = "current"`
means `"here"`. Both still load. `grove doctor` and `grove config` name the
value to change to.

**Older grove binaries.** grove 0.11.0 and older know only `"new"` and
`"current"`: a file with `open_in = "session"` or `"here"` fails to load there,
and that grove runs on defaults for the whole file. The settings panel (`c`)
does not write a value equal to the built-in default when no config file sets
the key, which keeps a fresh file readable. It cannot help with a non-default
value: `open_in = "here"` still breaks an older grove that reads the same
file. Where two versions share a project, keep the old word (`"current"`) in
the file until every machine runs the newer grove.

---

### [protection]

Controls which worktrees cannot be removed or modified.

```toml
[protection]
# Worktrees that require --force --unprotect to remove.
# Use short names (not full directory names).
# Default: [] (empty)
protected = ["main", "staging"]    # string array

# Worktrees that cannot have changes applied or synced (grove apply, grove sync).
# Does not prevent removal — use protected for that.
# Default: [] (empty)
immutable = ["production"]         # string array
```

**Merge behavior:** when both global and project configs define protection lists, they are
merged. Entries from both sources are preserved (union). This means global protections
always apply even if the project config sets its own list.

---

### [tui]

Controls TUI (interactive dashboard) behavior.

```toml
[tui]
# No longer used: the New Worktree form has no split/fork question.
# The key is still accepted.
skip_branch_notice = false         # bool

# No longer used, for the same reason. The key is still accepted.
default_branch_action = "split"    # string: split | fork

# How to derive a worktree name from a branch name in the TUI.
# "last_segment" — use the part after the last "/" (e.g., "feat/my-thing" → "my-thing")
# Default: "last_segment"
worktree_name_from_branch = "last_segment"  # string: last_segment

# The dashboard list's mode: true is compact (one line per worktree, in
# columns), false is detailed (name and folder, then branch and state).
# A choice saved with `v` in the TUI takes precedence.
# Default: unset, so the layout decides: compact when the detail panel sits
# beside the list (110 columns and up), detailed when it does not.
compact_list = true                # bool

# Compact mode's second column, after the name:
# "branch" : the branch (heading BRANCH)
# "dir"    : the worktree's folder name (heading FOLDER)
# "off"    : no second column; the name column takes its room
# Detailed mode shows the folder and the branch, and ignores this key.
# Default: "branch"
list_secondary = "branch"          # string: branch | dir | off
```

---

### [plugins.docker]

Controls Docker Compose integration. Requires the docker plugin and Docker to be installed.

```toml
[plugins.docker]
# Enable or disable the docker plugin entirely.
# Default: true
enabled = true                     # bool

# Bring the stack up when `grove to` moves you (only when container_switch is
# "auto" or "prompt", or with `--up`).
# Default: true
auto_start = true                  # bool

# Stop the stack when `grove to` moves you away (same gate as auto_start).
# Default: false
auto_stop = false                  # bool

# Bring the stack up after creating a worktree: `grove new` and the dashboard
# create flow run `docker compose up` once the worktree is bootstrapped.
# Explicit opt-in — agent stacks no longer imply auto-up.
# `grove new <name> --up` does the same for one create.
# In external mode this is what puts the stack on a new worktree on create (it
# points env_var at the worktree and starts the services). Without it, the
# stack stays on the worktree it was on; run `grove up` in the new worktree or
# `grove to <name> --up`.
# Default: false
auto_up = false                    # bool

# Docker Compose mode.
# ""        or "local"    — compose files live in the worktree itself
# "external"              — services are managed by a shared compose setup outside the repo
# Default: "" (local)
mode = "local"                     # string: local | external
```

#### [plugins.docker.external]

Required when `mode = "external"`. Configures the shared compose setup.

```toml
[plugins.docker.external]
# Path to the external Docker Compose directory (the one with docker-compose.yml).
# Accepts:
#   - absolute paths (`/home/user/code/orchestrator`)
#   - ~ expansion (`~/code/orchestrator`)
#   - relative paths, resolved against the project root — i.e., the directory
#     containing `.grove/`. For example, `path = "../"` in
#     `~/code/orchestrator/app/.grove/config.toml` resolves to
#     `~/code/orchestrator/`. This makes a committed config portable across
#     teammates with different parent directory layouts.
# Required.
path = "~/code/orchestrator"        # string (required)

# Environment variable name that grove sets to the worktree path.
# The external compose file reads this to know which codebase to mount.
# Example: if env_var = "APP_DIR", grove sets APP_DIR=/path/to/worktree.
# Required.
env_var = "APP_DIR"                # string (required)

# File in the compose directory where grove writes the env var value.
# Grove passes --env-file to every compose call automatically. When this is
# set to anything other than ".env" and a ".env" file also exists in the
# compose directory, grove layers both (--env-file .env --env-file <configured>)
# so committed defaults in .env stay available for interpolation alongside the
# per-worktree overrides written here.
# Set to ".env.local" to avoid dirtying a git-tracked .env.
# Default: ".env"
env_file = ".env"                  # string

# Docker Compose service names that grove manages (start/stop) for this worktree.
# Required.
services = ["web", "worker"]       # string array (required)

# Subset of `services` that may legitimately exit (one-shot init: asset
# precompile, DB seed) without making the stack appear unhealthy. Failures in
# these services do not block `grove up` and do not downgrade `grove ps` from
# "up" to "degraded". Long-running services (web, db, redis) should NOT appear
# here — listing them masks real failures.
# Default: [] (every configured service is treated as long-running)
non_blocking_services = ["asset_precompile", "db_seed"]  # string array

# Container path where grove expects the worktree source to be bind-mounted.
# Used by `grove here --check-mount` to inspect each running container and
# compare its actual mount Source against the configured worktree pointer in
# env_file. Set this only if your services mount source somewhere other than
# /app (e.g., /srv/app, /workspace).
# Default: "/app"
mount_dest = "/app"                # string

# Per-service override of mount_dest, for a service that mounts the worktree
# somewhere other than mount_dest. Services not listed use mount_dest.
# A mount of a subdirectory of the worktree (host <worktree>/app at /project/app)
# verifies too; only a source outside the worktree counts as drift.
# Default: {} (every service uses mount_dest)
mount_dests = { web = "/project/app", worker = "/srv/worker" }   # table of string

# Files to copy from the main worktree into each new worktree on create.
# Useful for credential files, local config, etc. that are gitignored.
# Paths are relative to the worktree root.
# Each entry is a literal path to one file. Globs (*, ?, [) are not supported
# and fail config validation, as do absolute paths and paths that use "..".
# A directory is not a file: use symlink_dirs for directories.
# If an entry is missing in the main worktree, the create command still keeps the
# worktree, prints "Not copied: <path>", and exits 14.
# A list in .grove/config.local.toml REPLACES the project list. It is not appended.
# Default: [] (nothing copied)
copy_files = [".env.local", "config/master.key"]  # string array

# Files to symlink from the main worktree into each new worktree on create.
# Symlinks (vs copies) propagate edits in real time — use for files you actively
# rotate, like decrypted credentials. Paths are relative to the worktree root.
# Same rules as copy_files: literal paths only, a missing source prints
# "Not linked: <path>" and exits 14, and a list in config.local.toml replaces
# the project list.
# Default: [] (nothing symlinked)
# NOTE: On Windows, symlinks require Developer Mode or administrator privileges.
# Use copy_files instead for Windows-friendly setups.
# See CONTRIBUTING.md — Platform Notes for details.
symlink_files = ["config/credentials/development.key"]  # string array

# Directories to symlink from the main worktree into each new worktree on create.
# Useful for large build caches (node_modules, vendor/) that should be shared.
# Paths are relative to the worktree root.
# A missing source prints "Not linked: <path>" and exits 14. A list in
# config.local.toml replaces the project list.
# Default: [] (nothing symlinked)
# NOTE: On Windows, symlinks require Developer Mode or administrator privileges.
# There is no copy equivalent for directories yet, so symlink_dirs needs
# Developer Mode on Windows. See CONTRIBUTING.md — Platform Notes for details.
symlink_dirs = ["node_modules", "vendor"]         # string array
```

#### [plugins.docker.external.agent]

Optional. Enables agent stack support — isolated per-worktree service instances for
concurrent AI agent workloads. Nested under `[plugins.docker.external]`.

```toml
[plugins.docker.external.agent]
# Enable agent stack mode.
# Default: false
enabled = true                     # bool

# Maximum number of concurrent agent slots (isolated stacks).
# Default: 5
max_slots = 5                      # int

# Optional shared slot pool identity. Default: canonical external.path.
# Use the same existing directory across projects sharing slot-indexed resources.
# Relative paths resolve against the main project root; symlinks are canonicalized.
# pool_path = "../shared-pool"       # string

# Service names in the agent template compose file.
# Required when enabled = true.
services = ["web", "worker"]       # string array (required when enabled)

# Path to the agent compose template file.
# Required when enabled = true.
template_path = "~/code/orchestrator/agent-compose.yml"  # string (required when enabled)

# Optional overlay compose files merged on top of template_path in declared
# order. Each becomes an extra `-f` flag on `docker compose` invocations.
# Useful for per-project overrides (per-slot volume mounts, env files, service
# tweaks) without forking the base template. Relative paths resolve against
# plugins.docker.external.path, same as template_path. ~/ expands to $HOME.
# Default: [] (no overlays)
template_overlays = ["overrides/dev.yml"]  # string array (optional)

# URL pattern for accessing agent services.
# {slot} is replaced with the slot number (grove does not allocate ports).
# Default: "" (empty — no URL is displayed)
url_pattern = "http://localhost:{slot}"  # string

# External Docker network that agent stacks attach to.
# The network must already exist before grove can create agent stacks.
# Default: "" (empty — the network-existence check is skipped)
network = "shared"                 # string

# Export GROVE_SLOT_GIT_SHA and GROVE_SLOT_GIT_BRANCH — the slot's worktree
# HEAD SHA and branch, resolved host-side with `git -C <slot-worktree-path>`
# and passed into the compose environment alongside the other agent env vars.
# Solves what neither mise nor an in-container `git` can: mise evaluates
# per-directory rather than per-slot, and a linked worktree's .git file points
# outside the container's mount. GROVE_SLOT_GIT_BRANCH is empty on a detached
# HEAD; a failed git lookup logs a warning and leaves both empty rather than
# failing stack start. Opt-in — the two git lookups run on every agent-stack
# compose command for the slot (up, down, run, exec), not just start, since
# compose re-interpolates the template on each invocation.
# Default: false
export_git_metadata = false        # bool
```

Optional unreleased named routing is explicitly enabled by a nested table:

```toml
[plugins.docker.external.agent.named_routing]
base_domain = "example.test"
```

The canonical lowercase ASCII base domain is authoritative, not inherited from an
application environment variable. Linked short aliases produce `label.example.test`;
shared main keeps `example.test`, and named isolated main refuses. Agent `url_pattern`
may use `{domain}`, `{name}`, `{name_prefix}` or `{name_suffix}` in addition to `{slot}`.
Templates receive `GROVE_CHECKOUT_DOMAIN` and the corresponding identity/affix exports.
Use `grove identity --json` before host TLS preparation. Separate version 1 routing
claims require named-capable participants; slot registry 1/2 remains compatible with
older binaries, which do not enforce names. See [named routing](CHECKOUT_NAMED_ROUTING.md).

**Template variable contract.** `template_path` and `template_overlays` are plain
`docker compose` files — variables inside them (`${FOO}`) are interpolated by `docker
compose` itself, not by grove. Grove exports the following variables to that
interpolation environment when running `grove up --isolated` and related agent-stack
commands:

- `<env_var>` — whatever name is configured for `[plugins.docker.external] env_var`
  (see above), set to the worktree's absolute path.
- `AGENT_SLOT` — the allocated slot number, only when a slot is in use (not set for
  ephemeral runs with no allocated slot).
- `GROVE_SLOT_GIT_SHA` / `GROVE_SLOT_GIT_BRANCH` — only when
  `[plugins.docker.external.agent] export_git_metadata` is enabled (see below).

A template must not reference variables grove does not export. Referencing one that
grove doesn't export (e.g. `${AGENT_MYAPP_DIR}`) interpolates to an empty string,
which typically surfaces as an opaque compose error such as `invalid spec:
:/app:delegated: empty section between colons`. If starting the stack fails and
compose warned about an unset variable, grove now names the offending variable(s)
and the set of variable names it exported, alongside the underlying compose error.

**Shared stacks (multiple grove projects, one `external.path`):** if more than one grove
project points `[plugins.docker.external].path` at the same directory — e.g. the stack repo
itself and an app repo nested inside it — slot occupancy is resolved against the shared stack,
not just the calling project's own `.slots.json`. Before handing out a slot, grove checks
containers at that path (via the `com.docker.compose.project.working_dir` label, `docker ps -a` —
including stopped containers, not just running ones) for a numbered `*-agent-N` compose project
belonging to a *different* project, and skips it. Stopped containers still count: a compose
project's containers keep their pinned `container_name` until removed, so an exited-but-not-removed
container still causes a docker daemon name conflict on `docker compose up` — the slot isn't free
until the holder runs `grove down` (or the containers are otherwise removed). `grove ps` does the
same occupancy check but additionally reports whether the holder is actually running: a slot
another project's stack holds is reported as `held by <compose-project>`, or `held by
<compose-project> (stopped)` when that project's containers have all exited. This check is
best-effort — if docker can't be queried, grove falls back to file-only allocation, so a strict
container-name conflict on `docker compose up` can still surface as a daemon error naming the
holding compose project.

---

## Hooks Configuration (.grove/hooks.toml)

> **Trust model:** `command` hooks run via `sh -c` with your full parent-process environment forwarded. Treat `hooks.toml` like a `Makefile` or `package.json` scripts block — trusted for repos you own, but worth reviewing when pulling from third-party repos. See [README.md — Hooks: trust model](../README.md#hooks-trust-model) for details, and [AGENT_GUIDE.md — Security](AGENT_GUIDE.md#security) for AI-agent-specific guidance.

Hooks run shell commands, copy files, or render templates at worktree lifecycle events.
Hooks are defined in a separate file from main config.

**Load and merge behavior:**
- Global hooks (`~/.config/grove/hooks.toml`) and project hooks (`.grove/hooks.toml`) are
  both loaded and **merged** — global hooks run first, then project hooks append.
- Set `override_<event> = true` in the project hooks file to replace global hooks for that
  event entirely instead of appending.

### Setting Up Hooks

1. Create a hooks file — project-level (`.grove/hooks.toml`) or global (`~/.config/grove/hooks.toml`)
2. Add `[[hooks.<event>]]` entries (see action types and recipes below)
3. Run `grove doctor` to validate syntax and check for errors
4. Test with `grove new test-hook` or `grove to <worktree>` to verify hooks fire correctly

### Global vs Project Hook Override

By default, global and project hooks **merge** (global runs first, project appends). Use
`override_<event> = true` to replace global hooks for a specific event.

There is one key per event. Each is a boolean under `[hooks]` in the project
`.grove/hooks.toml`, and defaults to `false`. In the global file the keys have no effect.

| Key | Global hooks it drops |
|-----|-----------------------|
| `override_pre_create` | `[[hooks.pre_create]]` |
| `override_post_create` | `[[hooks.post_create]]` |
| `override_pre_switch` | `[[hooks.pre_switch]]` |
| `override_post_switch` | `[[hooks.post_switch]]` |
| `override_pre_remove` | `[[hooks.pre_remove]]` |
| `override_post_remove` | `[[hooks.post_remove]]` |

A key set to `true` with no project hooks for that event means no hooks run for it.

Example:

```toml
# ~/.config/grove/hooks.toml (global — applies to all projects)
[[hooks.post_switch]]
type    = "command"
command = 'echo "switched to {{.worktree}}"'

[[hooks.post_create]]
type    = "command"
command = 'echo "created {{.worktree}}"'
```

```toml
# .grove/hooks.toml (project — overrides global post_create, appends to post_switch)
[hooks]
override_post_create = true

[[hooks.post_create]]
type        = "command"
command     = "bundle install"
working_dir = "new"
timeout     = 300
on_failure  = "fail"

[[hooks.post_switch]]
type        = "command"
command     = "bin/rails db:migrate"
working_dir = "new"
on_failure  = "warn"
```

In this example, `post_create` runs **only** the project hook (`bundle install`); `post_switch`
runs **both** the global echo and the project migration.

### Hook Events

| Event | When it fires |
|-------|--------------|
| `pre_create` | Before a new worktree directory is created (`grove new`) |
| `post_create` | After the worktree is created and checked out |
| `pre_switch` | Before switching to a worktree (`grove to`) |
| `post_switch` | After switching to a worktree; runs after plugin hooks so a stack is already up |
| `pre_remove` | Before removing a worktree |
| `post_remove` | After the worktree has been removed |

`pre_create` runs before the worktree directory exists and `post_remove` runs
after it is deleted, so command actions for those two events default to
`working_dir = "main"` (every other event defaults to `"new"`). An explicit
`working_dir = "new"` on those events fails with a chdir error.

### Failure Handling (`on_failure`)

Every hook action supports an `on_failure` field that controls what happens when the action
fails (non-zero exit code, missing file, timeout, etc.):

| Value | Behavior | Use when |
|-------|----------|----------|
| `"warn"` | Print a warning, continue with remaining hooks | Nice-to-have setup (migrations, asset builds) |
| `"fail"` | Abort the entire operation (create, switch, etc.) | Critical setup (credentials, required config) |
| `"ignore"` | Silently continue, no output | Best-effort cleanup (killing processes, logging) |

Default: `"warn"`. The `required = true` field on copy/symlink hooks is equivalent to
`on_failure = "fail"` — if the source file doesn't exist, the operation aborts.

### Hook Action Types

#### copy

Copies a file or directory from the main worktree into the new worktree.

```toml
[[hooks.post_create]]
type     = "copy"
from     = ".env.local"        # source path, relative to main worktree
to       = ".env.local"        # destination path, relative to new worktree
required = false               # bool: if true, failure aborts the operation (default: false)
on_failure = "warn"            # "warn" (default) | "fail" | "ignore"
```

#### symlink

Creates a symlink in the new worktree pointing to a path in the main worktree.

```toml
[[hooks.post_create]]
type = "symlink"
from = "node_modules"          # source path, relative to main worktree
to   = "node_modules"          # symlink path, relative to new worktree
```

#### command

Runs a shell command.

```toml
[[hooks.post_create]]
type        = "command"
command     = "bundle install" # shell command string; supports {{.variable}} interpolation
working_dir = "new"            # "new" (default) | "main" | absolute path
timeout     = 300              # seconds before the command is killed (default: 60)
on_failure  = "warn"           # "warn" (default) | "fail" | "ignore"
```

Interpolation in `command` is injection-safe: each `{{.variable}}` is passed to
the shell as a variable reference (values are supplied via the environment, not
spliced into the command text), so a value containing shell metacharacters —
including a `{{.branch}}` grove checked out from an untrusted PR — is always
treated as literal data. The rewrite is quoting-aware, so tokens expand
correctly wherever they appear: bare (`ls {{.new_path}}` stays a single word
even for paths with spaces), inside double quotes, or inside single quotes
(`pkill -f '{{.worktree}}'` matches the worktree name).

#### template

Renders a template file from the main worktree into the new worktree.
Uses `{{.variable}}` syntax (see template variables below).

```toml
[[hooks.post_create]]
type = "template"
from = ".env.template"         # template source, relative to main worktree
to   = ".env"                  # rendered output, relative to new worktree
vars = { APP_PORT = "{{.port}}", ENV = "development" }  # extra variables
```

#### docker:compose

Runs a command inside a docker compose service. Use this for projects whose
toolchain (Ruby, Node, Python, etc.) lives in a container — `bundle install`
on the host fails when the host lacks the build deps. Registered by the
docker plugin; requires the plugin to be enabled.

```toml
[[hooks.post_create]]
type    = "docker:compose"
service = "app"                # required: compose service name; {{.variable}} interpolated
command = "bundle install"     # required: command to run; {{.variable}} interpolated
mode    = "run"                # "run" (default, ephemeral via `compose run --rm`)
                               # or "exec" (`compose exec`, requires running container)
timeout = 900                  # seconds (default 60; 900 recommended for first install)
on_failure = "warn"
```

`mode = "exec"` requires the container to already be running. Plugin
post-create hooks fire before config hooks, so a stack with `auto_start = true`
will be up by the time this hook runs. If exec is called when no container is
running, the error suggests using `mode = "run"` or starting the stack with
`grove up`.

#### docker:exec

Runs a command inside an externally-managed container (one grove doesn't
lifecycle, e.g. a long-running dev shell). Bypasses compose entirely.

```toml
[[hooks.post_create]]
type      = "docker:exec"
container = "my-dev-shell"     # required: container name; {{.variable}} interpolated
command   = "bundle install"   # required; {{.variable}} interpolated
shell     = "bash -lc"         # optional, default "bash -lc"; quoted args are rejected — use a wrapper script for complex shell invocations
timeout   = 900
```

Errors with an actionable message if the named container isn't running.

### Template Variables

These variables are available in `command`, `from`, `to`, and template file contents:

| Variable | Description |
|----------|-------------|
| `{{.worktree}}` | Short worktree name (e.g., `"feature"`) |
| `{{.worktree_full}}` | Full worktree directory name (e.g., `"my-app-feature"`) |
| `{{.branch}}` | Branch name (e.g., `"feat/my-feature"`) |
| `{{.project}}` | Project name (e.g., `"my-app"`) |
| `{{.main_path}}` | Absolute path to the main worktree |
| `{{.new_path}}` | Absolute path to the new/target worktree |
| `{{.prev_path}}` | Absolute path to the previous worktree (switch events only) |
| `{{.port}}` | Allocated port number, if any |
| `{{.user}}` | Current OS username |
| `{{.timestamp}}` | Unix timestamp (integer) |
| `{{.date}}` | ISO date string (`YYYY-MM-DD`) |

### Per-Branch/Worktree Overrides

Use `[[overrides]]` to apply different hook behavior for specific branches or worktrees.
The `match` field is a glob pattern tested against both the branch name and worktree name.

```toml
[[overrides]]
match      = "hotfix/*"    # glob pattern; tested against branch and worktree name
skip_hooks = true          # bool: skip all hooks for matching branches

[[overrides]]
match      = "release-*"
skip       = ["command"]   # string array: skip specific action types for this branch
extra_copy = ["release.env"]    # string array: additional files to copy
extra_run  = ["make release-prep"]  # string array: additional commands to run
```

### Per-directory trust tools (mise, direnv)

Tools like [mise](https://mise.jdx.dev) and [direnv](https://direnv.net) *trust* a config file
the first time you enter its directory. A fresh worktree inherits the repo's `mise.toml` /
`.envrc` as a new, untrusted copy, so the shell that opens in the new tmux pane shows several
"config files are not trusted" **ERROR** lines followed by an interactive `Trust them?
[Yes] [No] [All]` prompt.

**Why the errors, then a prompt:** mise's shell hook (`mise activate` → `mise hook-env`) runs
**non-interactively** on shell startup. Per mise's own behavior, it *"fails with an
untrusted-config error when it cannot prompt"* — so each activation emits the error block. The
`[Yes] [No] [All]` prompt is mise's one interactive trust decision; it works normally inside the
grove pane. The error lines are noise *around* a working prompt, not a grove bug — and mise has
no setting to silence them without also removing the decision (`MISE_QUIET=1` does not suppress
them; verified).

**Recommended (keeps the trust decision):** do nothing special. Let the prompt appear in the new
pane and answer it — `a` (All) trusts that worktree and its parents once. This preserves the
safety gate, which matters when you pull **untrusted third-party code** via
`grove fetch pr/<N>` / `grove fetch issue/<N>`.

**Opt-in (trades the prompt for silence — only for repos you own):** if the prompt is just noise
for your own projects, pre-trust so mise never has to ask. Two forms:

```toml
# ~/.config/grove/hooks.toml — a post_create hook that trusts each new worktree.
# Runs in the new worktree (working_dir defaults to "new"), no-op without the tool, never fails.
[[hooks.post_create]]
type    = "command"
command = "command -v mise >/dev/null 2>&1 && mise trust >/dev/null 2>&1 || true"
timeout = 15
```

or, equivalently, mise's own `trusted_config_paths` in `~/.config/mise/config.toml` listing the
parent directory of your worktrees. `post_create` hooks fire **before** grove creates the tmux
session, so either approach means no error flash on first open.

> **Security tradeoff:** any pre-trust approach (the hook above, `trusted_config_paths`, or
> `MISE_YES=1`) trusts config **including untrusted third-party code** from `grove fetch`. A
> malicious `mise.toml` / `.envrc` then runs on first shell activation with no prompt. If you
> review external PRs, keep the prompt — or scope pre-trust to a directory that only holds repos
> you own. The same pattern applies to any tool that gates on per-directory trust (direnv:
> `direnv allow`).

### Complete hooks.toml Example

```toml
# .grove/hooks.toml

[hooks]
# Override global post_create hooks for this project (instead of appending)
override_post_create = true

[[hooks.post_create]]
type     = "copy"
from     = ".env.example"
to       = ".env"
on_failure = "warn"

[[hooks.post_create]]
type     = "copy"
from     = "config/master.key"
to       = "config/master.key"
required = true

[[hooks.post_create]]
type        = "command"
command     = "bundle install"
working_dir = "new"
timeout     = 300
on_failure  = "fail"

[[hooks.post_switch]]
type    = "command"
command = 'echo "Switched to {{.worktree}} on {{.branch}}"'

# Skip all hooks for dependabot branches
[[overrides]]
match      = "dependabot/*"
skip_hooks = true
```

### Hook Recipes

Common hook configurations for each lifecycle event:

#### post_create — Run after creating a new worktree

```toml
# Copy credentials and install dependencies in one hooks file
[[hooks.post_create]]
type       = "copy"
from       = ".env.local"
to         = ".env.local"
on_failure = "warn"

[[hooks.post_create]]
type     = "copy"
from     = "config/master.key"
to       = "config/master.key"
required = true              # abort worktree creation if missing
on_failure = "fail"

[[hooks.post_create]]
type        = "command"
command     = "bundle install"
working_dir = "new"
timeout     = 300
on_failure  = "fail"         # fail: dependencies are required

[[hooks.post_create]]
type = "symlink"
from = "node_modules"
to   = "node_modules"
```

#### post_switch — Run after every worktree switch

```toml
# Pull latest changes after switching
[[hooks.post_switch]]
type        = "command"
command     = "git pull origin main --ff-only"
on_failure  = "warn"

# Run database migrations (Rails)
[[hooks.post_switch]]
type        = "command"
command     = "bin/rails db:migrate"
working_dir = "new"
timeout     = 120
on_failure  = "warn"

# Rebuild frontend assets (Node)
[[hooks.post_switch]]
type        = "command"
command     = "npm run build"
working_dir = "new"
timeout     = 180
on_failure  = "warn"

# Log switches for debugging
[[hooks.post_switch]]
type    = "command"
command = "echo \"$(date): switched to {{.worktree}} ({{.branch}})\" >> ~/.grove/switch.log"
```

#### pre_switch — Run before leaving a worktree

```toml
# Stop background processes before switching away
[[hooks.pre_switch]]
type        = "command"
command     = "pkill -f 'webpack-dev-server' || true"
on_failure  = "ignore"

# Save session state
[[hooks.pre_switch]]
type    = "command"
command = 'echo "{{.worktree}}" > ~/.grove/last-worktree'
```

#### pre_remove — Run before deleting a worktree

```toml
# Stop Docker containers before removal
[[hooks.pre_remove]]
type        = "command"
command     = "docker compose stop"
on_failure  = "ignore"
```

### Hook Troubleshooting

**Hooks not running?** Common causes and how to diagnose:

1. **Enable logging** — set `GROVE_LOG=1` to write hook execution details to `~/.grove/grove.log`:
   ```bash
   GROVE_LOG=1 grove to my-worktree
   cat ~/.grove/grove.log   # shows which hooks fired, exit codes, timing
   ```

2. **Wrong file location** — hooks must be in `.grove/hooks.toml` (project) or
   `~/.config/grove/hooks.toml` (global). A file named `hooks.toml` in the repo root is ignored.

3. **Using `--peek` or `--no-hooks`**: both skip all hooks by design. Remove the flag for a
   full switch with hooks. To stay in your shell and still run hooks, use `--here`.

4. **Branch matches a skip pattern** — check `[[overrides]]` entries in your hooks file.
   An override with `skip_hooks = true` silences all hooks for matching branches:
   ```toml
   # This skips ALL hooks for any branch matching "dependabot/*"
   [[overrides]]
   match      = "dependabot/*"
   skip_hooks = true
   ```

5. **Hook times out** — the default timeout is 60 seconds. Long-running commands
   (e.g., `bundle install`, `npm run build`) need an explicit `timeout` value:
   ```toml
   [[hooks.post_create]]
   type    = "command"
   command = "bundle install"
   timeout = 300   # 5 minutes
   ```

6. **Run `grove doctor`** — validates hooks file syntax and reports configuration errors.

---

## Environment Variables

These are read at runtime and never written to config files.

| Variable | Values | Purpose |
|----------|--------|---------|
| `GROVE_SHELL` | `1` | Set by shell integration. Enables the directive protocol (cd:, env:, tmux-attach:, tmux-attach-cc:). |
| `GROVE_SHELL_VERSION` | integer | Set by shell integration. Binary warns if shell is outdated. |
| `GROVE_TUI` | `0` to disable | Set to `0` to disable TUI mode. Bare `grove` shows help instead. Default: enabled. |
| `GROVE_AGENT_MODE` | any non-empty | Forces isolated Docker strategy and suppresses tmux for AI agent workloads. In external mode with `[plugins.docker.external.agent] enabled = true`, `grove to` never touches the stack, and `grove to --up` does not move it (if the target has no isolated stack yet, it prints an `agent mode:` notice on stderr). `grove up --isolated` starts a stack for the worktree. To suppress tmux alone for one invocation, use `--no-tmux` on `grove to` / `grove new` instead. |
| `GROVE_LOG` | `1` or path | Enable command-level logging. `1` writes to `~/.grove/grove.log`. |
| `GROVE_DEBUG` | `1` or path | Enable TUI debug logging. `1` writes to `~/.grove-debug.log`. |
| `GROVE_NO_COLOR` | any non-empty | Disable all colored output. Also respected: `NO_COLOR`. |
| `GROVE_HIGH_CONTRAST` | any non-empty | Use high-contrast color scheme in TUI. |
| `GROVE_LIGHT_MODE` | `1` / `0` | Override terminal light/dark detection. `1` = light mode, `0` = dark mode. |
| `GROVE_NONINTERACTIVE` | any non-empty | Disable all interactive prompts. Commands fail or use defaults instead. |
| `GROVE_CONFIG` | file path | Override the global config file path (default: `~/.config/grove/config.toml`). |
| `GROVE_CD_FILE` | file path | Temp file used by TUI for directory handoff to shell wrapper. Managed by grove. |

### Update notifications

| Variable | Effect |
|---|---|
| `GROVE_NO_UPDATE_NOTIFIER=1` | Suppress the update-available notification entirely |
| `NO_UPDATE_NOTIFIER=1` | Same — honored for compatibility with the npm `update-notifier` convention |
| `GROVE_AGENT_MODE=1` | Suppresses notifications (in addition to other agent-mode behavior) |
| `GROVE_NONINTERACTIVE=1` | Suppresses notifications |

Per-run flags:

| Flag | Effect |
|---|---|
| `--no-update-notifier` | Suppress on this invocation |
| `--check-update` | Force a synchronous check now and exit; bypasses the 24h cooldown |

The check runs in a detached background process and never delays command execution. Notifications are only printed when a newer stable release is available and stdout is a TTY.

The opt-out env vars (`NO_UPDATE_NOTIFIER`, `GROVE_NO_UPDATE_NOTIFIER`, `GROVE_AGENT_MODE`, `GROVE_NONINTERACTIVE`) and the `--no-update-notifier` flag suppress the passive update notices: the CLI box on command exit, the `grove version` annotation, and the dashboard's header badge. In the dashboard, `g u` is an explicit request, so it still opens the upgrade overlay and reports the cached release. Use `grove --check-update` to force a synchronous check that bypasses opt-outs.

---

## Example Configurations

### Minimal Setup

```toml
# .grove/config.toml — minimal config for a project with tmux
project_name = "my-app"

[tmux]
mode = "auto"
```

### Rails Project with External Docker

```toml
# .grove/config.toml — Rails project using a shared compose setup

project_name = "rails-app"
default_base_branch = "main"

[tmux]
mode = "auto"
on_switch = "reset"

[test]
command = "bin/rspec"
service = "app"

[protection]
protected = ["main", "staging"]

[plugins.docker]
enabled    = true
auto_start = true
auto_stop  = true
mode       = "external"

[plugins.docker.external]
path     = "~/code/orchestrator"
env_var  = "APP_DIR"
env_file = ".env.local"
services = ["web", "worker", "jobs"]
copy_files    = [".env.local", "config/master.key", "config/credentials.yml.enc"]
symlink_files = ["config/credentials/development.key"]
symlink_dirs  = ["storage"]
```

### Multi-Agent CI (Agent Stacks)

```toml
# .grove/config.toml — high-concurrency agent workloads with isolated stacks

project_name = "my-app"

[tmux]
mode = "off"          # tmux suppressed; agents don't need sessions

[plugins.docker]
enabled    = true
auto_start = true
auto_stop  = true
mode       = "external"

[plugins.docker.external]
path     = "~/code/orchestrator"
env_var  = "APP_DIR"
services = ["web", "worker"]

[plugins.docker.external.agent]
enabled       = true
max_slots     = 8
services      = ["web", "worker"]
template_path = "~/code/orchestrator/agent-compose.yml"
url_pattern   = "http://localhost:{slot}"
network       = "shared"
```

### Node.js Project with Local Docker

```toml
# .grove/config.toml — Node project with local compose files in each worktree

project_name = "node-app"
default_base_branch = "main"

[tmux]
mode = "auto"

[test]
command = "npm test"

[plugins.docker]
enabled    = true
auto_start = true
auto_stop  = false
mode       = "local"   # docker-compose.yml lives in each worktree
```

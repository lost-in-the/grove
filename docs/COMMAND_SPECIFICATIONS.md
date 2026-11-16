# Grove Command Specifications

## Document Purpose

This document provides exhaustive specifications for each grove command. Every behavior, edge case, and output format is explicitly defined to prevent ambiguity during implementation.

---

## Table of Contents

1. [Global Behaviors](#global-behaviors)
2. [Multiplexer Backends](#multiplexer-backends)
3. [Naming Conventions](#naming-conventions)
4. [Core Commands](#core-commands)
   - [grove ls](#grove-ls)
   - [grove new](#grove-new)
   - [grove open](#grove-open)
   - [grove to](#grove-to)
   - [grove rm](#grove-rm)
   - [grove rename](#grove-rename)
   - [grove here](#grove-here)
   - [grove context](#grove-context)
   - [grove last](#grove-last)
   - [grove join](#grove-join)
   - [grove which](#grove-which)
5. [Docker Commands](#docker-commands)
   - [grove up](#grove-up)
   - [grove down](#grove-down)
   - [grove logs](#grove-logs)
   - [grove kick](#grove-kick)
   - [grove ps](#grove-ps)
   - [grove resolve](#grove-resolve)
6. [Worktree Flow Commands](#worktree-flow-commands)
   - [grove fork](#grove-fork)
   - [grove sync](#grove-sync)
   - [grove diff](#grove-diff)
   - [grove graft](#grove-graft)
   - [grove test](#grove-test)
7. [Utility Commands](#utility-commands)
   - [grove capabilities](#grove-capabilities)
   - [grove identity](#grove-identity)
   - [grove config](#grove-config)
   - [grove init](#grove-init)
   - [grove repair](#grove-repair)
   - [grove trim](#grove-trim)
   - [grove doctor](#grove-doctor)
8. [Exit Codes](#exit-codes)
9. [Output Formatting](#output-formatting)
10. [Other Commands](#other-commands)

---

## Global Behaviors

### Performance Requirement

**Every command MUST complete in <500ms** under normal conditions. If a command cannot complete in this time:
1. Show immediate feedback (spinner or progress indicator)
2. Log reason for delay if >1s

### Terminal Context Detection

Grove must detect its execution context:

| Context | Detection Method | Behavior |
|---------|------------------|----------|
| Inside tmux | `$TMUX` env var set | Use `tmux switch-client` |
| Outside tmux | `$TMUX` not set | Use `tmux attach-session` or spawn new terminal |
| Inside grove shell wrapper | `$GROVE_SHELL` set | Can output `cd:` directives |
| Direct binary execution | `$GROVE_SHELL` not set | Cannot change directory, print instructions instead |
| TUI mode | `$GROVE_CD_FILE` set | TUI writes target path to file; shell wrapper reads and applies cd |

**`GROVE_CD_FILE`:** For TUI invocations (`grove` with no args), the shell wrapper creates a temp file via `mktemp`, sets `GROVE_CD_FILE` to its path, and reads it after the TUI exits to perform the directory change. This is necessary because the TUI runs in alt-screen mode where stdout is not suitable for directive parsing.

### Project Context Detection

Grove operates in the context of a **project**. A project is identified by:

1. **Explicit:** `.grove/` directory in current or parent directory
2. **Implicit:** Bare git repository or git worktree root
3. **Fallback:** Current working directory name

The project name is extracted from:
```
Priority 1: .grove/config.toml → project.name
Priority 2: Git remote origin URL → repo name
Priority 3: Root directory name
```

**Example:**
```
~/projects/grove/.git  →  project = "grove"
~/projects/my-app/.grove/  →  project = (from config or "my-app")
```

A `.grove/` directory is only recognized **inside a git work tree** — the
upward search stops at the git repository root and never runs outside a git
repo. The global `~/.grove` directory (debug logs, update-check cache) is
never treated as a project.

**Bare `grove` (no subcommand):**

| Condition | Behavior |
|-----------|----------|
| Interactive TTY, in a grove project | Launch TUI dashboard |
| Interactive TTY, not in a grove project | Print "not a grove project" diagnosis (same as other commands), exit 10 |
| Not a TTY, or `GROVE_TUI=0` | Print help |

### Worktree Naming Convention

**CRITICAL:** All worktree directories created by grove follow the project's
naming pattern. The default (and recommended) pattern is:

```
{project}-{name}
```

The pattern is configurable via `[naming] pattern` (standard config layering;
set it in the project's `.grove/config.toml` for shared repos). It must
contain `{project}` and `{name}` exactly once
each, and literal characters are limited to `[A-Za-z0-9._-]` — this keeps
directory names safe for git, tmux, GitHub, and shell use, keeps the project
identifiable in every directory name, and keeps the short name recoverable.
Invalid patterns are ignored with a stderr warning and the default is used.

**Tmux sessions always use the canonical `{project}-{name}` form**, regardless
of the directory pattern — session names are grove-internal keys and stay
stable across pattern changes.

**Examples (default pattern):**
| Project | User Input | Worktree Directory | Tmux Session |
|---------|------------|-------------------|--------------|
| grove | testing | grove-testing | grove-testing |
| grove | feature-auth | grove-feature-auth | grove-feature-auth |
| my-app | hotfix-123 | my-app-hotfix-123 | my-app-hotfix-123 |

**Example (custom pattern `{name}.{project}`):**
| Project | User Input | Worktree Directory | Tmux Session |
|---------|------------|-------------------|--------------|
| grove | testing | testing.grove | grove-testing |

**Rationale:** 
- Prevents naming collisions across projects
- Makes `tmux list-sessions` meaningful
- Allows `grove ls` to filter by project

### Display Name vs Full Name

Commands should use **short names** for user-facing display within project context:

```
# grove ls (when in grove project)
NAME          BRANCH    STATUS
testing       testing   clean      ← shows "testing" not "grove-testing"
feature-auth  auth      dirty

# tmux list-sessions (shows full names)
grove-testing: 1 windows
grove-feature-auth: 1 windows
my-app-main: 1 windows
```

---

## Multiplexer Backends

Every command below that "creates a tmux session", "switches sessions", or
"kills a session" acts on whichever multiplexer `[mux] backend` resolved to:
[herdr](https://herdr.dev) or tmux (`auto` prefers the one grove is running
inside, then herdr when both are installed). The command contracts are
identical across backends; the specs say "tmux" for historical reasons.
User-facing surfaces name the resolved backend (the `grove ls` column, TUI
badges, `grove here`'s label), and machine output uses the neutral `"session"`
JSON key in `grove ls --json` and `grove here --json`.

These behaviors differ by backend:

| Behavior | tmux | herdr |
|---|---|---|
| Session identity | session name | checkout path (label is cosmetic) |
| Session status values | `attached` / `detached` / `none` | `active` (the server's focused workspace) / `open` / `none` |
| `grove open` with `[session] popup = true` | `display-popup` overlay | full-window switch |
| `control_mode` (iTerm2 `tmux -CC`) | honored | ignored |
| Agent status in `grove ls` / dashboard | not reported | `idle` / `working` / `blocked` / `done` |
| Several independent servers | n/a | a worktree open in another named session is adopted there (outside herdr: focus + `herdr --session NAME`; inside another session: warning + `cd` only), never duplicated; `grove rm` closes it in every running session |
| Server unusable | stopped server → plain `cd` | stopped server → plain `cd`; protocol mismatch after an upgrade → plain `cd` plus a one-line warning |

Session naming is unchanged: tmux session names and herdr workspace labels both
use the canonical `{project}-{name}` form regardless of the directory pattern.

### Placement

Placement is where you land when you open a worktree. Grove has two
placements, and the words are the same on every backend.

| Placement | Meaning | tmux | herdr | off |
|---|---|---|---|---|
| `session` (default) | The worktree's own session. Grove creates it if needed and moves you to it. | The tmux session `{project}-{name}`. Inside tmux: `switch-client`. Outside tmux: attach (`mode = "auto"`) or print the attach command (`mode = "manual"`). | The herdr workspace for the checkout, created or adopted. Inside herdr: `workspace focus`. Outside herdr: focus, then attach (`auto`) or print `Run: herdr` (`manual`, or under shell integration). | There is no session. Same result as `here`. |
| `here` | The shell or pane you are in. Grove only changes directory. | No session is created, switched to, or attached. The `cd:` directive is the whole move. | Same as tmux. | Same as tmux. |

"off" means `[mux] backend = "off"`, `[tmux] mode = "off"`, or no multiplexer
installed.

Hooks are a separate choice from placement:

| Side effects | Hooks | Dirty check | Stack |
|---|---|---|---|
| default | `pre_switch` and `post_switch` run | runs (`switch.dirty_handling`) | follows only with `--up` or `container_switch` |
| `--no-hooks` | skipped | skipped | never touched |

How to say each one:

| You want | Every run | One run |
|---|---|---|
| Placement `session` | `[session] open_in = "session"` (default) | no flag |
| Placement `here` | `[session] open_in = "here"` | `--here` |
| No hooks | not a setting | `--no-hooks` |
| `here` and no hooks | not a setting | `--peek` (short for `--here --no-hooks`) |

`--here` is on `to`, `last`, `new`, `fork`, `open`, and `fetch`. `--no-hooks`
and `--peek` are on `to` and `last`. `--up` works through the hooks, so it
cannot be combined with `--no-hooks` or `--peek`.

`GROVE_AGENT_MODE` never relocates your client: `to`, `last`, and `open` land
`here`. `grove new` and `grove fork` still create the detached session.

Old spellings still work:

| Old | Now | Notice |
|---|---|---|
| `open_in = "new"` | `open_in = "session"` | `grove doctor` and `grove config` name the new value |
| `open_in = "current"` | `open_in = "here"` | `grove doctor` and `grove config` name the new value |
| `--no-tmux` (on `to` and `new`) | `--here` | hidden from help; prints a deprecation line on stderr |

See [HERDR_INTEGRATION.md](HERDR_INTEGRATION.md) for the full design.

---

## Naming Conventions

### Worktree Names

**Input Validation Rules:**
- Alphanumeric, hyphens, underscores only
- No spaces (auto-convert to hyphens)
- No leading/trailing hyphens
- Max 50 characters
- Case-insensitive matching, lowercase storage

**Transformation Examples:**
| User Input | Stored Name | Reason |
|------------|-------------|--------|
| `testing` | `testing` | Valid |
| `Feature Auth` | `feature-auth` | Lowercase, space→hyphen |
| `fix/bug-123` | `fix-bug-123` | Slash→hyphen |
| `--testing--` | `testing` | Strip leading/trailing |
| `TESTING` | `testing` | Lowercase |

### Branch Names

When creating a worktree, grove creates a branch if needed:

```
Default: branch name = worktree name (override with --branch)

Examples:
  grove new testing          →  branch: testing
  grove new feature-auth     →  branch: feature-auth
  grove new is/123           →  branch: is/123 (issue integration)
  grove new pr/456           →  branch: pr/456 (PR integration)
```

### Directory Locations

Worktrees are created as **siblings** to the main project directory:

```
~/projects/
├── grove/              ← main project (where you run commands)
├── grove-testing/      ← worktree created by `grove new testing`
├── grove-feature-auth/ ← worktree created by `grove new feature-auth`
└── my-other-project/       ← unrelated project
```

**Configurable via:**
```toml
[worktrees]
location = "sibling"  # default: sibling to project
# location = "nested"  # alternative: inside .grove/worktrees/
```

---

## Core Commands

### grove ls

**Purpose:** List all worktrees for the current project with status information.

**Usage:**
```
grove ls [flags]

Flags:
  -p, --paths     Show full paths only (scriptable output)
  -j, --json      Output as JSON
  -q, --quiet     Names only, one per line
```

**Behavior:**

1. Detect current project
2. Find all worktrees belonging to this project
3. For each worktree, determine:
   - Name (short name without project prefix)
   - Branch name
   - Git status (clean/dirty/conflict)
   - Tmux session status (attached/detached/none)
   - Docker status (if docker plugin enabled)
4. Display in table format

**Output Format (default):**
```
NAME            BRANCH          STATUS     TMUX        PATH
────────────────────────────────────────────────────────────────────────
• main          main            clean      attached    ~/projects/grove
  testing       testing         clean      detached    ~/projects/grove-testing
  feature-auth  feature/auth    dirty      none        ~/projects/grove-feature-auth
```

**Column Definitions:**
- `•` = current worktree (determined by $PWD)
- `NAME` = short name (without project prefix)
- `BRANCH` = current branch
- `STATUS` = git status: `clean`, `dirty` (uncommitted changes), `conflict`, `detached`
- `TMUX` = session status: `attached` (you're in it), `detached` (exists, not attached), `none` (no session). Under herdr the values are `active` (the server's focused workspace), `open` (the workspace exists), and `none`. **The header is named after the active backend**: `TMUX` under tmux, `HERDR` under herdr, `SESSION` when none is being driven. The values follow the backend (above).
- `PATH` = absolute path

**Output Format (--paths):**
```
~/projects/grove
~/projects/grove-testing
~/projects/grove-feature-auth
```

**Output Format (--json):**
```json
{
  "project": "grove",
  "current": "main",
  "worktrees": [
    {
      "name": "main",
      "full_name": "grove",
      "branch": "main",
      "path": "~/projects/grove",
      "status": "clean",
      "session": "attached",
      "current": true
    }
  ]
}
```

**Edge Cases:**
| Scenario | Behavior |
|----------|----------|
| No worktrees exist | Show message: "No worktrees found for project 'X'. Create one with: grove new <name>" |
| Not in a git repo | Error: "Not in a git repository. Grove requires a git project." |
| Worktree dir missing | Show with status: `missing` and path in red |
| Git worktree corrupted | Show with status: `corrupted` |

`--quiet` and `--json` cannot be combined.

**Exit Codes:**
- 0: Success
- 1: Error
- 10: Not a grove project

---

### grove new

**Purpose:** Create a new worktree with its session and Docker stack.

**Aliases:** `spawn` (implies `--json` output), `n`

**Usage:**
```
grove new [name] [flags]

Arguments:
  name    Name for the new worktree (asked for when left out in a terminal; required otherwise)

Flags:
  -b, --branch <branch>      Branch name to create (default: worktree name)
  -f, --from <ref>           Create branch from this ref (default: HEAD)
      --from-branch <branch> Check out an existing local or remote branch (no new branch created)
      --dirty                Carry over 'git diff HEAD' from the current worktree (requires --from-branch)
  -j, --json                 Output as JSON with switch_to field
      --mirror <ref>         Create environment worktree tracking a remote branch (e.g., origin/main)
  -u, --up                   Also bring the stack to the worktree
      --no-docker            Do not bring the stack, even with auto_up
      --here                 Stay in the shell or pane you are in: change directory only, no session
  -n, --no-switch            Stay where you are after the worktree is created
```

`--up` and `--no-docker` are the per-run forms of `auto_up = true` and `false`. They cannot be combined. `grove new`, `grove fork`, `grove fetch`, and `grove open` share these two flags, `--json`, and (except `open`) `--no-switch`, with the same help text.

`--here` sets the [placement](#placement) for this run. No session is created. Docker and hooks still run.

`--mirror`, `--from`, `--branch`, and `--from-branch` are mutually exclusive — pick the one that matches your intent.

**Behavior:**

1. **Validate name:**
   - Apply naming transformations
   - Check for existing worktree with same name
   - If `--dirty` is set without `--from-branch`, return an error before any creation

2. **(If `--dirty`) Capture diff** from the current worktree via `git -C <project-root> diff HEAD` (working tree + staged tracked changes; untracked files excluded by design). Held in memory until step 5; failures here abort the command before any worktree is created.

3. **Create worktree:**
   - If `--mirror` specified: verify remote branch exists, create environment worktree tracking it
   - If `--from-branch <branch>` specified: check out the existing branch in the new worktree (`git worktree add <path> <branch>`). No new branch is created. Git refuses if the branch is already checked out elsewhere — that guardrail is intentional.
   - Otherwise: create new worktree with branch matching the name
   ```bash
   git worktree add <path> <branch>
   ```

3. **Record machine-local git excludes** in the shared `$GIT_COMMON_DIR/info/exclude` so grove's per-worktree artifacts don't show as untracked. (Config is no longer symlinked per worktree — it resolves from the main worktree via git's common dir.)

4. **Register in state** (`AddWorktree`) with path, branch, created/accessed timestamps.

5. **Copy / symlink worktree files** from `plugins.docker.external.{copy_files, symlink_files, symlink_dirs}`. Runs unconditionally — `--no-docker` does not skip this step.

6. **Create the session:**
   - Session name = `{project}-{name}`
   - Start in worktree directory

7. **Execute post-create hooks** (user-configured and plugin hooks). In external Docker mode this never moves the stack: the env file is not written. After `grove new`, the stack stays on the worktree it was on. Run `grove up` in the new worktree or `grove to <name> --up`, create with `grove new <name> --up`, or set `auto_up = true`.

8. **Bring the stack up** (unless `--no-docker`):
   - Only runs with `--up` for this invocation, or `plugins.docker.auto_up = true` as the standing form. Off by default (agent stacks no longer imply it)
   - Calls `docker.Up()` for the new worktree path. In external mode this is the only create-time step that puts the stack on the new worktree: it writes `env_var` to the env file and starts the services. It runs even with `--no-switch` or `--json`
   - The dashboard create flow runs the same epilogue, so CLI- and TUI-created worktrees provision identically

9. **(If `--dirty`) Apply the captured patch** via `git -C <new-worktree> apply <tempfile>`:
   - Empty patch (no uncommitted changes in source): informational message, no-op
   - Non-empty patch that applies cleanly: success message
   - Non-empty patch that fails to apply: warning to stderr — the original worktree is untouched, the new worktree is intact, and the user is told to re-apply manually. Not a hard failure because the worktree creation already succeeded
   - All transferred edits land in the new worktree as **unstaged** changes regardless of staging state in the source; re-stage manually if needed

**Output (Success):**
```
✓ Created worktree 'testing'
✓ Created tmux session 'grove-testing'
✓ Stack is up
```
The session line names the backend: `tmux` or `herdr`.

**When a configured file is not copied or linked:** the worktree is kept, and the command exits **14**. Stderr shows one line per failed entry, then one line with the remedy. This holds in every mode, `--json` included.
```
Not copied: config/secret.key (missing in the main worktree)
The worktree was created, but 1 file is missing. Fix the source, then run `grove doctor feature --fix`.
```
Symlink entries read `Not linked:`. With `--json`, the result object is still printed on stdout, with two extra fields. `provisioned` is `false` when any entry failed or state registration failed. `file_setup` lists every entry:
```json
{
  "name": "feature",
  "created": true,
  "provisioned": false,
  "file_setup": {
    "copied": ["config/database.yml"],
    "linked": [],
    "failed": [{"field": "copy_files", "path": "config/secret.key", "error": "missing in the main worktree"}]
  }
}
```
If state registration fails, stderr adds `Not registered: <reason>` and a `grove adopt <path>` line, and the exit code is also 14. If the config fails to load, no worktree is created and the command exits 1 with the config error.

**Output (Already Exists):**
```
✗ Worktree 'testing' already exists

  Path:   ~/projects/grove-testing
  Branch: testing
  Status: clean

To switch to it: grove to testing
To remove it:    grove rm testing
```
**Exit code: 2** (`ResourceExists`, the same code `grove fork` uses)

**Output (Branch Exists, No Worktree):**
```
✓ Created worktree 'feature-auth' at ~/projects/grove-feature-auth
✓ Checked out existing branch 'feature/auth'
✓ Created tmux session 'grove-feature-auth'
```

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Name already exists | Error with info about existing worktree (see above) |
| Branch exists, worktree doesn't | Create worktree with existing branch |
| Invalid name characters | Auto-transform and proceed with warning |
| Disk full | Error: "Failed to create worktree: {git error}" |
| `--from-branch <branch>` and branch is checked out elsewhere | Git refuses with "branch already checked out at <path>"; grove surfaces the error and exits non-zero. The user must switch the other worktree off the branch first. |
| `--from-branch <branch>` with branch that only exists on origin | Grove fetches `origin/<branch>:<branch>` into a local ref (best-effort; logged but non-fatal), then `git worktree add` checks it out. |
| `--dirty` with no uncommitted changes in source | Informational message ("no uncommitted changes to transfer"), worktree still created. |
| `--dirty` patch fails to apply (conflicts) | Warning to stderr, worktree intact, source unmodified, user told to re-apply manually. Non-zero in this case is *not* returned. |
| `--dirty` without `--from-branch` | Validation error before any state changes. |
| No write permission | Error: "Cannot create worktree: permission denied at {path}" |
| Inside a worktree (not main) | Still works, creates sibling |
| Parent directory doesn't exist | Create parent directories |
| No multiplexer installed | Skip session creation |
| Already have session with name | Attach to existing session |

**Exit Codes:**
- 0: Success (worktree created)
- 1: Error: git could not create the worktree, the name is invalid, the config did not load, or the `--mirror` branch was not found
- 2: Worktree already exists
- 10: Not a grove project
- 14: Worktree created, but a configured file was not copied or linked (see above)

---

### grove open

**Purpose:** Open a worktree session — create if needed, launch configured command, attach.

**Usage:**
```
grove open [name] [flags]

Arguments:
  name    Name of worktree to open (a picker opens when left out)

Flags:
      --no-create      Only attach to existing worktree, error if not found
      --command <cmd>  Override session command
      --no-popup       Skip popup, switch or attach to the session instead
      --here           Stay in the shell or pane you are in: change directory only, no session
  -u, --up             Also bring the stack to the worktree
      --no-docker      Do not bring the stack, even with auto_up
  -j, --json           Output as JSON with switch_to field
```

`--up` brings the stack to the worktree whether `grove open` created it or it already existed. `auto_up` and `--no-docker` only apply when `grove open` creates the worktree. `--up` and `--no-docker` cannot be combined.

`--here` sets the [placement](#placement) for this run. The worktree is created if needed. No session is created and the session command does not run.

**Behavior:**

1. **Ensure worktree exists:**
   - If worktree found: proceed
   - If not found and `--no-create` not set: create worktree (same as `grove new`). After `grove open`, the stack stays on the worktree it was on. Use `grove open <name> --up`, run `grove up` in the worktree, or set `auto_up = true`.
   - If not found and `--no-create` set: error

2. **Ensure tmux session exists:**
   - Create session with configured command (from `[session]` config or `--command`)
   - If session already exists: check if command is running

3. **Launch configured command:**
   - If session has a shell and command not running: `tmux send-keys` the command
   - If command already running: skip (idempotent)

4. **Attach:**
   - If `popup = true` in config and inside tmux: `tmux display-popup`
   - If inside tmux: `tmux switch-client`
   - If outside tmux: `tmux attach-session`

**Configuration:**
```toml
[session]
command = "claude"     # What to run in sessions (default: "" = $SHELL)
popup = true           # Use tmux display-popup for grove open
popup_width = "80%"
popup_height = "80%"
```

**Output (New worktree):**
```
✓ Created worktree 'feature-x'
✓ Created session 'grove-feature-x' running 'claude'
```

**Output (Existing worktree, reattach):**
```
✓ Launched 'claude' in existing session
```
*Popup opens or session switches*

When `grove open` creates the worktree, it reports files that were not copied or linked the same way as `grove new`: stderr lines, `provisioned` and `file_setup` in `--json`, exit 14. It adds no such fields when the worktree already existed.

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Worktree exists, session exists, command running | Reattach only (fully idempotent) |
| Worktree exists, no tmux session | Create session and launch |
| No `[session]` config | Opens shell session (same as `grove to`) |
| `--no-create` and worktree missing | Error with suggestion |
| Tmux not available | Emit cd directive, skip session management |
| Popup outside tmux | Fall back to tmux attach |

**Exit Codes:**
- 0: Success
- 1: Error, including worktree not found with `--no-create`
- 10: Not a grove project
- 14: Worktree created, but a configured file was not copied or linked

---

### grove to

**Purpose:** Move to an existing worktree. By default you land in its session; see [Placement](#placement). `grove to` moves you only. It never touches the Docker stack unless you ask (`--up`, or `container_switch` set to `auto` or `prompt`). `switch` is an alias of `to`.

Two things can move: you, and the stack. `grove to` moves you. `grove up` brings the stack to the worktree you are in. `grove to <name> --up` does both.

**Usage:**
```
grove to [name] [flags]

Arguments:
  name    Name of worktree to move to (a picker opens when left out)

Flags:
  -j, --json      Output as JSON with switch_to field
  -u, --up        Also bring the stack to the worktree you move to (forces container_switch = "auto" for this call)
      --here      Stay in the shell or pane you are in: change directory only, no session
      --no-hooks  Skip hooks and the dirty check for this run. Cannot combine with --up
      --peek      Look without side effects: short for --here --no-hooks. Cannot combine with --up
```

`--no-tmux` is the old spelling of `--here`. It still works, is hidden from help, and prints a deprecation line on stderr.

**Behavior:**

1. **Find worktree:**
   - Search by short name first (within current project)
   - Fall back to full name match
   - Error if worktree is stale (directory missing)

2. **Check dirty state** (unless `--no-hooks` or `--peek`):
   - Inspect the *current* worktree for uncommitted changes (`git status --porcelain`)
   - Behavior controlled by `switch.dirty_handling` in `.grove/config.toml`:
     - `"warn"` (default): Print one line on stderr that names the worktree and counts the files (`feature-auth has 3 uncommitted files`), then proceed. Never prompts and never fails, with or without a TTY. With `--json` the line still goes to stderr and stdout holds only the JSON result
     - `"ignore"`: Proceed and print nothing
     - `"prompt"`: In interactive mode (TTY), show dirty files and ask "Switch anyway?". In non-interactive mode, fall back to refuse behavior
     - `"refuse"`: Block the switch, list dirty files, suggest committing/stashing or changing config
     - `"auto-stash"`: Automatically run `git stash push -m "grove: auto-stash before switch to {name}"`, then proceed. The stash stays parked after the move, and git stashes are shared across all worktrees
   - If the dirty check itself fails (e.g., git error), treat the worktree as clean and proceed — never block the user on a failed status check
   - `--no-hooks` and `--peek` always bypass the dirty check (the run has no side effects)

3. **Handle the session** (skipped entirely when the placement is `here`: `--here`, `--peek`, `open_in = "here"`, or `GROVE_AGENT_MODE`). The steps below name the tmux commands; herdr does the same through `workspace focus`:
   - If session exists and inside tmux: `tmux switch-client -t {session}`
   - If session exists and outside tmux: `tmux attach -t {session}` (or `tmux -CC attach` in iTerm2 when `control_mode` is enabled)
   - If session doesn't exist: Create it, then attach/switch

4. **Fire pre-switch hooks** (unless `--no-hooks` or `--peek`):
   - Whether the stack follows the move is controlled by `switch.container_switch`. `--up` forces `"auto"` for one call:
     - `"off"` (default): The Docker plugin's switch hooks do not run. No env file write, no env directive, no stop or start, in every Docker mode. Other plugins' hooks and `hooks.toml` hooks still fire.
     - `"auto"`: The stack follows every move (respects `auto_start`/`auto_stop`).
     - `"prompt"`: Ask before the stack follows. Falls back to `auto` in non-interactive sessions.

5. **Switch session** (if inside the multiplexer and the placement is `session`): `tmux switch-client -t {session}`

6. **Fire post-switch hooks** (bring the stack up, etc.) before the session switch so progress is visible in current session (unless `--no-hooks` or `--peek`). The `container_switch` gate from step 4 applies here too.

7. **Change directory:**
   - If inside tmux: session switch handles navigation
   - If shell integration active: Output `cd:{path}` directive, and `tmux-attach:` directive in auto mode
   - If direct execution: Print cd instructions

8. **Update "last" tracking:**
   - Store current worktree as "last" for `grove last` command

9. **Report where the stack is** (shared external stack only, every time, stderr only). It reads the env file and makes no Docker call:
   - Stack on another worktree: `Stack: on main (not here). Run `grove up` to bring it.`
   - Stack on the target: `Stack: on feature (here).`
   - Env var unset: `Stack: not on any worktree. Run `grove up` to bring it.`
   - Not printed in local mode or agent mode. `--json` adds `stack_on` (worktree name, omitted when unset) and `stack_here` (bool) to stdout instead of the line.

**Output (Inside tmux, via shell wrapper):**
```
✓ Switched to 'testing'
```
*Shell wrapper changes directory automatically*

**Output (Inside tmux, direct execution):**
```
✓ Switched to tmux session 'grove-testing'
```
*Tmux session switches, directory follows*

**Output (Outside tmux, via shell wrapper):**
```
✓ Attached to tmux session 'grove-testing'
cd:~/projects/grove-testing
```
*New tmux client opens, shell changes directory after*

**Output (Outside tmux, direct execution):**
```
✓ Tmux session 'grove-testing' ready

To attach: tmux attach -t grove-testing
To enter directory: cd ~/projects/grove-testing
```

**Output (Dirty worktree, refuse mode):**
```
✗ worktree 'feature-auth' has uncommitted changes:
  M internal/auth.go
  ?? internal/auth_test.go

Commit or stash your changes, or set dirty_handling = "warn" in .grove/config.toml
```
**Exit code: 1**

**Output (Dirty worktree, warn mode, the default):**
```
⚠ feature-auth has 3 uncommitted files
✓ Switched to 'testing'
```

**Output (Dirty worktree, auto-stash mode):**
```
✓ Stashed changes in 'feature-auth'
✓ Switched to 'testing'
```

**Output (Dirty worktree, prompt mode — user declines):**
```
⚠ worktree 'feature-auth' has uncommitted changes:
  M internal/auth.go
  ?? internal/auth_test.go

Switch anyway? [y/N] n
```
**Exit code: 1**

**Output (Worktree not found):**
```
✗ Worktree 'testng' not found

Did you mean?
  • testing

Available worktrees:
  • main
  • testing
  • feature-auth

Create new: grove new testng
```
**Exit code: 1**

**Output (Ambiguous partial match):**
```
✗ Ambiguous worktree name 'test'

Matches:
  • testing
  • test-auth

Please be more specific.
```
**Exit code: 1**

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Already in target worktree | Message: "Already in 'testing'" plus the Stack line (exit 0). Skips the dirty gate, hooks, and state recording, but still cd's back to the worktree root from a subdirectory and — outside tmux — creates/attaches the session like a real switch. The stack is not touched without `--up` |
| Already in target worktree, `--up`, stack already on the target (or local mode) | The stack is started here: only the Docker plugin's post-switch hook runs for the target (`auto_start` applies), so a stack that is down (after `grove down`) comes up and a stack that is up is left running. No "Stack is now on" line is printed, because the stack did not move. With `--peek` nothing runs |
| Already in target worktree, external Docker mode, `--up` (or `container_switch` auto/prompt), stack not on the target | The stack is brought here: the Docker plugin's pre-switch and post-switch hooks run for the target (`auto_start` applies), and one line is printed: "Stack is now on 'testing' (was on 'main')". The line is printed only when the env file, re-read after the hooks, names the target. In agent mode the plugin picks its own strategy and may decline, in which case it prints its own notice and no "Stack is now on" line appears. The dirty gate, other hooks, and `last_worktree` recording stay skipped, so the A↔B toggle still holds. With `--peek` nothing runs. When the env file already names the target, see the row above. `--json` output only gains the stack fields |
| Agent mode, `--up`, no isolated stack for the target | The agent strategy leaves the stack alone and prints on stderr: "agent mode: 'testing' has no isolated stack. The stack was not brought here (it is on 'main')." then "Run `grove up --isolated` here to start an isolated stack." Plain `grove to` never reaches the Docker plugin, so it prints no such notice |
| Worktree directory missing | Error: "Worktree directory missing. Run: grove repair testing" |
| Tmux not running | Start tmux server, create session, attach |
| Partial name matches one | Switch to it (e.g., `grove to test` → `testing` if unambiguous) |
| Partial name matches multiple | Error with list of matches |
| Frozen worktree | Auto-resume, then switch |
| Session exists but wrong directory | Detect drift and correct per `tmux.on_switch` setting |
| Dirty worktree, warn mode (default) | Print `<name> has N uncommitted files` on stderr (`1 uncommitted file` for one), proceed with switch. Same with and without a TTY |
| Dirty worktree, ignore mode | Proceed with switch, print nothing |
| Dirty worktree, refuse mode | Block switch, list dirty files, exit 1 |
| Dirty worktree, auto-stash mode | Stash changes automatically, proceed with switch. The stash stays parked after the move; git stashes are shared across all worktrees |
| Dirty worktree, prompt mode (TTY) | Show dirty files, ask user to confirm, abort or proceed |
| Dirty worktree, prompt mode (non-TTY) | Fall back to refuse behavior (exit 1) |
| Dirty worktree with `--no-hooks` or `--peek` | Bypass dirty check entirely, proceed with switch |
| `--here` or `--peek` | No session is created, switched to, or attached; cd directive still emitted |
| `--no-hooks` without `--here` | You land in the session as usual; no hook runs and the dirty check is skipped |
| Dirty check fails (git error) | Treat as clean, proceed with switch |
| container_switch = "off" (default) | `to` does nothing to Docker, including the env file in external mode |
| container_switch = "auto" | The stack follows every `to`, as before this setting defaulted to "off" |
| container_switch = "prompt" (TTY) | Ask before the stack follows; user can decline |
| container_switch = "prompt" (non-TTY) | Fall back to auto behavior |
| `--up` | Forces `auto` for this call, whatever the setting |
| `--up` with `--peek` or `--no-hooks` | Error: the flags cannot be combined |
| iTerm2 + control_mode enabled | Use `tmux -CC attach` for native window integration |

**Directory Drift Detection:**

When switching to a worktree whose tmux session already exists (inside tmux), grove detects if the session's active pane has drifted from the worktree root. Behavior is controlled by `tmux.on_switch` config:

| `tmux.on_switch` | Behavior |
|------------------|----------|
| `"reset"` (default) | Send `cd "<worktree-path>"` to the session pane |
| `"warn"` | Print a warning about the drift, leave directory unchanged |
| `"ignore"` | Do nothing, leave directory unchanged |

Drift is only corrected when the pane is a shell (not running a program).

**Exit Codes:**
- 0: Success
- 1: Error: worktree not found, switch refused due to dirty worktree, or a required hook failed
- 10: Not a grove project

---

### grove rm

**Purpose:** Remove a worktree and its session.

**Usage:**
```
grove rm <name> [flags]

Arguments:
  name    Name of worktree to remove (required)

Flags:
  -f, --force          Remove dirty worktrees; with --unprotect, remove protected worktrees
      --unprotect      Allow removing protected worktrees (requires --force)
      --dry-run        Show what would be removed without making changes
      --keep-branch    Don't delete the associated branch
      --delete-branch  Delete the associated branch without prompting
```

**Behavior:**

1. **Find worktree** (same matching as `grove to`)

2. **Safety checks:**
   - Cannot remove main worktree
   - Cannot remove protected worktrees (unless `--force --unprotect`)
   - Cannot remove current worktree (must switch away first)
   - Cannot remove if dirty (unless `--force`)

3. **Kill the session** (if exists)

4. **Remove worktree:**
   ```bash
   git worktree remove <path>
   # or with --force:
   git worktree remove --force <path>
   ```

5. **Optionally delete branch** (unless `--keep-branch`):
   - Only if branch was created by grove
   - Only if branch is fully merged or user confirms

6. **Clean up:**
   - Remove from "last" tracking if it was last
   - Remove any grove metadata

**Output (Success):**
```
✓ Killed session 'grove-testing'
✓ Removed worktree 'testing'
✓ Deleted branch 'testing'
```

**Output (Has uncommitted changes):**
```
✗ worktree 'testing' has uncommitted changes

  M  src/main.go

To remove anyway: grove rm testing --force
To switch and commit: grove to testing
```
**Exit code: 7**

**Output (Trying to remove current):**
```
✗ cannot remove current worktree

Switch to another worktree first: grove to main
```
**Exit code: 7**

**Output (Trying to remove main):**
```
✗ cannot remove the main worktree

The main worktree is your primary project directory.
To remove the entire project, delete it manually.
```
**Exit code: 7**

**Output (Branch not fully merged):**
```
⚠ Branch 'testing' is not fully merged into 'main'

  3 commits ahead of main

Delete branch anyway? [y/N]: 
```

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Worktree doesn't exist | Error: "Worktree 'X' not found" |
| Directory already deleted | Clean up git worktree reference, report success |
| Tmux session doesn't exist | Skip, continue with worktree removal |
| Branch used by another worktree | Keep branch, just remove worktree |
| Currently in target worktree | Error: must switch away first |
| Removing "last" worktree | Clear "last" reference |

**Exit Codes:**
- 0: Success
- 1: Worktree not found
- 7: Cannot remove (main, protected, current, or dirty without --force)
- 10: Not a grove project

---

### grove rename

**Purpose:** Rename a worktree, updating its directory, state entry, and session.

**Usage:**
```
grove rename <old> <new>

Arguments:
  old    Current short name of the worktree (required)
  new    New short name for the worktree (required)
```

**Behavior:**

1. **Find worktree** by old name (same matching as `grove to`)

2. **Safety checks:**
   - Cannot rename main worktree
   - Cannot rename protected worktrees
   - Cannot rename current worktree (must switch away first)
   - New name must not already be in use

3. **Move worktree:**
   ```bash
   git worktree move <old-path> <new-path>
   ```

4. **Rename state entry:** Re-key the worktree in `.grove/state.json`

5. **Update path in state:** Update the stored path to reflect the new directory

6. **Rename the session** (if exists). Under tmux:
   ```bash
   tmux rename-session -t <old-session> <new-session>
   ```
   Under herdr the workspace label is renamed.

**Output (Success):**
```
✓ Renamed worktree 'old-name' to 'new-name'
✓ Renamed session 'project-old-name' to 'project-new-name'
```

**Output (Protected):**
```
✗ worktree 'staging' is protected
```
**Exit code: 7**

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Old name doesn't exist | Error: "worktree 'X' not found" |
| New name already taken | Error: "a worktree named 'X' already exists" |
| Is the main worktree | Error: "cannot rename the main worktree" |
| Is the current worktree | Error: must switch away first |
| Session doesn't exist | Skip the session rename, succeed |

**Exit Codes:**
- 0: Success
- 1: Worktree not found
- 7: Cannot rename (main, protected, or current)
- 10: Not a grove project

---

### grove here

**Purpose:** Show information about the current worktree.

**Usage:**
```
grove here [flags]

Flags:
  -q, --quiet             Just print the worktree name
  -j, --json              Output as JSON
      --check-mount       Compare the worktree the stack is on with what the running containers mount
      --require-current   With --check-mount, also exit non-zero if you are not in the worktree the stack is on
```

`--quiet` and `--json` cannot be combined.

**Behavior:**

1. Detect current worktree from `$PWD`
2. Gather status information
3. Display

**Mount check (`--check-mount`)**

When passed, `grove here` short-circuits the default info display and instead:

1. Reads `[plugins.docker.external].env_var` from the configured `env_file` — this is the worktree path grove last wrote (the worktree the stack is on).
2. For each configured service, runs `docker compose ps -q <service>` to get the running container, then `docker inspect` to find the mount whose `Destination` matches `[plugins.docker.external].mount_dest` (default `/app`). A service listed in `[plugins.docker.external].mount_dests` (e.g. `{ worker = "/srv/worker" }`) is probed at its own path instead.
3. Compares the container's actual `Source` against the worktree the stack is on. A source that is the worktree root or a directory inside it verifies, so a service that mounts only a subdirectory (for example `web = "/project/app"` in `mount_dests`, with host `<worktree>/app` mounted there) is not reported as drift.

**Per-service status**

Every service gets exactly one status:

| Status | Meaning | Printed as |
|---|---|---|
| `verified` | Mount source equals the worktree the stack is on | `✓ app ok: <path>` |
| `drift` | Mount source differs from the worktree the stack is on | warning: `<service> drift: mounts <path>, stack is on <path>` |
| `not_running` | `docker compose ps -q` returned no container | faint note: `container not running` |
| `no_mount` | Container runs, but no bind mount is at the probed path (nothing is mounted there, or a named volume or tmpfs is) | warning: the service mounts the worktree at a different path or not at all (set `mount_dests`) |
| `error` | A docker call failed (daemon down, `docker inspect` failed, unparseable output) | error line with the docker message |

**Summary line**

The last line is computed from the statuses and never reads as success unless every service was verified:

| Situation | Line |
|---|---|
| Every service `verified` | `All N services mounted from the worktree the stack is on.` |
| Anything else | `N of M services verified; D drifted; K not checked` (`D` omitted when 0; `K` counts `not_running`, `no_mount`, `error`, and is omitted when 0) |

With every service stopped the line is `0 of M services verified; M not checked`.

The header reads `Mount check — '<worktree>'` — deliberately outcome-neutral, since it prints before any comparison has run. It used to read `Mount drift — '<worktree>'`, which looked like a verdict even when the report below it came back clean.

**Here-vs-stack mismatch**

Separately from env-vs-container drift, `--check-mount` also compares the worktree you are in against the worktree the stack is on. These can differ (for example you are in `feature-b` but the stack is on `feature-a`). When they differ, the output includes:

```
note: you are in 'feature-b'; the stack is on 'feature-a'
```

This note is informational only by default — it does not change the exit code, since env-vs-container parity is the documented contract for `--check-mount`'s exit code. Pass `--require-current` to gate on it too (see below).

**Stack not on any worktree**

The comparison above needs to know which worktree the stack is on. That can fail — the env var is unset (nothing has run `grove up` for this stack yet), or the worktree manager itself errored. Without `--require-current` this is silent, same as today: nothing to compare against, so nothing is reported. With `--require-current`, silence would mean the guard can't tell whether you're in the right worktree and passes anyway — so instead it fails closed:

```
could not tell which worktree the stack is on, failing --require-current
```

and exits `13` (`MountCheckMismatch`), the same code as an actual here-vs-stack mismatch.

**Exit codes:**

| Code | Meaning |
|---|---|
| `0` | No drift and no docker error. Stopped (`not_running`) and unmounted (`no_mount`) services are informational: they exit `0`, but the summary line says how many were not checked. Also `0` when external mode isn't configured. |
| `6` (`ExternalCommandFailed`) | A docker call failed for at least one service (`error` status: daemon down, command not found, etc.) and no drift was found |
| `12` (`MountDrift`) | At least one running service has a bind-mount source different from the worktree the stack is on |
| `13` (`MountCheckMismatch`) | Only with `--require-current`: you are not in the worktree the stack is on, **or** the worktree the stack is on couldn't be resolved at all (env var unset, or the worktree manager errored), **or** any service is unverified (`not_running`, `no_mount`) and nothing more specific applies. The guard fails closed rather than passing on an unknown state. Takes priority over `MountDrift` and `6` if both conditions hold. |

Priority when several apply: `13` (here-vs-stack mismatch or unresolved, `--require-current` only), then `12`, then `6`, then `13` (unverified, `--require-current` only).

When drift is detected, the output names each affected service and points at `grove up` as the remediation.

**`--require-current`**

Pre-test-guard use case: "am I in the worktree the stack actually serves?" Requires `--check-mount`; passing it alone is an error (exit `4`, `InvalidInput`). When the here-vs-stack note above would print, `--require-current` turns that into exit `13` (`MountCheckMismatch`) instead of leaving the process at exit `0`. It fails closed the same way when the stack's worktree can't be resolved at all — see "Stack not on any worktree" above.

**Output (Default):**
```
Worktree: testing
Project:  grove
Branch:   testing
Path:     ~/projects/grove-testing
Commit:   abc1234 (2 hours ago) Fix authentication bug
Status:   clean
Tmux:     attached (grove-testing)
Docker:   running (3 containers)
```

**Output (Dirty):**
```
Worktree: testing
Project:  grove
Branch:   testing
Path:     ~/projects/grove-testing
Commit:   abc1234 (2 hours ago) Fix authentication bug
Status:   dirty
          M  src/auth.go
          ?? src/new_file.go
Tmux:     attached (grove-testing)
Docker:   stopped
```

**Output (--quiet):**
```
testing
```

**Output (--json):**
```json
{
  "name": "testing",
  "full_name": "grove-testing",
  "project": "grove",
  "branch": "testing",
  "path": "~/projects/grove-testing",
  "commit": {
    "hash": "abc1234def5678",
    "short_hash": "abc1234",
    "message": "Fix authentication bug",
    "age": "2 hours ago"
  },
  "status": "dirty",
  "changes": ["M  src/auth.go", "?? src/new_file.go"],
  "session": {
    "session": "grove-testing",
    "status": "attached"
  },
  "docker": {
    "status": "running",
    "containers": 3
  }
}
```

**Output (Not in a worktree):**
```
Not in a grove-managed worktree

Current directory: ~/Downloads

To see available worktrees: grove ls
To create a new worktree: grove new <name>
```
**Exit code: 1**

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| In main project directory | Show main worktree info |
| In subdirectory of worktree | Detect parent worktree |
| Not in any git repo | Error with helpful message |
| In non-grove worktree | Show info but note "not managed by grove" |

**Exit Codes:**
- 0: Success (in a worktree)
- 1: Not in a worktree
- 4: Invalid input (`--require-current` without `--check-mount`)
- 6, 12, 13: Only with `--check-mount` (see the table above)
- 10: Not a grove project

---

### grove context

**Purpose:** Print full worktree context details — like the TUI sidebar, but for CLI/scripting use.

**Usage:**
```
grove context [flags]

Flags:
  -j, --json     Output as JSON
```

**Behavior:**

1. Require grove project context (exits non-zero if not in a grove project)
2. Determine the current worktree from `$PWD`
3. Gather: branch, HEAD commit, remote tracking/sync, working-tree status, stash count, recent commits
4. Display in a human-readable format or emit structured JSON

**Output (Default):**
```
my-feature (feat/my-feature)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Path:       ~/projects/myapp-my-feature
Branch:     feat/my-feature
Tracking:   origin/feat/my-feature  ↑2 ↓0
Commit:     abc1234 Add authentication middleware
Status:     ✓ clean
Recent:
  abc1234 Add authentication middleware
  def5678 Scaffold user model
  ghi9012 Initial commit
```

**Output (Dirty):**
```
my-feature (feat/my-feature)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Path:       ~/projects/myapp-my-feature
Branch:     feat/my-feature
Tracking:   origin/feat/my-feature  ↑1 ↓3
Commit:     abc1234 Add authentication middleware
Status:     ● dirty
            M  internal/auth/handler.go
            ?? internal/auth/token.go
Stash:      2
Recent:
  abc1234 Add authentication middleware
  def5678 Scaffold user model
  ghi9012 Initial commit
```

**Output (--json):**
```json
{
  "name": "my-feature",
  "path": "/home/user/projects/myapp-my-feature",
  "branch": "feat/my-feature",
  "commit": {
    "sha": "abc1234",
    "message": "Add authentication middleware"
  },
  "tracking_branch": "origin/feat/my-feature",
  "has_remote": true,
  "status": "clean",
  "ahead": 2,
  "behind": 0,
  "stash_count": 0,
  "recent_commits": [
    {"sha": "abc1234", "message": "Add authentication middleware"},
    {"sha": "def5678", "message": "Scaffold user model"},
    {"sha": "ghi9012", "message": "Initial commit"}
  ]
}
```

**JSON Field Reference:**

| Field | Type | Notes |
|-------|------|-------|
| `name` | string | Short display name (without project prefix) |
| `path` | string | Absolute path to the worktree |
| `branch` | string | Current branch; `"(detached HEAD at <sha>)"` when detached |
| `commit.sha` | string | 7-char short hash of HEAD |
| `commit.message` | string | Subject line of HEAD commit |
| `tracking_branch` | string | Remote tracking ref (field omitted when not set) |
| `has_remote` | bool | `true` when a remote tracking branch is configured; `ahead`/`behind` are meaningful only when `true` |
| `status` | string | `"clean"` or `"dirty"` |
| `changes` | []string | Modified files from `git status --porcelain` (field omitted when clean) |
| `ahead` | int | Commits ahead of remote (always present; interpret only when `has_remote: true`) |
| `behind` | int | Commits behind remote (always present; interpret only when `has_remote: true`) |
| `stash_count` | int | Number of stashes |
| `recent_commits` | []object | Last 5 commits, each `{sha, message}` |

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| No remote tracking branch | Omit `Tracking:` line in human output; omit `tracking_branch` key in JSON; emit `has_remote: false` |
| Detached HEAD | Branch shows `(detached HEAD at <sha>)` |
| Dirty worktree | Shows modified files (up to 5 shown; remainder counted) |
| No stashes | `Stash:` line omitted in human output; `stash_count: 0` in JSON |
| No commits yet | Recent commits section omitted |
| Not in grove project | Exit 10 with "not a grove project" error |
| In a grove project but cwd is not a registered worktree | Exit 1 with "not in a grove worktree" error |

**Exit Codes:**
- 0: Success
- 1: In a grove project but the current directory is not a registered worktree
- 10: Not in any grove project (no `.grove/` directory found)

---

### grove last

**Purpose:** Move to the previously active worktree (like `cd -`). Same rule as `grove to`: it moves you only, and `--up` also brings the stack.

**Usage:**
```
grove last [flags]

Flags:
  -j, --json   Output as JSON with a switch_to field
  -u, --up     Also bring the stack to the worktree you move to (forces container_switch = "auto")
      --here      Stay in the shell or pane you are in: change directory only, no session
      --no-hooks  Skip hooks and the dirty check for this run. Cannot combine with --up
      --peek      Look without side effects: short for --here --no-hooks. Cannot combine with --up
```

**Behavior:**

1. Read last worktree from `.grove/state.json` (`State.LastWorktree` field).
2. If empty, fall back to the legacy global session file (`~/.config/grove/last_session`)
   as a *hint only* — it is cross-project, so the resolved name is validated against this
   project's worktrees before use.
3. If a worktree is resolved: equivalent to `grove to <last>`, including the Stack line, the `--up` flag, the [placement](#placement) flags, and the `container_switch` gate.
4. If nothing is recorded, or the legacy hint doesn't resolve to a worktree in this project:
   graceful no-op — print a hint and exit 0 (running `grove last` before any in-project switch
   is not an error, and it must never chase another project's session).
5. If a worktree recorded in this project's state no longer exists: error (exit 1).

**State File Format:**
```json
// .grove/state.json (last_worktree field)
{
  "last_worktree": "testing"
}
```

**Output (Success):**
```
✓ Switched to 'testing' (previous worktree)
```

**Output (No previous — exit 0):**
```
No previous worktree in this project yet — switch with 'grove to <name>' first.
```
With `--json`:
```json
{
  "switch_to": "",
  "message": "No previous worktree in this project yet — switch with 'grove to <name>' first."
}
```

**Output (Previous recorded in state but no longer exists):**
```
✗ last worktree 'old-feature' not found
```
**Exit code: 1**

**Behavior Notes:**
- "Last" is tracked per-project
- Switching updates "last" to where you came FROM
- `grove last` twice in a row toggles between two worktrees
- Creating a new worktree and auto-switching updates "last"

**Exit Codes:**
- 0: Success — including the graceful "no previous worktree yet" no-op (behavior note 4 above; the JSON form carries an empty `switch_to`)
- 1: The recorded previous worktree no longer exists
- 10: Not a grove project

---

### grove join

**Purpose:** Attach to (or create) a worktree's session without changing the shell's current directory.

**Aliases:** `attach`, `a`, `j`

**Usage:**
```
grove join [name] [flags]

Arguments:
  name    Worktree to join (default: current worktree)

Flags:
  -j, --json    Output as JSON
```

**Behavior:**

1. If `name` is given: find that worktree; else use the current worktree
2. If tmux mode is `off` in config: error
3. If tmux is not installed: error
4. If session does not exist: create it at the worktree path
5. Attach:
   - Inside tmux: `switch-client` to the session
   - Outside tmux with shell integration (`GROVE_SHELL=1`): emit `tmux-attach:{session}` directive
   - Outside tmux without shell integration: `tmux attach-session -t {session}` (blocks terminal)

Does **not** emit a `cd:` directive. Use `grove to` if you want a directory change.

**Output (JSON, `--json`):**
```json
{
  "name": "testing",
  "session": "grove-testing",
  "path": "/path/to/grove-testing",
  "created": false
}
```

**Exit Codes:**
- 0: Success
- 1: Worktree not found, no multiplexer available, or sessions turned off
- 10: Not a grove project

---

### grove which

**Purpose:** Show where you are and the state of the stack: a quick operational context check.

**Usage:**
```
grove which [flags]
Alias: status

Flags:
  -j, --json    Output as JSON
```

**Behavior:**

1. Find the current worktree (same as `grove here`)
2. Query Docker service status via `CurrentServiceInfo()`:
   - **Local mode**: Check for compose file and running containers in the worktree directory
   - **External mode**: A worktree that owns an agent slot (when `[plugins.docker.external.agent]` is enabled) reports its agent stack. Any other worktree reports the shared stack: read the env file to find the worktree the stack is **on**, then probe Docker once.
     - The env file says where grove put the stack, not what the container has mounted. When the state is running, degraded, or unknown, a hint line points to `grove here --check-mount` for the real mount. It is omitted when nothing runs or the stack is on no worktree.
   - **Local mode**: a Docker probe that errors or times out also prints "state unknown (docker did not answer)", not "not running".
     - Run state is judged on the configured `services` only (all services when none are listed). Shared infrastructure does not make the stack "running", and an unrelated failing container does not make it "not running". `non_blocking_services` are still honored.
     - A Docker probe that times out or errors prints "state unknown". It is never reported as "not running".
     - With the env var unset, the output says "not on any worktree".
   - **No Docker**: The Stack line is omitted
3. Display worktree name, branch, and the stack state. Names are short display names, the same as the Worktree line.

**Output (formatted, stack on the worktree you are in, running):**
```
Worktree:  testing
Branch:    feat/testing
Stack:     ● running, on testing
           This is the env file setting. Run 'grove here --check-mount' to see what the containers have mounted.
```

**Output (formatted, stack on a different worktree):**
```
Stack:     ⚠ running, on feature-auth (not here)
```

**Other `Stack:` values:**
```
Stack:     ○ not running, on testing
Stack:     ⚠ degraded (app failed), on testing
Stack:     ⚠ state unknown (docker did not answer), on testing
Stack:     ⚠ not on any worktree
Stack:     ● agent stack #2
```

**Output (JSON, `--json`):**
```json
{
  "worktree": "testing",
  "branch": "feat/testing",
  "path": "/path/to/grove-testing",
  "services": {
    "state": "running",
    "stack_on": "testing",
    "matches_current": true
  }
}
```

`state` is one of `running`, `stopped`, `degraded`, `unknown`, `agent`, `not_configured`. `stack_on` appears for the shared stack when it is on a worktree. `slot` appears for an agent stack. These replace the earlier `running_for` field.

When no Docker is configured, the `services` field is `null`/omitted.

`grove ls` and the TUI use the same verdict, so they cannot disagree with `grove which`.

**Exit Codes:**
- 0: Success
- 1: Not in a grove worktree
- 10: Not a grove project

---

## Docker Commands

**Note:** Docker commands are provided by the Docker plugin.

### grove up

**Purpose:** Bring the stack to the worktree you are in, and start it.

Two things can move: you, and the stack. `grove to` moves you. `grove up` brings the stack here. `grove to <name> --up` does both. In shared external mode `grove up` writes `env_var` to the env file, then starts the services.

**Usage:**
```
grove up [flags]

Flags:
  -d, --detach    Run in background (default: true)
      --isolated  Start a separate Compose stack (isolation depends on template)
                  (for parallel agents; a slot is allocated automatically)
```

**Behavior:**

1. Find docker-compose.yml in worktree
2. Run `docker compose up` with worktree-specific project name
3. Use port allocation from .envrc

**Output:**
```
→ Bringing the stack up...
✓ Stack is up
```

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| No docker-compose.yml | Error: "No docker-compose.yml found" |
| Docker not running | Error: "Docker daemon not running" |
| Port conflict | Error with suggestion to check port allocation |
| Already running | The stack is brought up again (compose leaves running services as they are) |

---

### Checkout-owned isolated lifecycle

The [verified runtime operations](VERIFIED_RUNTIME_OPERATIONS.md) inventory also
defines logs/restart, switch hooks, auto-up, managed removal, and unsupported paths.

With agent stacks configured, CLI `up` and `down` inspect runtime mounts and
canonical checkout reservations instead of relying on `GROVE_AGENT_MODE`,
`AGENT_SLOT`, or `COMPOSE_PROJECT_NAME`.

- First allocation still requires `up --isolated` (or existing explicit agent-mode
  intent). Plain `up` with no isolated evidence retains shared-mode behavior.
- An existing reservation/runtime or remembered isolated intent makes plain `up`
  resume isolated mode. A running unchanged stack is left running.
- `down` targets only the verified checkout-owned project. With agent stacks
  configured and no verified isolated ownership, it refuses shared fallback.
- Successful teardown frees the numbered slot but retains isolated intent.
  Repeated `down` is a no-op; subsequent plain `up` allocates an isolated slot.
- A missing runtime with a canonical reservation can be cleaned up or restarted.
  Missing/legacy reservations require unique observed bind-mount evidence before
  adoption. Corrupt ledgers, conflicting paths, unknown Docker state, conflicting
  occupancy, or multiple runtimes stop the operation.
- Startup automatically enrolls legacy records in the current ledger only when
  canonical Git worktree membership and unique runtime mounts, service labels,
  expected Compose namespace, and stack directory establish ownership. Running
  and stopped containers qualify; enrollment never starts/stops those stacks.
  Inconsistent or missing evidence blocks startup with a slot-specific diagnostic.
- Failed startup, teardown, or post-teardown verification retains the reservation
  for retry. Foreign ownership conflicts require reconciliation, not a blind retry.

Canonical `checkout_path` is optional metadata on active `.slots.json` records.
Remembered intent lives in the adjacent `.slots.json.intents` sidecar; keep both
machine-local and out of version control. Slot zero is never written to the active
ledger, preserving its positive-slot format for older binaries. Intent persists
until explicitly reconciled; automatic intent cleanup after worktree removal is
outside this increment.

Only CLI `up`/`down` use this ownership gate; removal hooks, switching, logs, and
restart retain their existing routing. CLI transactions now serialize across projects
under one user home and retain durable shared claims. See
[local lifecycle coordination](LIFECYCLE_COORDINATION.md) for pool configuration,
lock ordering, interruption behavior, adoption, and limits. There is no lifetime
lock; template edits and concurrent external mutation still require care.
Database, network, and volume isolation depend on the template, not `--isolated`.

### grove down

**Purpose:** Stop the stack: this worktree's own stack (local mode), the one shared stack (external mode without agent stacks), or a worktree's verified isolated stack (external mode with agent stacks enabled).

**Usage:**
```
grove down [worktree]

Arguments:
  worktree    Optional worktree name (short or full) to stop and release its
              isolated slot from any checkout (defaults to current worktree).
              Restricted to external mode with enabled agent stacks; refused
              in local mode or shared external mode before any Docker mutation.
```

**Local mode:** Stops the current worktree's compose stack (`grove down` without arguments). Passing `[worktree]` is refused before any Docker mutation.

**External mode without enabled agent stacks:** There is one shared stack, so `grove down` (without arguments) stops its configured services whichever worktree it is on. Passing `[worktree]` is refused before any Docker mutation because named teardown is restricted to isolated slots. For no-argument `grove down`, grove never stops the shared stack silently when it is on a different worktree than here; it prints this before stopping:
```
Stopping the stack. It is on 'main', not here.
```
With the env var unset, or the stack on here, no notice is printed.

**External mode with enabled agent stacks:** Checkout-owned lifecycle rules apply. Teardown requires verified checkout ownership and never falls through to stopping the shared stack. Passing `[worktree]` resolves that worktree and stops and releases its isolated slot from any checkout. When a canonical reservation has zero containers (`containers: 0`), `grove down [worktree]` releases the stale slot reservation while retaining stopped intent. A legacy reservation without a verified checkout path and with zero containers is refused; inspect it with `grove reconcile --json`. Repeated teardown is a no-op.

**Output:**
```
→ Stopping the stack...
✓ Stack stopped
```

---

### grove logs

**Purpose:** Tail the stack's logs.

**Usage:**
```
grove logs [service] [flags]

Arguments:
  service    Service to show logs for (default: all)

Flags:
  -f, --follow    Follow log output (default: true; pass -f=false to disable)
```

**Behavior:**

With agent stacks enabled, inspect canonical checkout ownership and read logs
using verified running or stopped container IDs. Following requires one selected
service when multiple services are configured. Unknown ownership fails without
shared fallback. Other projects retain Compose logs behavior. See
[verified runtime operations](VERIFIED_RUNTIME_OPERATIONS.md).

---

### grove kick

With agent stacks enabled, all selected services must have verified running
container IDs. Restart holds lifecycle coordination and never uses shared fallback.

**Purpose:** Restart the stack's services. Aliases: `restart`, `k`.

**Usage:**
```
grove kick [services...] [flags]

Arguments:
  services    Services to restart (default: all)
```

---

### grove reconcile

Unreleased metadata-only reconciliation for coordinated external agent stacks.
`grove reconcile --json` produces a read-only versioned plan from the caller's
canonical project, with plan/result schema 2 and evidence model 2. Old plans must
be regenerated; pending recovery requires its original compatible artifact. `grove reconcile --json --apply <private-plan> --select <ids>`
revalidates and applies selected metadata actions under lifecycle coordination.
`--select proven` only retires provably orphaned zero-slot intents; reservations
and historical holds require individual action IDs. Errors use structured JSON
stderr and nonzero exit status. Containers, volumes, hooks and shared env remain
untouched. Explicit application upgrades the shared registry to version 2.
See [reconciliation contract and recovery](RUNTIME_RECONCILIATION.md) before use.

### grove resolve

**Purpose:** Read-only checkout-to-container resolution for a fresh process.

```bash
grove resolve --json --service app
```

Output is always JSON (the `--json` flag is accepted for consistency):

```json
{
  "schema_version": 1,
  "checkout": {"path": "/workspace/sample"},
  "state": "running",
  "runtime": {
    "container_id": "full-container-id",
    "compose_project": "sample-agent-1",
    "service": "app",
    "mount_source": "/workspace/sample",
    "container_path": "/app"
  }
}
```

The checkout is the canonical Git worktree root, including from subdirectories,
symlinks, and linked worktrees. Configuration is read from Grove's canonical
configuration location; no state/slot ledger, shell exports, hooks, migrations,
logging, update checks, or Compose startup is used. `AGENT_SLOT` and
`COMPOSE_PROJECT_NAME` do not determine identity.

All containers labeled with the requested Compose service are inspected, including
stopped containers. A candidate must have a Compose project label and an exact
bind mount of the canonical checkout root to the configured destination:
`external.mount_dests.<service>`, then `external.mount_dest`, then `/app`.
Arbitrary subdirectory mounts, volumes, and mounts of another checkout do not match.
The first Compose template's directory does not constrain discovery: actual mount
identity is authoritative, including for shared and isolated stacks.

| State | Meaning |
|-------|---------|
| `running` | One verified candidate, running and neither paused nor restarting |
| `stopped` | One verified candidate in created/exited state |
| `missing` | No matching container |
| `ambiguous` | Multiple matching containers; none selected, even if only one is running |
| `unknown` | Identity/state cannot be verified (for example, an inaccessible bind source or a transitional state) |

Only `running` and `stopped` carry a `runtime` object; all other states carry
`runtime: null`. Known states exit 0. Docker query/inspect failures (including a
container disappearing during inspection) exit 6; invalid configuration/input exits
4; Git lookup failures exit 3; no Grove project exits 10. Errors are structured
JSON on stderr with `error`, `code`, and `message`; stdout is empty.

This is a snapshot, not a lifetime lock or readiness guarantee. Consumers must
execute only on `state == "running"`, using the returned container ID rather than
re-resolving a mutable project name. Only local Docker socket endpoints are supported; remote endpoints are rejected
because path strings cannot establish identity across hosts.

### grove ps

**Purpose:** Show active Docker stacks.

**Aliases:** `agent-status` (backward compatibility)

**Usage:**
```
grove ps [flags]

Flags:
  -j, --json    Output as JSON (includes compose project names)
```

**Behavior:**

1. Read stack state from the local slot manager
2. Reconcile against ground-truth container occupancy for the shared compose stack (via
   `com.docker.compose.project.working_dir`, including stopped containers) — this project's own
   `.slots.json` only knows what *it* allocated, so a slot another grove project's stack holds at
   the same stack wouldn't otherwise be visible. Match the external root or the first template's
   directory (relative templates resolve against the external root); overlays and unrelated
   directories do not extend discovery. Unknown Docker occupancy or multiple compose projects
   claiming one slot is an error. Isolated startup uses the same rules and refuses allocation
   when occupancy cannot be established.
3. Display results with `#N` reference IDs and URLs; slots held by a different grove project are
   shown as `held by <compose-project>` instead of being attributed to a worktree here. Occupancy
   includes stopped containers (a pinned `container_name` still conflicts even when exited), so a
   foreign slot whose containers have all exited is shown as `held by <compose-project> (stopped)`
   and recommends running coordinated `grove down` from the checkout that owns that compose project.
   For this project's non-running slots, human output distinguishes stopped existing-container stacks
   (`(stopped)`), canonical zero-container stale reservations (`(no containers; stale reservation)`),
   and legacy zero-container reservations without verified checkout identity
   (`(no containers; unverified legacy reservation)`). `grove down <worktree>` is suggested only for
   stopped stacks and canonical stale reservations; unverified legacy reservations point to
   `grove reconcile --json`.

**Output (Default):**
```
STACKS (2/5)

  #1  feature-x      http://localhost:3101
  #2  bugfix-y       http://localhost:3102
```

**Output (slot held by a different grove project sharing the same stack):**
```
STACKS (1/5)

  #1  held by otherapp-agent-1
```

**Output (slot held by a different grove project, but its containers have all exited):**
```
STACKS (1/5)

  #1  held by otherapp-agent-1 (stopped)
```

**Output (No active stacks):**
```
ℹ No active stacks
```

**Output (Not configured):**
```
Stacks not configured for this project

To enable, add to .grove/config.toml:

  [plugins.docker.external.agent]
  enabled = true
  services = ["app"]
  template_path = "agent-stacks/template.yml"
```

**Output (--json):**
```json
[
  {
    "slot": 1,
    "worktree": "feature-x",
    "compose_project": "myapp-agent-1",
    "url": "http://localhost:3101",
    "running": true,
    "containers": 2
  },
  {
    "slot": 2,
    "compose_project": "otherapp-agent-2",
    "foreign": true,
    "running": false,
    "containers": 1
  },
  {
    "slot": 3,
    "worktree": "feature-stale",
    "compose_project": "myapp-agent-3",
    "url": "http://localhost:3103",
    "running": false,
    "containers": 0
  },
  {
    "slot": 4,
    "foreign": true,
    "held": true,
    "running": false,
    "containers": 0
  }
]
```
`worktree` and `url` are omitted for slots marked `foreign: true` (slots held by a different grove
project or set aside by a reconciliation hold) — grove has no local worktree ownership to attribute
them to. `held` is an optional boolean (`true` when the slot is set aside by a reconciliation hold;
omitted when `false`). An empty reconciliation hold (`foreign: true`, `held: true`, `containers: 0`)
also omits `compose_project` because no containers remain for it. `running` reflects whether the
holding compose project has at least one running container right now; `containers` is a non-optional
integer count of Docker containers currently present for the slot's compose project (`0` when no
containers exist for a local reservation or empty reconciliation hold, `>= 1` when running or
stopped containers exist).
`running: false` with `containers > 0` means stopped/exited containers still occupy the slot
(a pinned `container_name` conflicts either way). For local non-foreign slots (`foreign` omitted),
`running: false` with `containers: 0` means a local reservation has no containers: canonical
reservations can be released with `grove down <worktree>`, whereas legacy reservations without a
verified checkout path are refused by `grove down` and must be inspected with
`grove reconcile --json`. Reconciliation holds (`held: true`) cannot be retired by `grove down`;
inspect and retire them via `grove reconcile --json` (after separately removing any remaining
containers from their owning checkout).

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Stacks not configured | Human output: help text, exit 0. JSON: error object on stderr, exit 6 |
| Docker query fails or duplicate owners claim one slot | Nonzero exit; JSON error object on stderr with code/exit 6, no success array |
| No active stacks | Info message |
| Own slot with stopped containers (`running: false`, `containers > 0`) | Shown as `(stopped)`; release with `grove down <worktree>` |
| Own canonical reservation with no containers (`running: false`, `containers: 0`) | Shown as `(no containers; stale reservation)`; release with `grove down <worktree>` |
| Own legacy reservation without checkout path and no containers (`running: false`, `containers: 0`) | Shown as `(no containers; unverified legacy reservation)`; `grove down` refuses; inspect with `grove reconcile --json` |
| Slot held by a different grove project's stack at the same `external.path` | Shown as `held by <compose-project>`, not attributed to a worktree here |
| Slot held by a different grove project's stack, but its containers have all exited | Shown as `held by <compose-project> (stopped)`; still excluded from allocation; release via coordinated `grove down` from the owning checkout |
| Reconciliation hold with no remaining containers (`foreign: true`, `held: true`, `containers: 0`) | Shown as `reconciliation hold (no containers)` (omits `worktree`, `url`, and `compose_project` in JSON); retire via `grove reconcile --json` |
| Reconciliation hold with stopped containers (`foreign: true`, `held: true`, `running: false`, `containers > 0`) | Shown as `held by <compose-project> (stopped; reconciliation hold)`; `grove down` does not retire the hold — remove containers from the owning checkout, then retire the hold via `grove reconcile --json` |
| Reconciliation hold with running containers (`foreign: true`, `held: true`, `running: true`, `containers > 0`) | Shown as `held by <compose-project> (reconciliation hold)`; still excluded from allocation until containers are stopped and the hold is retired via `grove reconcile --json` |

With `--json` and no agent stacks (none active, or not configured), stdout is `[]` and the exit code is 0.

**Exit Codes:**
- 0: Success, including "no stacks" and "not configured"
- 6: The stacks could not be listed (`ExternalCommandFailed`)
- 10: Not a grove project

---

## Worktree Flow Commands

### grove fork

**Purpose:** Fork the current worktree into a new one, branching from the current HEAD.

**Aliases:** `split`, `fo`

**Usage:**
```
grove fork [name] [flags]

Arguments:
  name    Name for the new forked worktree (asked for when left out in a terminal; required otherwise)

Flags:
      --branch-name <name>    Override the generated branch name
      --move-wip              Move uncommitted changes to fork (current becomes clean)
      --copy-wip              Copy uncommitted changes to both worktrees
      --no-wip                Fork starts clean (leave changes in current)
  -n, --no-switch             Stay where you are after the worktree is created
  -u, --up                    Also bring the stack to the worktree
      --no-docker             Do not bring the stack, even with auto_up
      --here                  Stay in the shell or pane you are in: change directory only, no session
  -j, --json                  Output as JSON with switch_to field
```

`--up` and `--no-docker` work as on `grove new`: the same flags, through the same code. `grove fork` honors `auto_up = true` the same way.

`--here` sets the [placement](#placement) for this run. No session is created for the fork.

**Behavior:**

1. **Determine branch name:**
   - Default: `{current-branch}-{name}`
   - If `--branch-name` specified: use that name
   - Error if branch already exists

2. **Handle uncommitted changes (WIP):**
   - If WIP exists and no WIP flag provided: prompt user (interactive only)
   - `--move-wip`: capture patch, reset current, apply patch to fork
   - `--copy-wip`: capture patch, apply to fork without touching current
   - `--no-wip`: fork starts from clean HEAD
   - Non-interactive mode without WIP flag: error

3. **Create worktree** from current HEAD (or mirror ref for environment worktrees)

4. **Register in state** with parent worktree tracked

5. **Fire `post-create` hook**. In external Docker mode this never moves the stack: the env file is not written. After `grove fork`, the stack stays on the worktree it was on. Use `grove fork <name> --up`, run `grove up` in the new worktree, or set `auto_up = true`.

6. **Bring the stack up** with `--up` or `auto_up = true`, unless `--no-docker`.

7. **Create the session** with session name `{project}-{name}`

8. **Switch to fork** (unless `--no-switch`):
   - Update last_worktree before switching
   - Output `cd:` directive if shell integration present

**WIP Prompt (interactive):**
```
⚠ Uncommitted changes detected (3 files):
  M  src/auth.go
  ?? src/new_file.go
  M  src/user.go

How do you want to handle them?
  1. Move to fork (fork starts with changes, current becomes clean)
  2. Copy to fork (both have changes)
  3. Leave in current (fork starts clean)
  4. Cancel

Choice [1-4]:
```

**Output (Success):**
```
✓ Created worktree 'hotfix' with branch 'main-hotfix'
✓ Moved uncommitted changes to fork
✓ Created tmux session 'grove-hotfix'
cd:~/projects/grove-hotfix
```

**Output (--json):**
```json
{
  "name": "hotfix",
  "branch": "main-hotfix",
  "path": "~/projects/grove-hotfix",
  "parent": "main",
  "created": true,
  "provisioned": true,
  "file_setup": {"copied": [], "linked": [], "failed": []},
  "switch_to": "~/projects/grove-hotfix"
}
```

`grove fork` reports files that were not copied or linked the same way as `grove new`: the worktree is kept, stderr shows `Not copied:` lines and the remedy, `provisioned` is `false`, and the exit code is 14. A config that fails to load stops the fork before any worktree is created.

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Branch name already exists | Error: "branch 'X' already exists" (exit ResourceExists) |
| Non-interactive with WIP | Error: "uncommitted changes detected; use --move-wip, --copy-wip, or --no-wip" |
| Environment worktree as parent | Forks from mirror branch HEAD, not current HEAD |
| `--move-wip` + `--copy-wip` | Error: flags are mutually exclusive |
| `--no-switch` | Print "To switch to the new worktree: grove to <name>" |

**Exit Codes:**
- 0: Success
- 1: Other error (invalid name, uncommitted changes with no WIP flag in non-interactive mode)
- 2: Branch already exists
- 3: Git operation failed
- 5: User canceled (WIP prompt)
- 10: Not a grove project
- 14: Fork created, but a configured file was not copied or linked

---

### grove sync

**Purpose:** Sync environment worktrees with their remote tracking branches (mirrors).

**Usage:**
```
grove sync [name] [flags]

Arguments:
  name    Environment worktree to sync (default: current worktree)

Flags:
      --all    Sync all environment worktrees
  -j, --json   Output as JSON
```

**Behavior:**

1. **Determine targets:**
   - If `--all`: sync all worktrees marked as environment worktrees in state
   - If `<name>` given: sync that specific worktree
   - If neither: sync current worktree (must be an environment worktree)

2. **For each target:**
   - Verify it is an environment worktree with a mirror configured
   - Capture current HEAD commit
   - Run `git fetch --prune`
   - Run `git merge --ff-only <mirror>` (fast-forward only — no merges)
   - Capture new HEAD commit
   - Count commits synced
   - Update `last_synced_at` in state

3. **Output results** (or skip if --json)

**Output (Up to date):**
```
✓ 'production' is up to date with origin/main
```

**Output (Updated):**
```
✓ Synced 'production' (origin/main) - 3 new commit(s)
```

**Output (--json):**
```json
{
  "synced": [
    {
      "name": "production",
      "mirror": "origin/main",
      "old_commit": "abc1234",
      "new_commit": "def5678",
      "commits_ahead": 3
    }
  ],
  "skipped": []
}
```

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Current worktree is not an environment worktree | Error with suggestion to use `grove sync <name>` or `--all` |
| Named worktree is not an environment worktree | Error: "not an environment worktree" |
| Worktree has local commits (fast-forward fails) | Skip with warning: "fast-forward failed (may have local changes)" |
| Fetch fails (network error) | Skip with warning, continue with other targets |
| No environment worktrees with `--all` | Message: "No environment worktrees found." |

A fetch or fast-forward that fails is reported as skipped. It does not change the exit code.

With `--json`, the result document is printed on stdout even on a non-zero exit, and the JSON error object is printed on stderr.

**Exit Codes:**
- 0: Success, including targets skipped because git failed
- 1: Named worktree not found (`ResourceNotFound`)
- 8: Not an environment worktree (`ConstraintViolated`)
- 10: Not a grove project

---

### grove diff

**Purpose:** Diff the current worktree against another, showing commit and WIP differences. Aliases: `compare`, `d`.

**Usage:**
```
grove diff <name> [flags]

Arguments:
  name    Target worktree to diff against (required)

Flags:
      --stat        Show diffstat summary
      --committed   Show only committed differences (commits ahead)
      --wip         Show only uncommitted differences
  -j, --json        Output as JSON
```

**Behavior:**

1. Get current worktree and find target worktree by name
2. Determine what to show:
   - Default (no flags): show both commits and WIP
   - `--committed`: commits only
   - `--wip`: uncommitted changes only
   - `--stat`: also include diffstat
3. **Commits:** `git log {target-branch}..HEAD` — commits in current not in target
4. **WIP:** staged, unstaged, and untracked files in current worktree
5. **Stats:** `git diff --stat {target-branch}` for file/line counts

**Output (Default):**
```
Comparing main → testing
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

Commits ahead of testing (2):
  abc1234 feat: add user authentication (2 hours ago)
  def5678 fix: handle edge case in login (1 hour ago)

Uncommitted changes:
  Staged (1):
    + src/new_feature.go
  Unstaged (2):
    M src/auth.go
    M src/user.go
  Untracked (1):
    ? tmp/debug.log
```

**Output (No differences):**
```
Comparing main → feature
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
No differences found
```

**Output (--json):**
```json
{
  "current": "main",
  "target": "feature",
  "commits": [
    {
      "sha": "abc1234...",
      "message": "feat: add user authentication",
      "author": "Jane Dev",
      "age": "2 hours ago"
    }
  ],
  "wip": {
    "staged": ["src/new_feature.go"],
    "unstaged": ["src/auth.go"],
    "untracked": ["tmp/debug.log"]
  },
  "stats": null,
  "has_diff": true
}
```

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Target worktree not found | Error: "worktree 'X' not found" |
| `--committed` and `--wip` together | Error: flags are mutually exclusive |
| Diverged branches (no common ancestor) | Commits section may be empty with no error |

**Exit Codes:**
- 0: Success (differences found or not)
- 1: Worktree not found or error
- 10: Not a grove project

---

### grove graft

**Purpose:** Graft commits or uncommitted changes from another worktree to the current one. Aliases: `apply`, `g`.

**Usage:**
```
grove graft <name> [flags]

Arguments:
  name    Source worktree to graft changes from (required)

Flags:
      --commits         Apply only committed changes (cherry-pick)
      --wip             Apply only uncommitted changes (patch)
      --pick <sha,...>  Apply specific commit(s) by SHA
      --dry-run         Show what would be applied without making changes
  -j, --json            Output as JSON
```

**Behavior:**

1. **Validate target (current worktree):**
   - Check if target is immutable (configured in `.grove/config.toml` under `[protection]`)
   - Error if immutable

2. **Find source worktree** by name

3. **Determine what to apply:**
   - Default (no flags): apply both commits and WIP
   - `--commits`: cherry-pick commits since common ancestor
   - `--wip`: apply uncommitted changes as patch
   - `--pick <sha>`: cherry-pick specific commits by SHA (comma-separated)
   - `--pick` implies `--commits` only (no WIP)

4. **Apply commits:**
   - Find merge base between current and source branch
   - `git cherry-pick` each commit from source since merge base
   - On conflict: error with instructions to resolve or abort

5. **Apply WIP:**
   - Create patch from source's uncommitted changes
   - Apply with `git apply` to current worktree

**Output (Default):**
```
Applying changes from feature-auth → main
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

Commits to apply (2):
  abc1234 feat: add user authentication
  def5678 fix: handle edge case in login

Applying commits...
  ✓ abc1234
  ✓ def5678

Uncommitted changes to apply (1 files):
  M src/work-in-progress.go

✓ Uncommitted changes applied

✓ Changes applied successfully
```

**Output (--dry-run):**
```
Applying changes from feature-auth → main
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

Commits to apply (2):
  abc1234 feat: add user authentication
  def5678 fix: handle edge case in login

Uncommitted changes to apply (1 files):
  M src/work-in-progress.go

[Dry run - no changes were made]
```

**Output (Cherry-pick conflict):**
```
✗ Conflict applying abc1234

[git output]

To resolve:
  1. Fix conflicts in the affected files
  2. git add <resolved-files>
  3. git cherry-pick --continue

Or to abort:
  git cherry-pick --abort
```
**Exit code: 3** (`GitOperationFailed`)

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| Target is immutable | Error: "worktree 'X' is immutable and cannot receive changes" |
| Source not found | Error: "worktree 'X' not found" |
| No commits to apply | Message: "No commits to apply" |
| No WIP in source | Message: "No uncommitted changes to apply" |
| `--commits` and `--wip` together | Error: flags are mutually exclusive |
| Cherry-pick conflict | Error with instructions; exit 3 |

**Exit Codes:**
- 0: Success
- 1: Source worktree not found (`ResourceNotFound`)
- 3: Git operation failed (cherry-pick conflict, patch failure) (`GitOperationFailed`)
- 8: Target is immutable (`ConstraintViolated`)
- 10: Not a grove project

---

### grove test

**Purpose:** Run the configured test command in a worktree's directory.

**Usage:**
```
grove test <name> [args...] [flags]

Arguments:
  name      Name of worktree to run tests in (required)
  args...   Extra arguments appended to the configured test command
```

**Flags:**

- `--with-deps` — override `[test] include_deps` for this invocation, passing `docker compose run` *without* `--no-deps`. Use when your test command needs a `depends_on` service (e.g., a database) running first.
- `--bind <container-path>` — bind-mount the worktree at the given path inside the container. Overrides `[test] bind_mount`. The path must match the compose service's `WORKDIR`.

**Configuration:**

The test command is configured in `.grove/config.toml`:

```toml
[test]
command = "bin/rails test"

# Optional: run in a Docker service container
service = "app"

# Optional: skip docker compose dependency services (default: false → --no-deps is passed)
include_deps = false

# Optional: bind-mount the worktree at this container path
bind_mount = "/app"
```

See [Configuration Reference](CONFIGURATION_REFERENCE.md#test) for full field details.

**Behavior:**

1. Verify `[test] command` is configured — error if missing
2. Find target worktree by name
3. Resolve effective options from CLI flags layered over `[test]` config
4. Append extra `args` to the configured command
5. **Local mode** (no `service` configured):
   - Run command directly in the worktree directory via `sh -c`
   - stdout/stderr/stdin pass through
6. **Docker mode** (`service` configured):
   - Use Docker plugin's `Run()` to execute in an ephemeral container
   - By default passes `--no-deps` so a failing one-shot init service in the shared stack doesn't block tests; opt in with `--with-deps` or `[test] include_deps = true`
   - When `[test] bind_mount` (or `--bind`) is set, the worktree is bind-mounted at the given container path
   - When `compose run` fails because of a `service "X" didn't complete successfully` dependency error, grove rewrites the message to name the service and suggest `--with-deps` removal or an ephemeral container fallback
7. Exit with the same exit code as the test command

**Examples:**
```bash
# Run all tests in another worktree
grove test my-feature

# Run specific test file (appended to configured command)
grove test my-feature spec/models/user_spec.rb

# Run with glob (expanded in worktree context)
grove test my-feature 'spec/**/*_spec.rb'
```

**Output:**
Test output passes through directly (stdout/stderr passthrough). No grove-specific output is added.

**Error (no test command configured):**
```
no test command configured

Add a [test] section to .grove/config.toml:

  [test]
  command = "bin/rails test"
```

**Edge Cases:**

| Scenario | Behavior |
|----------|----------|
| No `[test] command` in config | Error with instructions to configure |
| Worktree not found | Error: "worktree 'X' not found" |
| Test command exits non-zero | grove exits with same exit code |
| Docker mode, docker unavailable | Docker plugin initialization error |

**Exit Codes:**
- 0: Tests pass
- N: Same exit code as the test command
- 1: Configuration or worktree not found error
- 10: Not a grove project

---

## Utility Commands

### grove capabilities

Unreleased offline preflight: `grove capabilities --json` declares compile-target
runtime contracts and embedded build provenance without Git, Docker, configuration,
registry, network, subprocess or write access. Always JSON, including `--help`;
no positional arguments. Invalid input returns structured JSON stderr/exit 4 and
empty stdout. `--check-update` and logging selectors have no side effects.

Schema version 1 includes `build` and `capabilities.resolve`, `.lifecycle`,
`.verified_entrypoints`, `.reconcile`. Unknown provenance is null. Supported
contracts do not establish readiness or authorize startup/migration. See the
[complete shape, consumer gate and minimum-build policy](RUNTIME_CAPABILITIES.md).

### grove identity

Unreleased read-only `grove identity --json` returns schema 1 canonical checkout
path, short name, main status and configured DNS label/prefix/suffix/domain.
Requires explicit `plugins.docker.external.agent.named_routing.base_domain`.
No positional arguments. Success is JSON stdout; invalid input or uncertain/
conflicting identity returns structured JSON stderr/exit 4 with empty stdout.
No Docker, locks, writes, hooks, logging, migrations or update checks. This is a
routing snapshot, not a reservation or execution identity. Main retains its base
domain; named isolated main is refused. See the [complete naming, environment,
collision and compatibility contract](CHECKOUT_NAMED_ROUTING.md).

### grove config

**Purpose:** Show or edit configuration.

**Usage:**
```
grove config [flags]

Flags:
  -e, --edit     Open config file in $EDITOR
  -g, --global   Use global config (~/.config/grove/config.toml) instead of project config
      --hooks    Work with hooks config (.grove/hooks.toml) instead of main config
```

Show mode prints a single `Config file:` path — the project config by default,
or the global config with `--global`. Combine `--hooks` with `-e` to edit
`.grove/hooks.toml`; `--hooks` alone prints its contents.

**Output (Default):**
```
Configuration
  Config file: ~/projects/grove/.grove/config.toml

General:
  projects_dir: ~/projects
  default_base_branch: main

[switch]:
  dirty_handling: warn

[naming]:
  pattern: {project}-{name}

[tmux]:
  mode: auto
  prefix:

[plugins.docker]:
  enabled: true
  auto_start: true
  auto_stop: false
```

---

### grove init

**Purpose:** Initialize the current git repository as a grove project. Creates a `.grove/` directory with `config.toml`, `state.json`, and (unless `--no-hooks`) `hooks.toml` generated from project-type detection.

**Usage:**
```
grove init [flags]

Flags:
      --with-testing   Also create a 'testing' worktree
      --with-scratch   Also create a 'scratch' worktree
      --full           Create testing, scratch, and hotfix worktrees
      --no-hooks       Skip hooks.toml generation
      --auto           Auto-generate hooks.toml from detection (default for non-TTY)
      --walkthrough    Step through detected items interactively
      --yes            Skip the preview/confirm prompt (CI mode)
```

**Behavior:**

1. Verify cwd is the root of a git repo (not a worktree). Refuse otherwise.
2. Create `.grove/` and write `config.toml` with the detected project name (priority: existing config → git remote origin → directory name).
3. Initialize state for the main worktree, stamping `created_at` and `last_accessed_at`.
4. Detect project type (Rails, Node, Go, Python, Docker — see `internal/detect/`).
5. Pick an init mode based on flags and TTY:
   - **`--auto`**: generate `hooks.toml` from detection. In a TTY, show a preview and ask for confirmation; `--yes` skips the prompt for CI/scripted use.
   - **`--walkthrough`**: step through detected hooks interactively, accepting or rejecting each.
   - **No flag, TTY**: prompt the user to pick `auto` or `walkthrough`.
   - **No flag, non-TTY**: defaults to `auto` (silent — no preview).
6. **Docker-aware routing:** when a `docker-compose.yml` is present alongside a Rails/Node/Python marker, install commands (`bundle install`, `npm install`, `pip install`) are auto-generated as `docker:compose` hooks instead of host commands. Service name inferred from the compose file (single service used as-is, or first non-infra service when multiple). Dockerfile-only projects (no compose file) keep host commands and emit a manual-setup note.
7. Optionally create starter worktrees with `--with-testing`, `--with-scratch`, or `--full`. After `grove init`, the stack stays on the worktree it was on. Run `grove up` in the new worktree or `grove to <name> --up`, or set `auto_up = true`.

**Mode selection precedence:**

| Condition | Mode |
|---|---|
| `--auto` (with or without `--yes`) | auto |
| `--walkthrough` | walkthrough |
| Interactive TTY, no flag | prompt user |
| Non-TTY, no flag | auto (silent) |

`--auto` and `--walkthrough` are mutually exclusive.

**Output (auto mode, TTY):**
```
✓ Created .grove/config.toml
✓ Detected project type: Node + Docker

Generated hooks.toml preview:
  [[hooks.post_create]]
  type = "copy"
  from = ".env.example"
  to = ".env"

  [[hooks.post_create]]
  type = "docker:compose"
  service = "app"
  command = "npm install"

Apply this configuration? [Y/n]: y
✓ Wrote .grove/hooks.toml
✓ Initialized grove project 'my-app'
```

**Notes:**
- Re-running `grove init` in an already-initialized project refuses with a pointer to `grove config --hooks -e` for editing.
- `grove init <shell>` (e.g. `grove init zsh`) is rejected with a hint to use `grove install <shell>` instead — that's the shell-integration command, distinct from project init.

---

### grove repair

**Purpose:** Repair corrupted worktree state.

**Usage:**
```
grove repair [flags]

Flags:
      --dry-run    Show what would be done
```

`grove repair` audits and repairs the whole project's state; it takes no
worktree-name argument. (For per-worktree copy/symlink repair, see
`grove doctor <name> --fix`.)

**Behavior:**

1. Check git worktree consistency
2. Verify directories exist
3. Verify tmux sessions match
4. Fix any discrepancies

**Output:**
```
Checking worktree 'testing'...
  ✓ Directory exists
  ✗ Tmux session missing → creating
  ✓ Git worktree valid
  
Repaired 1 issue.
```

---

### grove adopt

**Purpose:** Bootstrap a git worktree that grove doesn't know about. Equivalent to the post-`git worktree add` portion of `grove new` — records grove's git excludes, registers state, fires post-create hooks.

**Usage:**
```
grove adopt [path]

Arguments:
  path    Worktree to adopt (default: current directory)
```

**When to use:** A worktree was created with `git worktree add` directly instead of `grove new`. The directory exists, the branch exists, but grove never ran its bootstrap, so the worktree is missing from `grove ls` and downstream commands fail with state-related errors.

**Behavior:**

1. Resolve target (cwd or explicit path) to an absolute, symlink-resolved directory.
2. Read the current branch via `git rev-parse --abbrev-ref HEAD`. If the directory isn't a git worktree, abort with an actionable error.
3. Derive the short name by stripping the project prefix from the directory name (e.g., `grove-feature` → `feature`).
4. If the worktree is already registered with the same path, print an info message and exit successfully (idempotent).
5. Run the shared bootstrap: record grove's machine-local git excludes, register state, copy and link the configured `copy_files` / `symlink_files` / `symlink_dirs` entries, fire per-project and global post-create hooks. (Config needs no per-worktree files — every command resolves it from the main worktree via git's common dir.) After `grove adopt`, the stack stays on the worktree it was on. Run `grove up` in the adopted worktree or `grove to <name> --up`. `auto_up` does not apply to `grove adopt`.

A configured file that cannot be copied or linked is reported as in `grove new` (`Not copied:` lines, then the remedy) and the command exits 14. A config that fails to load stops `grove adopt` before it changes anything. `copy_files` entries overwrite a file already in the worktree.

**Drift detection:** Running any grove command from a drifted worktree prints a non-fatal warning suggesting `grove adopt`. When the config lists `copy_files`, `symlink_files`, or `symlink_dirs` entries that are missing from that worktree, the notice says how many and names them (up to five).
```
⚠ this worktree (feature) wasn't created by grove and isn't registered in state
⚠ 2 configured files are missing here: .env.local, node_modules
run 'grove adopt' to bootstrap it (registers state, copies configured files, records excludes, runs hooks)
```
 `grove doctor` also reports drift in its Tier-2 project checks.

**Output:**
```
↪ Bootstrapping worktree "feature" at /path/to/project-feature ...
✓ adopted "feature" (branch: feature)
  state registered, excludes recorded, post-create hooks fired
```

When already registered:
```
ℹ worktree "feature" is already registered (path: /path/to/project-feature)
```

---

### grove trim

**Purpose:** Trim worktrees that haven't been accessed recently. Aliases: `prune`, `clean`, `tm`.

**Usage:**
```
grove trim [flags]

Flags:
      --older-than N      Remove worktrees not accessed in N days (default: 30)
      --include-dirty     Include dirty worktrees (default: excluded)
      --dry-run           Show what would be cleaned without making changes
      --keep-branches     Do not delete associated branches
      --delete-branches   Delete associated branches without prompting
```

**Always excluded from cleanup:**
- Root/main worktree
- Current worktree
- Protected worktrees (configured in `config.toml`)
- Environment worktrees (created with `--mirror`)
- Dirty worktrees (unless `--include-dirty`)

**Behavior:**

1. List all worktrees; apply exclusion rules
2. Display eligible worktrees
3. If `--dry-run`: show list and exit (no changes)
4. **Always prompt** for confirmation (type `yes` to proceed — required even in non-interactive mode)
5. For each cleanable worktree:
   - Run `grove rm`-equivalent (removes worktree + state entry)
   - Kill the session if exists
6. After removal: prompt to delete associated branches
   - `--delete-branches`: delete without prompting
   - `--keep-branches`: skip branch deletion
   - Default: interactive prompt showing branch merge status

**Output:**
```
Found 2 worktree(s) eligible for cleanup:

  old-feature (feature/auth) - 45 days since last access [dirty]
  experiment (experiment) - 32 days since last access

This will permanently remove 2 worktree(s) and their sessions.
Type 'yes' to confirm: yes

  Removed 'old-feature'
  Removed 'experiment'

Cleanup complete: 2 removed, 0 failed

Associated branches:
  ⚠ feature/auth (2 unpushed commits)
  • experiment (merged, safe to delete)

Delete 2 associated branch(es)? [Y/n]: y
  Deleted branch 'feature/auth'
  Deleted branch 'experiment'
Deleted 2 branch(es)
```

**Output (Nothing eligible):**
```
No worktrees eligible for cleanup.

Excluded worktrees:
  main - root worktree
  testing - accessed 5 days ago (threshold: 30)
  production - environment worktree
```

**Exit Codes:**
- 0: Success, including nothing eligible and `--dry-run`
- 1: Error
- 5: User canceled (did not type `yes`)
- 10: Not a grove project

---

### grove doctor

**Purpose:** Diagnose common issues. Runs anywhere — does not require a grove project.

**Usage:**
```
grove doctor [worktree] [flags]

Arguments:
  worktree    Optional worktree name. Switches to per-worktree audit mode.

Flags:
      --all    Audit every registered worktree's provisioning entries
      --fix    Apply automatic fixes for detected issues
```

**Modes:**

- **Default (no arg, no `--all`):** Run system + project-level checks (Tier 1 and Tier 2 below).
- **Per-worktree (`grove doctor <name>` or `--all`):** Audit `copy_files` / `symlink_files` / `symlink_dirs` entries in the specified worktree(s) against the project config. Skips Tier 1/2.

**`--fix` flag:**
- In default mode: rewrites host install commands (e.g., `bundle install`, `npm install`, `pip install`) in `hooks.toml` to `docker:compose` hooks in place. The rewrite is idempotent — running it again when already converted is a no-op. This is a surgical text-based edit; user comments and unrelated keys are preserved.
- In per-worktree mode: restores `missing` entries by copying/symlinking from the main worktree, matching the action type configured (`copy_files` → copy, `symlink_*` → symlink). Entries the user has **overridden** (e.g. replaced a symlink with a regular file, or replaced a tracked copy with a symlink) are reported but left untouched.

**Per-worktree audit classifications:**

| Status | Meaning | `--fix` action |
|---|---|---|
| `ok` | Entry present and matches the configured type | none |
| `missing` | Entry not present in worktree, or a `copy_files` entry is an empty file while the main worktree's copy has content | restore from main worktree |
| `override` | Entry present but wrong type (user has customized) | none — leave alone |

**Two-tier design (default mode):**

- **Tier 1 (System checks):** Always run, regardless of project context. Checks grove binary resolution, shell integration version, git, tmux, GitHub CLI, Docker availability.
- **Tier 2 (Project checks):** Only run when inside a grove project. Checks config loading, config symlinks across worktrees, worktree registration (drift detection), Docker external mode, env file loaders, agent stacks.

Tier 1 checks for tmux, GitHub CLI, and Docker are informational — failures do not affect the overall pass/fail result. Git and grove binary are required.

**Output (outside a grove project):**
```
grove doctor
────────────

  ✓ Grove binary (/opt/homebrew/bin/grove)
  ✓ Shell integration (v2, current)
  ✓ Git (2.40.0)
  ✓ Tmux (tmux 3.3a)
  ✓ GitHub CLI (found)
  ✓ Docker available (found in PATH)
  ✓ Docker running (v24.0.0)

  ℹ Project: not in a grove project — skipping project checks

  ✓ All checks passed
```

**Output (inside a grove project):**
```
grove doctor
────────────

  ✓ Grove binary (/opt/homebrew/bin/grove)
  ✓ Shell integration (v2, current)
  ✓ Git (2.40.0)
  ✓ Tmux (tmux 3.3a)
  ✓ GitHub CLI (found)
  ✓ Docker available (found in PATH)
  ✓ Docker running (v24.0.0)

  ℹ Project: /path/to/project
  ✓ Config (loaded)
  ✓ Config symlinks (4 worktrees checked)
  ✓ Worktree registration (4 worktrees registered)
  ✓ External compose path (/path/to/orchestrator)
  ✓ Env file target (.env.local)

  ✓ All checks passed
```

When a worktree was created with `git worktree add` directly (bypassing `grove new`), the registration check fails:

```
  ✗ Worktree registration: 1 drifted worktree(s): grove-feature — run 'grove adopt' from each
```

**Failure summary:** every failed *required* check is repeated at the end of the run as a numbered action list, so the follow-ups sit together instead of being scattered through the report. Informational failures (tmux, GitHub CLI, Docker) show inline only.

```
  ⚠ 2 checks failed — action required:
    1. Config symlinks — legacy config symlinks in: proj-wt1 — … run `grove doctor --fix` to remove them …
    2. Docker network 'dev' — network not found (is the main stack running?)
```

**`--fix` semantics:** for checks with an auto-fixer (legacy config symlinks, host-install hook rewriting), the run prints the pre-fix failure, the fix action, and then **re-evaluates the check** — the verdict and the closing summary reflect the post-fix state:

```
  ✗ Config symlinks: legacy config symlinks in: proj-wt1 — …
  ✓ Removed 1 legacy config symlink(s)
  ✓ Config symlinks (2 worktrees checked)
```

---

## Exit Codes

The constants live in `internal/exitcode/exitcode.go`. The same condition has the same code in every command.

| Code | Constant | Meaning | Used by |
|------|----------|---------|---------|
| 0 | | Success | all |
| 1 | `ResourceNotFound` | A worktree or branch was not found. Also the code for any error that has no code of its own. | all |
| 2 | `ResourceExists` | The thing to create already exists | `new`, `fork`, `init` |
| 3 | `GitOperationFailed` | A git command failed | `fork`, `graft` |
| 4 | `InvalidInput` | Invalid arguments or flags | `here`, `init` |
| 5 | `UserCancelled` | You canceled a prompt | `fork`, `trim`, `repair` |
| 6 | `ExternalCommandFailed` | An external command (docker) failed | `here --check-mount`, `ps` |
| 7 | `CannotRemove` | The worktree cannot be removed or renamed (main, protected, current, dirty) | `rm`, `rename` |
| 8 | `ConstraintViolated` | A rule was broken: not an environment worktree, or the target is immutable | `sync`, `graft` |
| 10 | `NotGroveProject` | Not in a grove project | every command that needs a project |
| 11 | `WorktreeMissing` | A worktree directory is missing from disk | `repair` |
| 12 | `MountDrift` | A running service mounts a different worktree than the stack is on | `here --check-mount` |
| 13 | `MountCheckMismatch` | You are not in the worktree the stack is on | `here --check-mount --require-current` |
| 14 | `CreatedNotProvisioned` | A create command made the worktree but could not finish it: a configured file was not copied or linked, or state registration failed. The worktree is kept. | `new`, `fork`, `open`, `fetch`, `adopt` |

Code 9 is not used. `grove test` exits with the code of the test command. A flag that Cobra rejects (unknown flag, flags that cannot be combined) exits 1.

### Errors with `--json`

When a command is run with `--json` and fails, stderr holds one JSON object and nothing else:

```json
{
  "error": true,
  "code": 2,
  "message": "worktree 'feature' already exists"
}
```

- `code` is the exit code.
- `suggestions` (a list of strings) is present on some errors.
- stdout is empty, with two exceptions. `grove sync --json` and `grove graft --json` still print their result document on stdout first.
- Create commands that exit 14 print the result object on stdout and plain `Not copied:` lines on stderr (see `grove new`).
- "Not a grove project" (exit 10) is plain text on stderr in every mode.

---

## Output Formatting

### Colors (when TTY)

| Element | Color |
|---------|-------|
| Success (✓) | Green |
| Error (✗) | Red |
| Warning (⚠) | Yellow |
| Info | Default |
| Paths | Cyan |
| Commands | Bold |
| Emphasis | Bold |

### Icons

| Icon | Meaning |
|------|---------|
| ✓ | Success/complete |
| ✗ | Error/failed |
| ⚠ | Warning |
| • | Current item in list |
| → | Suggestion/action |

### No-TTY Mode

When output is not a TTY (piped, redirected):
- No colors
- No Unicode icons (use ASCII: [OK], [ERROR], [WARN], *, ->)
- No interactive prompts (fail with exit code)

Detect via: `os.Stdout.Fd()` and `term.IsTerminal()`

---

## Shell Integration Protocol

### cd Directive

When grove needs to change the shell's directory:

1. Grove outputs: `cd:/path/to/directory`
2. Shell wrapper captures output
3. Shell wrapper parses `cd:` prefix
4. Shell wrapper executes `cd /path/to/directory`
5. Any other output is echoed normally

**Implementation:**
```go
// In Go code
if shellIntegration {
    fmt.Printf("cd:%s\n", targetPath)
} else {
    fmt.Printf("To change directory: cd %s\n", targetPath)
}
```

```zsh
# In shell wrapper
grove() {
    local output
    output=$(__grove_bin "$@")
    local exit_code=$?
    
    if [[ "$output" == cd:* ]]; then
        cd "${output#cd:}"
    elif [[ -n "$output" ]]; then
        echo "$output"
    fi
    
    return $exit_code
}
```

### Environment Detection

Grove checks for shell wrapper:
```go
func hasShellIntegration() bool {
    return os.Getenv("GROVE_SHELL") == "1"
}
```

---


## Other Commands

These commands are fully implemented and available in the CLI.

### grove fetch

**Aliases:** `f`

Creates a worktree from a GitHub pull request or issue. Requires `gh` to be installed and authenticated.

```
grove fetch <pr|issue>/<number> [flags]

Flags:
      --here        Stay in the shell or pane you are in: change directory only, no session
  -j, --json        Output as JSON with switch_to field
  -n, --no-switch   Stay where you are after the worktree is created
  -u, --up          Also bring the stack to the worktree
      --no-docker   Do not bring the stack, even with auto_up
```

- `is/<number>` is short for `issue/<number>`.
- For a PR the PR branch is checked out. For an issue a new branch is created.
- The worktree gets its own session, but grove does not switch you to that session. It changes directory (the `cd:` directive). `--no-switch` skips the directory change.
- `--json` prints the same result object as `grove new --json`.
- Exit codes: 0 success, 1 error, 10 not a grove project, 14 created but a configured file was not copied or linked.

### grove prs

Opens the TUI's PR browser directly (same as pressing `p` from the dashboard). Fetches pull requests from GitHub via the `gh` CLI. Requires `gh` to be installed and authenticated. Selecting a PR creates a worktree for it, the same as `grove fetch pr/<number>`.

```
grove prs [flags]

Flags:
      --fzf               Use fzf for selection instead of the TUI
      --state <state>     Filter by state: open, closed, all (default: open)
      --label <labels>    Filter by labels
      --assignee <user>   Filter by assignee
      --author <user>     Filter by author
      --limit <n>         Maximum number of PRs to fetch (default: 30)
```

Shell completion offers the three `--state` values.

### grove issues

Opens the TUI's issue browser directly (same as pressing `i` from the dashboard). Fetches GitHub issues via the `gh` CLI. Requires `gh` to be installed and authenticated. Selecting an issue creates a worktree for it, the same as `grove fetch issue/<number>`.

`grove issues` takes the same flags as `grove prs`. `--limit` is the maximum number of issues.

### grove browse

**Aliases:** `b`

Opens the current worktree's PR or issue in the browser. With no PR or issue, it opens the compare page for the branch.

```
grove browse [flags]

Flags:
  -j, --json    Output the URL as JSON without opening the browser
```

`--json` prints `{"url": "...", "source": "pr" | "issue" | "compare"}`.

### grove agent-help

Prints a quick-reference guide for AI agent workflows: environment variables, common commands, and the commands that take `--json`. It takes no flags.

### grove setup

Interactive shell integration setup. Detects your shell, prints the `eval` line to add to your shell profile, and optionally writes it for you.

```
grove setup [flags]

Flags:
      --alias[=<name>]   Define a shell alias for grove (bare --alias means 'w')
```

### grove install

Generates the shell integration snippet for a given shell. The output is designed for `eval "$(grove install <shell>)"` in your shell profile.

```
grove install <zsh|bash> [flags]

Flags:
      --alias[=<name>]   Define a shell alias for grove (bare --alias means 'w')
```

### grove version

Print version information.

**Usage:**

    grove version [flags]
    grove --version

`grove --version` prints the same line as `grove version`, without the update annotation.

**Flags:**

- `-v`, `--verbose` — include build metadata (commit, build date, Go runtime)
- `--check-update` (persistent) — force a synchronous update check; prints either an update box or "grove is up to date (X.Y.Z)"
- `--no-update-notifier` (persistent) — suppress the update annotation on this run

**Output:**

Default:

    grove 0.12.0 darwin/arm64

When the update-check cache shows a newer release and stdout is a TTY:

    grove 0.12.0 darwin/arm64 (update available: 0.13.0)

The annotation honors the same opt-outs as `grove`'s other update surfaces (env vars, non-TTY stdout, dev/unknown versions). Use `grove --check-update` for a synchronous check that bypasses these opt-outs.

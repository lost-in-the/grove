---
name: grove-worktree-management
description: Use grove for all git worktree management when the project has a `.grove/` directory, when the user mentions worktrees, tmux, parallel work, PR review, Docker per branch, or when an agent needs to switch context without disrupting the user's current work. Always prefer this skill over manual `git worktree add` — grove handles naming, tmux, Docker, and hooks atomically. Use even when the user doesn't say "grove" by name.
---

# Grove Worktree Management

## When to Use Grove

Use grove instead of manual git worktree commands when:
- The project has a `.grove/` directory (already configured)
- The user needs Docker containers per worktree
- You need to review a PR without disrupting the user's current context
- Multiple features or PRs need parallel development environments
- The user mentions tmux, worktrees, or parallel development

If grove is not installed, refer to the [Agent Guide](https://github.com/lost-in-the/grove/blob/main/docs/AGENT_GUIDE.md) for installation steps.

## Version Preflight

Run this once before using grove, and operate **only** against the version you find:

```bash
grove version          # note the installed version
grove --check-update   # reports a newer release if one exists (runs even in agent mode)
```

**Do not use commands, flags, or `--json` fields that are not present in this installed
version.** Check command syntax such as `grove down [worktree]` against the installed
binary's `grove down --help`. For JSON fields such as `containers` or `held` in `grove ps --json`,
inspect a nonempty response or consult documentation for the installed build; neither
`ps --help` nor `grove capabilities --json` declares individual output fields. An empty
array does not establish field support.
If a workflow below needs a capability your grove lacks, tell the user to update
(`brew upgrade grove`, re-run `go install github.com/lost-in-the/grove/cmd/grove@latest`, or
their install method) rather than guessing at newer syntax. When `grove --check-update`
reports a newer release, relay that to the user — agent mode (`GROVE_AGENT_MODE=1`) suppresses
the passive update notice, so `--check-update` is how you surface it.

## Runtime resolution (v0.12.0+)

Do not assume an older release has this command. First check
`grove capabilities --json` (or `grove resolve --help`); use it only if that build provides it.
`grove resolve --json --service app` is read-only and emits schema version 1.
Execute only when `state` is `running`, using `runtime.container_id`.
`stopped`, `missing`, `ambiguous`, and `unknown` are not executable states.
Errors are JSON on stderr with a nonzero exit. This snapshot does not lock
the runtime; no shell exports or generated shell snippets are needed.
See [the command contract](https://github.com/lost-in-the/grove/blob/main/docs/COMMAND_SPECIFICATIONS.md#grove-resolve).

## Agent Mode Setup

Before any grove command:

```bash
export GROVE_AGENT_MODE=1        # suppress session takeover; implies NO_UPDATE_NOTIFIER
export GROVE_NONINTERACTIVE=1    # auto-accept all prompts
export GROVE_TUI=0               # disable dashboard
```

> `GROVE_AGENT_MODE=1` suppresses the session in `grove to` but not session creation in
> `grove new`. To fully disable sessions, set `[tmux] mode = "off"` in config.
>
> **Docker effect:** in external Docker mode with `[plugins.docker.external.agent] enabled = true`,
> `grove to` never moves the stack (a human may be using it). `grove to --up` leaves the
> stack on its previous worktree. If the target has no isolated stack yet, it also prints an
> `agent mode:` notice on stderr.
> Run `grove up --isolated` in the worktree before running tests.

## Command Quick Reference

| Command | Purpose | `--json` | Mutates | Aliases |
|---------|---------|:--------:|:-------:|---------|
| `grove new [name]` | Create worktree + branch + its session; `--up` also brings the stack, `--here` skips the session, `--no-switch` stays where you are | ✓ | ✓ | `spawn`, `n` |
| `grove to [name]` | Move to a worktree; does not touch the stack by default (`[switch] container_switch` set to `auto` or `prompt` changes that). `--up` also brings it, `--here` stays in this shell, `--no-hooks` skips hooks, `--peek` is short for `--here --no-hooks` | ✓ | ✓ | `switch`, `t` |
| `grove fetch <pr\|issue>/<n>` | Worktree from GitHub PR/issue (needs `gh`); takes `--up`, `--here`, `--no-switch` like `new` | ✓ | ✓ | `f` |
| `grove ls` | List all worktrees | ✓ | — | `list`, `l` |
| `grove here` | Current worktree status | ✓ | — | `h` |
| `grove context` | Rich status (ahead/behind, stash, recent commits) | ✓ | — | — |
| `grove which` | Where you are and the state of the stack | ✓ | — | `status` |
| `grove test <name>` | Run tests in another worktree | — | — | `tt` |
| `grove ps` | List active isolated Docker slots (`running`, non-optional `containers`, and optional `held` in `--json`) | ✓ | — | `agent-status` |
| `grove up` | Bring the stack to the worktree you are in; `--isolated` for an agent stack (slot auto-allocated) | — | ✓ | `u` |
| `grove down [worktree]` | Stop Docker stack; detects an isolated stack automatically, or targets `[worktree]`'s isolated slot from any checkout (named form is isolated-only and refused without enabled agent stacks) | — | ✓ | `do` |
| `grove rm [name]` | Remove worktree + branch + tmux + Docker | — | ✓ | `remove`, `delete` |
| `grove doctor [worktree]` | Health check | — | — | — |
| `grove adopt [path]` | Bring raw git worktree under grove management | — | ✓ | — |
| `grove sync [name]` | Fast-forward an environment worktree (made with `new --mirror`) to its remote branch; other worktrees exit 8 | ✓ | ✓ | `s` |
| `grove last` | Move to previous worktree; `--up` also brings the stack | ✓ | ✓ | `la` |
| `grove diff [name]` | Compare this worktree against another | ✓ | — | `compare`, `d` |
| `grove graft <name>` | Apply commits and uncommitted changes from another worktree | ✓ | ✓ | `apply`, `g` |
| `grove trim` | Remove worktrees not accessed in 30 days (`--older-than N`); always asks you to type `yes` | — | ✓ | `prune`, `clean`, `tm` |
| `grove join [name]` | Join a worktree's session | ✓ | — | `attach`, `a`, `j` |
| `grove fork [name]` | Fork current worktree into a new one; takes `--up`, `--here`, `--no-switch` like `new` | ✓ | ✓ | `split`, `fo` |
| `grove open [name]` | Open a worktree session (create if needed); `--up` also brings the stack | ✓ | ✓ | `o` |
| `grove logs [service]` | View container logs | — | — | `lo` |
| `grove browse` | Open current worktree's PR/issue in the browser; `--json` prints the URL only | ✓ | — | `b` |

With `--json` (`-j`), a failed command prints one JSON object on stderr: `{"error": true, "code": <exit code>, "message": "..."}`.

## Critical Rules

- **Worktree naming:** directories default to `{project}-{name}`; projects can override via `[naming] pattern` in `.grove/config.toml`. `grove ls` shows short names; sessions always use canonical `{project}-{name}`.
- **Read-only switching:** `grove to <name> --peek` is short for `--here --no-hooks`: it stays in this shell and skips hooks. Safe for PR review.
- **Shell directives:** grove prints `cd:`, `tmux-attach:`, and `env:` lines only when `GROVE_SHELL=1` is set (the shell wrapper sets it). An agent that calls the binary directly gets none. To learn the path, use `--json` and read `switch_to`. If `GROVE_SHELL=1` is in your environment, filter the lines: `grove to x 2>&1 | grep -vE '^(cd:|tmux-attach(-cc)?:|env:)'`
- **`grove new` and sessions:** `GROVE_AGENT_MODE=1` does NOT suppress session creation in `grove new`. Pass `--here` for that, or set `[session] open_in = "here"` in config.
- **herdr:** grove may drive [herdr](https://herdr.dev) instead of tmux (`[mux] backend` in `.grove/config.toml`, or automatically inside a herdr pane). Commands work the same. Never run `herdr worktree create` / `herdr worktree remove` on grove's behalf — they bypass grove's naming and protection rules; use `grove new` / `grove rm`.
- **Session state in JSON:** `grove ls --json` (`.worktrees[].session`) and `grove here --json` (`.session.status`) report `attached` / `detached` / `none` under tmux and `active` / `open` / `none` under herdr. Grove before 0.11.0 named this field `tmux`. Under herdr, `grove ls --json` also gives an `agent` field (`idle` / `working` / `blocked` / `done`) — the quickest way to find a worktree whose agent is waiting on input.
- **Trust:** `.grove/hooks.toml` runs as `sh -c` with full env. Run `grove doctor` and check hooks before `grove new`/`grove fetch` in an unfamiliar repo.

## Deterministic Helpers

For common operations where getting the logic right matters, run these Python scripts.
First set a base path — it resolves whether this skill is installed as a plugin
(`$CLAUDE_PLUGIN_ROOT` points at the plugin root, i.e. this skill directory) or run from a
grove repo checkout (falls back to `skills/grove-worktree-management` under the repo root):

```bash
SCRIPTS="${CLAUDE_PLUGIN_ROOT:-skills/grove-worktree-management}/scripts"
```

| Script | Purpose | Invocation |
|--------|---------|-----------|
| `probe_state.py` | Normalized status from `grove here --json` + `grove ls --json` | `python3 "$SCRIPTS/probe_state.py"` |
| `strip_directives.py` | Filter directive lines from grove stdout | `grove to x 2>&1 \| python3 "$SCRIPTS/strip_directives.py"` |
| `audit_hooks.py` | Summarize hooks that would run in this repo | `python3 "$SCRIPTS/audit_hooks.py"` |
| `pr_review.py` | Orchestrate PR fetch + peek switch | `python3 "$SCRIPTS/pr_review.py" <PR#> [--dry-run]` |

All scripts: Python 3 stdlib only, `--help` flag, JSON to stdout on success.

## Deeper Context

For topics that need more than a quick reference, read these files on demand:

- **Shell directive protocol** — `references/shell-directives.md`
- **Multi-agent isolated Docker slots** — `references/isolated-slots.md`
- **Trust posture for unfamiliar repos** — `references/trust-model.md`
- **Common workflow recipes** — `references/workflows.md`
- **Full command surface with all aliases** — `references/commands.md`

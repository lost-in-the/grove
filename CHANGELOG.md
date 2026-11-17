# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed
- The config editor is a full screen with one section at a time: `[1] general  [2] behavior  [3] plugins  [4] protection`. `H` / `L` switch sections, and `1`-`4` jump to one when you are not typing in a text field. Changes save immediately; `u` undoes the last change. `?` now types into a config text field instead of opening help.
- `g` opens a more strip above the footer: `g` top of list, `p` pull requests, `i` issues, `c` config, `u` upgrade grove. The footer shows `g more`.
- The dashboard footer is shorter: `↑↓/jk move · enter switch · space go to · tab detail · / filter · g more · ? help`.
- Warnings and errors are kept for the session; press `space` and search `messages` to read them after their toast is gone.
- `space` opens go to: one search over worktrees, actions, and the PRs and issues already loaded, with fuzzy matching and plain-language synonyms (`fork` finds copy worktree). `?` opens it limited to actions; the full key reference is the `keyboard shortcuts` action there.
- Pins: `m` then a digit pins the selected worktree to that slot, shown in detailed mode's first column; a bare digit switches to it, also with a filter applied. `1`-`9` no longer switch by row position.
- Compact dashboard rows use columns with headings: agent state (under herdr), cursor, status, name, branch, counts, age, and session and container glyphs. Ages round the way `git log --date=relative` does (`35h`, `13d`, `11mo`), so a row agrees with git. The cursor no longer hides a row's status. As the terminal narrows, columns drop in a fixed order and long aliases shorten in the middle. `v` switches to detailed rows with the name and folder on one line and the branch and counts below; with no saved choice, compact is used at 110 columns and wider, detailed below that.
- `p` opens the PR browser at once on the last list grove fetched, marked `cached · refreshing`, and swaps in the new list when it arrives, keeping the selected PR. If the refresh fails, the saved list stays. Go-to PR results use the saved list too.
- **One way to move and type on every screen.** `j`/`k` move; while you type, hold `ctrl`. Every footer starts with `move` or `type` and uses the same words: `↑↓/jk move`, `↑↓/ctrl+jk pick`, `esc close`. `esc` on the dashboard no longer quits: it clears an applied filter, else does nothing; `q` and `ctrl+c` quit. An applied filter stays on screen in its own row (`Filter: auth  4 of 23 · esc clear`) on the dashboard, the PR browser, and the issue browser; `enter` or `tab` keeps it, and the arrows and `ctrl+j`/`ctrl+k` no longer apply it by surprise. In go to and the form's Branch field, `ctrl+j`/`ctrl+k`, `ctrl+n`/`ctrl+p`, and the arrows all move through the results. `ctrl+k` no longer deletes text in any field. Settings switch sections with `H`/`L` (and `1`-`4`) instead of `ctrl+n`/`ctrl+p`. `ctrl+[`, `ctrl+m`, and `ctrl+i` work as `esc`, `enter`, and `tab` under terminals that send them apart. With the form open, only the form shows the `❯` cursor. Find (`space`) is now go to, after `grove to <name>`: its footer hint is `space go to`, its prompt `Go to: `, and it lists worktrees, pull requests, and issues before actions, so `space`, a few letters, `enter` goes to a matching worktree; the `g` strip is now `g more`.
- **`t` shows or hides the dashboard's detail panel at 110 columns and up.** Hidden, the list takes the full width with the one-line summary above the footer, and the new worktree form docks under it. `tab` or `l` shows the panel again and focuses it. The choice is saved per project. The footer shows `t sidebar` only where it fits on one line (about 126 columns and up).
- **One vocabulary for where you land.** The placement is `session` (the worktree's own session: a tmux session or a herdr workspace) or `here` (the shell or pane you are in). `[session] open_in` now takes `"session"` (default) or `"here"`. The old values `"new"` and `"current"` still work; `grove doctor` and `grove config` name the value to change to. The full table is in `docs/COMMAND_SPECIFICATIONS.md`. grove 0.11.0 and older cannot read the new words: a file with `open_in = "session"` or `"here"` makes them fall back to defaults for the whole file. The settings panel no longer writes a value equal to the default when no config file sets the key, but a non-default new word still breaks an older grove reading the same file.
- **The dashboard list has two modes again, compact and detailed, and `v` switches them.** Compact is one line per worktree in columns under a `NAME BRANCH STATE AGE` heading: every branch starts in one column, a dotted leader runs to the state, and long names and branches are cut in the middle so both ends stay. Detailed is two lines per worktree with a blank line after each: the name in bold and its folder, then the branch and its state. The row no longer shows the commit subject; the detail panel and the summary line above the footer do. The detail panel gains a Folder line. A folder that does not follow the folder pattern is marked `≠` in compact and drawn in the warning color in detailed. The footer shows `v` with the mode it switches to (`v detailed`, `v compact`). With no saved choice the list is compact beside the detail panel and detailed without it; a choice saved with `v` before this release is kept. `tui.list_secondary` now picks compact mode's second column.
- Inside a pane of the herdr desktop app, `[mux] backend = "auto"` resolves to `off`, so every move lands here. The app runs on herdr-core, which grove cannot drive yet. Before, grove could make workspaces on the herdr server that the app never showed. `grove doctor` says which case you are in.
- **One way to move and type on every screen.** `j`/`k` move; while you type, hold `ctrl`. Every footer starts with `move` or `type` and uses the same words: `↑↓/jk move`, `↑↓/ctrl+jk pick`, `esc close`. `esc` on the dashboard no longer quits: it clears an applied filter, else does nothing; `q` and `ctrl+c` quit. An applied filter stays on screen in its own row (`Filter: auth  4 of 23 · esc clear`) on the dashboard, the PR browser, and the issue browser; `enter` or `tab` keeps it, and the arrows and `ctrl+j`/`ctrl+k` no longer apply it by surprise. In find and the form's Branch field, `ctrl+j`/`ctrl+k`, `ctrl+n`/`ctrl+p`, and the arrows all move through the results. `ctrl+k` no longer deletes text in any field. Settings switch sections with `H`/`L` (and `1`-`4`) instead of `ctrl+n`/`ctrl+p`. `ctrl+[`, `ctrl+m`, and `ctrl+i` work as `esc`, `enter`, and `tab` under terminals that send them apart. With the form open, only the form shows the `❯` cursor. Find (`space`) is now go to, after `grove to <name>`: its footer hint is `space go to`, its prompt `Go to: `, and it lists worktrees, pull requests, and issues before actions, so `space`, a few letters, `enter` goes to a matching worktree; the `g` strip is now `g more`.
- **The new worktree form (`n`, `f`, `b`) no longer covers the list.** On a wide terminal it takes the detail panel's place; otherwise it sits at the bottom of the screen and the list above it keeps the selected row in view. Suggestions open under the field you are in, Base appears only for a new branch, the "Alias" field is now "Name", and the key line reads `type · ↑↓/ctrl+jk pick · tab next · enter create · esc cancel`. The form keeps one size while you type. A status that stops `enter` (a taken name, a missing base branch) now reads `✗ name "auth" is taken by auth` in the error color, marks the field at fault (`Name ✗`), and drops `enter` from the key line.
- **The settings panel (`c`) is rebuilt.** Each field is one row: a plain label and its value as the file spells it. Beside the list on a wide terminal, under it otherwise, a panel explains the focused field: what it does, its key in the file, every choice with what it means, and the default. A change is written at once, so there is no save step, and `u` undoes it. A value config loading would refuse is never written. `enter` edits a text field in place; `esc` closes the panel at any time. Every section fits at 80x24. When other worktrees exist, Project name and Folder pattern warn that a change does not rename their folders, and a changed value takes a second `enter` to write.
- **`[switch] dirty_handling` now defaults to `warn`.** When the worktree you leave has uncommitted changes, `grove to` and `grove last` print one line on stderr (`feature has 3 uncommitted files`) and move. They no longer ask, and they no longer refuse when there is no terminal. Set `dirty_handling = "prompt"` to get the old behavior. A new value, `ignore`, moves and prints nothing. A config that already sets `dirty_handling` is not affected, and `grove init` used to write `dirty_handling = "prompt"`, so projects it created keep asking until you change that line. With `auto-stash`, the stash stays parked after the move, and git stashes are shared across all worktrees.
- The herdr backend is verified against herdr 0.9.5, and CI runs the live suite on it.
- `grove doctor` treats tmux and herdr as peers. A missing binary is an information line when the other backend is active, and a failure when it is the backend set in `[mux] backend`. The iTerm2 control mode check runs only under the tmux backend.
- `[mux] backend = "auto"` now picks herdr when grove runs inside neither multiplexer and both tmux and herdr are installed. Before, it picked tmux. Inside tmux or herdr, the one you are in still wins. Set `backend = "tmux"` to keep tmux.
- `make build` and `make install` stamp the version from `git describe`. A build from source no longer reports a stale version.
- `--quiet` cannot be combined with `--json` on `grove here` and `grove ls`. Before, grove accepted both.
- `grove fork` now honors `[plugins.docker] auto_up = true`, as `grove new`, `open`, and `fetch` already did. Pass `--no-docker` to skip it for one run.
- **Errors under `--json` have one shape.** Any command run with `--json` that fails prints one object on stderr: `{"error": true, "code": <exit code>, "message": "..."}`. Before, `to`, `diff`, `join`, `open`, `new`, and `fork` printed `Error: ...` text. `grove sync --json` and `grove graft --json` still print their result document on stdout, and now add the error object on stderr.
- `grove new` now exits 2 when the worktree already exists, the same code `grove fork` uses for a branch that exists. Before, it exited 1.
- Help text for `to`, `last`, `new`, `fork`, `open`, `fetch`, `join`, `rm`, `rename`, and `trim` no longer says "tmux" where it means the active multiplexer. The config panel field `tmux_mode` is now labeled `session_mode`.
- `--up` cannot be combined with `--no-hooks`, as it already could not with `--peek`.
- `--no-tmux` is now a hidden alias of `--here` on `grove to` and `grove new`. It still works and prints a deprecation line on stderr.
- **One vocabulary for where you land.** The placement is `session` (the worktree's own session: a tmux session or a herdr workspace) or `here` (the shell or pane you are in). `[session] open_in` now takes `"session"` (default) or `"here"`. The old values `"new"` and `"current"` still work; `grove doctor` and `grove config` name the value to change to. The full table is in `docs/COMMAND_SPECIFICATIONS.md`.

### Added
- **PR review.** `enter` on a pull request (in the PR browser or in go to) opens a full-screen review with four tabs. The files tab shows the diff file by file with line numbers, a folder rail with `+/-` counts (`t` shows or hides it), `J` / `K` between files, `v` to mark a file viewed (kept across restarts until the file changes), and `z` to fold runs of removed lines. The review opens on the conversation: comments, reviews, and review threads in order, with a check summary; `enter` on a thread opens its file at its line. The commits tab lists the PR's commits, and `enter` shows one commit's files (`a` returns to all). The checks tab lists every check, failing first. `enter` in the files tab opens the file in your editor at the line in view.
- Shell completion offers worktree names for `grove join`, `graft`, `sync`, `test`, and `doctor`, and the values of `--state` for `grove prs` and `grove issues`.
- The config panel shows `↓ more below` or `↑ more above` when a section has fields scrolled out of view.
- `grove doctor` warns when herdr is older than 0.8.0, and when the running herdr server is a different version than the installed herdr CLI (herdr's `server_binary_stale`).
- Shell completion offers worktree names for `grove join`, `graft`, `sync`, and `test`, and the values of `--state` for `grove prs` and `grove issues`.
- **`--no-switch` (`-n`) and `--json` (`-j`)** on `grove fetch`. `grove fork --no-switch` gains the short form `-n`, and `grove browse --json` gains `-j`.
- **`--up` (`-u`) and `--no-docker`** on `grove fork` and `grove fetch`, and `--up` on `grove open`: the same flags as `grove new`, through the same code. `grove open <name> --up` brings the stack even when the worktree already exists.
- **`grove --version`** prints the same line as `grove version`.
- The config panel in the dashboard has an `open_in` field.
- **`--no-hooks`** on `grove to` and `grove last`: skip hooks and the dirty check for this run. `--peek` is now short for `--here --no-hooks` and behaves as before. `grove last` gains `--peek` too.
- **`--here`** on `grove to`, `last`, `new`, `fork`, `open`, and `fetch`: stay in the shell or pane you are in for this run. Grove only changes directory and creates no session. Hooks still run.
- `grove down [worktree]` now accepts an optional worktree name to stop and release another worktree's verified isolated slot from any checkout (restricted to isolated slots; refused in local mode or shared external mode without enabled agent stacks).
- `grove ps --json` now includes a non-optional `containers` integer count on every slot entry (`0` for reservations or empty reconciliation holds with no containers, `>= 1` when running or stopped containers exist) and an optional `held: true` boolean for reconciliation-hold slots (omitted when `false`; empty holds omit `worktree`, `url`, and `compose_project`).

### Fixed
- Worktree, PR, and issue lists hide their cursor when a detail pane or overlay has focus. PR and issue browsers also show the shell-integration warning when grove cannot move you, without shifting their list rows. The snapshot tool includes compact column headings.
- The dashboard no longer exits without moving you and without a word. When it has no session to switch and shell integration is not loaded (inside the herdr desktop app, or with the binary run by its path), it says `⚠ grove cannot move you from here: shell integration is not loaded` under the header, and after you pick a worktree it prints why on stderr with the `cd` to run. CLI commands print the same explanation.
- A worktree created while a dashboard filter was applied is now selected. Before, the cursor landed on an unrelated row, or on none; now a filter that hides the new worktree is cleared.
- Changing a Docker plugin field in the settings panel wrote a second `docker.enabled` (or `auto_start`, `auto_stop`) under `[plugins]`, which broke a config that already had a `[plugins.docker]` section. The value is now replaced in `[plugins.docker]`.
- A session whose pane is in the worktree by another spelling of the path (a symlink) is no longer treated as drifted, so `grove to` does not send it a `cd`.
- Outside a grove project, a command run with `--json` now prints the JSON error object on stderr. Before, it printed plain text. The exit code is still 10. In text mode the message now starts with `Error:`.
- Under herdr, `grove to` no longer sees a worktree reached through a symlinked directory as drifted, so it no longer sends a `cd` to a shell that is already there.
- `grove repair` no longer decides by label alone that a herdr workspace is orphaned. A relabelled workspace of a live worktree is not offered, and neither is a workspace of another repository whose label starts with this project's name. An orphan is closed by its workspace id, so a second workspace with the same label is left alone. The messages name the active backend. tmux sessions are matched by name as before.
- The docs no longer describe `grove freeze`, `grove resume`, `grove trim --all`, or `grove open --popup`, none of which exist. The exit code tables match the code.
- `grove new --help` no longer shows `--dirty git diff HEAD` as if the flag took a value.
- `grove fetch` no longer creates a session when `[session] open_in = "here"`.
- Reconciliation hold topology and final checkout-project validation now allow Docker Desktop/OrbStack VM host-service sockets (`/run/host-services/*.sock`), foreign Git metadata binds, zero-bind sidecars, and unmanaged same-checkout subdirectory sidecars (including at the default `/app` target) without weakening managed root, configured per-service root, foreign-checkout, overlay, or ownership refusal checks.
- `grove ps` human output now distinguishes stopped existing-container stacks (`(stopped)`), canonical zero-container stale reservations (`(no containers; stale reservation)`), unverified legacy zero-container reservations (`(no containers; unverified legacy reservation)`), and reconciliation holds (`reconciliation hold (no containers)`, `held by <project> (stopped; reconciliation hold)`, and `held by <project> (reconciliation hold)`). It directs unverified legacy reservations and reconciliation holds to `grove reconcile --json` (distinguishing container removal from retiring a hold) instead of suggesting `grove down`, and recommends coordinated `grove down` from the owning checkout for ordinary stopped foreign stacks rather than raw `docker compose` removal.

## [0.12.0] - 2026-12-03

> **Upgrading:** Two behavior changes to note before upgrading. First, **`grove to` and `grove last` no longer touch the Docker stack** (`[switch] container_switch` now defaults to `"off"`): run `grove up`, pass `--up` (`-u`), or set `[switch] container_switch = "auto"` to restore the previous behavior. Second, **worktree creation/adoption is stricter**: `grove new`, `spawn`, `open`, `fork`, `fetch`, and `adopt` now exit 14 if a configured `copy_files` or `symlink_files` entry fails, and config load errors stop creation instead of falling back to defaults. In external Docker mode with isolated stacks (`[plugins.docker.external.agent]`), `grove up` / `grove down` now use verified checkout-owned lifecycle (never falling through to shared teardown), and `grove ps` exits nonzero (exit 6 in `--json`) on discovery failures. Highlights: **verified checkout runtime stack** (`grove capabilities --json`, `grove resolve --json`, `grove identity --json`, `grove reconcile --json`, coordinated lifecycle transactions, and opt-in named routing), **full-screen PR review** and **local diff (`g d`)** in the redesigned TUI dashboard, and **Go 1.26** is now required when building from source.

### Added
- Read-only checkout DNS identity (`grove identity --json`) and opt-in named routing (`[plugins.docker.external.agent.named_routing]`) with authoritative Compose domain exports, canonical short-alias claims, coordinated collision checks, and preserved slot-registry compatibility. Older clients do not enforce name claims.
- Explicit per-service reconciliation root targets outside managed services when verified by exact-root bind evidence; retains lifecycle membership and rejects cross-revision saved/pending safety.
- Reconciliation plan/result schema 2 with typed mount topology, HostConfig tmpfs evidence, verified Git-metadata affiliation, and capacity-preserving auxiliary-mount holds. Complete disjoint image-only projects no longer need a Git bind; unresolved evidence cannot release capacity. Resolver v1 and registry v2 hold semantics remain unchanged.
- Offline `grove capabilities --json` (schema 1) declaring compiled resolver, coordinated lifecycle, registry, verified-entrypoint, checkout-identity, named-routing, and reconciliation contracts; unavailable embedded provenance is `null`. Preflight performs no project/daemon probes or logging/update writes.
- Reconciliation errors identify the canonical Git registration and distinguish failed identity probes from successful root/common-directory mismatches, without pruning or repairing metadata.
- Read-only `grove reconcile --json` plans and explicitly selected, coordinated metadata-only recovery with non-owning historical holds and retryable version 2 journals. Ownership uncertainty blocks; proven disjoint Compose groups do not block unrelated metadata actions.
- Verified checkout routing for logs/restart and exec hooks; coordinated switch/auto-up and worktree removal, with explicit refusals for unsupported mutation and reconciliation paths.
- Isolated startup automatically enrolls verified legacy reservations without restarting existing stacks; inconsistent legacy ownership remains blocked with slot-specific diagnostics.
- Local CLI isolated lifecycle transactions now coordinate across project ledgers with durable shared claims, canonical pool identities, and child-held locks across parent interruption.
- Checkout-owned CLI isolated lifecycle: fresh-process up/down verify canonical reservations and runtime mounts, remember stopped intent, and refuse ambiguous ownership or unsafe shared teardown.
- `grove resolve --json --service <service>` reports a versioned, read-only checkout/runtime snapshot verified through Compose labels and bind mounts.
- **PR review.** `enter` on a pull request (in the PR browser or in Find) opens a full-screen review with four tabs. The files tab shows the diff file by file with line numbers, a folder rail with `+/-` counts (`t` shows or hides it), `J` / `K` between files, `v` to mark a file viewed (kept across restarts until the file changes), and `z` to fold runs of removed lines. The review opens on the conversation: comments, reviews, and review threads in order, with a check summary; `enter` on a thread opens its file at its line. The commits tab lists the PR's commits, and `enter` shows one commit's files (`a` returns to all). The checks tab lists every check, failing first. `enter` in the files tab opens the file in your editor at the line in view.
- **Local diff.** `g d` on the dashboard (or `d` in the focused detail pane) reviews the selected worktree's changes against its merge-base with the default branch, committed and uncommitted, in the same frame, without `gh`. Control characters in a diff are shown as symbols, never sent to the terminal.

### Changed
- **Breaking:** `grove to` and `grove last` now move you only. They never touch the Docker stack: no env file write, no start, no stop, in every Docker mode. To bring the stack, run `grove up`, or add `--up` (`-u`) to `grove to`, `grove last`, or `grove new`. To get the old behavior on every move, set `[switch] container_switch = "auto"`; its default is now `"off"`.
- `grove new`, `spawn`, `open`, `fork`, `fetch`, and `adopt` now exit 14 when a configured file was not copied or linked. The worktree is kept. Before, they exited 0.
- A config that fails to load now stops commands that create or adopt a worktree. Before, they ran on defaults and skipped `copy_files`, symlinks, and hooks.
- `copy_files` and `symlink_files` entries with `*`, `?`, or `[`, and any entry that is absolute or uses `..`, now fail config validation.
- `grove to` prints where the stack is on stderr, in external mode: `Stack: on main (not here). Run `grove up` to bring it.` `--json` adds `stack_on` and `stack_here`. `grove to <current>` prints the same line and brings the stack only with `--up`.
- In the PR browser, `enter` now opens the PR review; `n` creates a worktree from the PR, as `enter` used to.
- `p` opens the PR browser at once on the last list grove fetched, marked `cached · refreshing`, and swaps in the new list when it arrives, keeping the selected PR. If the refresh fails, the saved list stays. Find's PR results use the saved list too.
- Dashboard rows are one line: agent state (under herdr), cursor, status, alias, branch chip, counts, age, and session and container glyphs. Ages round the way `git log --date=relative` does (`35h`, `13d`, `11mo`), so a row agrees with git. The cursor no longer hides a row's status. As the terminal narrows, columns drop in a fixed order and long aliases shorten in the middle. `v` adds the commit message back; one line is the new default unless you saved a choice.
- The header shows the sort and your position in the list (`3/12`) instead of the current branch.
- Sort modes are name, age (last commit), and dirty; `O` reverses. Age replaces recent (last accessed).
- New list keys: `gg` / `G`, `ctrl+d` / `ctrl+u`, `l` / `h` for the detail panel. The list pages only on `pgup` / `pgdown`, so a bare `u` no longer pages it.
- Text colors meet 4.5:1 contrast on the selected row and header too, in every theme. The focused detail panel's title says `focused`.
- New `tui.list_secondary` setting: `branch` (default), `dir`, or `off`.
- Pins: `m` then a digit pins the selected worktree to that slot, shown in the row's first column; a bare digit switches to it, also with a filter applied. `1`-`9` no longer switch by row position.
- `space` opens Find: one search over worktrees, actions, and the PRs and issues already loaded, with fuzzy matching and plain-language synonyms (`fork` finds copy worktree). `?` opens it limited to actions; the full key reference is the `keyboard shortcuts` action there.
- Warnings and errors are kept for the session; search `messages` in Find to read them after their toast is gone.
- The dashboard footer is shorter: `↑↓ navigate · enter switch · ␣ find · tab detail · / filter · g goto · ? help`.
- `g` opens a goto strip above the footer: `g` top of list, `p` pull requests, `i` issues, `c` config, `u` upgrade grove. The footer shows `g goto`.
- A newer grove release now shows as a `⭡0.12.0` badge in the header instead of the footer. `g u` opens the upgrade overlay, and says `grove is up to date` when nothing newer is cached; bare `u` no longer does anything. The update opt-outs hide the badge, but `g u` still reports the cached release.
- Under herdr the dashboard tracks agents that need you: the header counts blocked and done agents, `o` adds an `attention` sort, `g a` jumps to the next blocked (or done) agent, and agent state refreshes every 3 seconds without a full reload.
- `-` switches to the previous worktree, as `grove last` does; its row shows `↩`.
- Below 110 columns the dashboard shows a one-line summary of the selected worktree instead of a cramped detail panel, and `tab` or `l` opens the detail full screen. Under 44 columns a single line asks for more room, and everything is restored when the terminal widens.
- The New Worktree wizard is now a single form: Branch, Base, and Alias. It never moves or changes size, and its status line says what `enter` will do. A new branch now starts from the configured default branch, not from whatever the main checkout has checked out. An alias already used by another worktree is reported as an error instead of switching to that worktree.
- Copy worktree (`f`, formerly fork) and Switch branch (`b`) use the New Worktree form. Copy lets you name the new branch, copies uncommitted changes by default instead of moving them, and waits for the changes check before acting. Switch lists only local branches no worktree has checked out.
- The config editor is a full screen with one section at a time: `[1] general  [2] behavior  [3] plugins  [4] protection`. `ctrl+n` / `ctrl+p` switch sections, and `1`-`4` jump to one when you are not typing in a text field. Every section has the same height. The header counts unsaved changes against the file on disk, so undoing a change no longer asks to save. `?` now types into a config text field instead of opening help.
- The config editor no longer offers `skip_branch_notice` and `default_branch_action`. The branch form replaced the notice they controlled; the keys still load without error.
- Updated the terminal UI libraries: bubbletea 2.0.10, lipgloss 2.0.6, bubbles 2.1.1, and glamour v2, which removes the older lipgloss v1 from the build.
- Building grove from source now requires Go 1.26 or newer (bubbletea 2.0.10 needs it).

### Fixed
- Isolated slot discovery recognizes the first Compose template directory as well as the external root. Startup refuses unknown or ambiguous occupancy; `ps` reports discovery failures with a nonzero exit and no longer marks empty local reservations as running.
- A missing `copy_files` or symlink source is no longer silent. Stderr names each entry (`Not copied: config/secret.key (missing in the main worktree)`) and says how to fix it. This holds with `--json` too.
- `--json` on `new`, `spawn`, `fork`, and `open` now includes `provisioned` and `file_setup`, so a script can tell a file was not copied.
- File setup now runs even when state registration fails, and the failure is reported. The old hint to run `grove repair` did not copy files.
- A directory in `copy_files` no longer leaves an empty file behind, and `grove doctor` no longer reports such an empty file as ok.
- Inside a worktree grove did not create, the drift notice now says how many configured files are missing and names them.
- Local Docker mode: a switch that starts the stack no longer waits in the foreground on `docker compose up`. It starts the stack detached, on the exact worktree you picked, even when another worktree has the same name.
- Toast notifications show again. They had stopped appearing on the dashboard; they now draw in the top-right corner above everything else.
- `grove here --check-mount` no longer says every service is mounted when some were never checked. The summary counts them (`4 of 8 services verified; 4 not checked`), and `All N services mounted` prints only when every service was verified. A running service with no mount at the probed path is now a warning. A Docker failure exits 6 instead of reading as "container not running". With `--require-current`, any service that could not be verified fails the check. For a service that mounts the worktree somewhere other than `mount_dest`, set its path in the new `mount_dests` table under `[plugins.docker.external]`; a mount of a subdirectory of the worktree counts as verified.
- Overlays in the dashboard no longer erase the rows beside them, and the background behind them is dimmed evenly instead of stopping at the first styled word. (#19)
- `esc` in the dashboard goes back exactly one level, and returns the cursor to the worktree it was on, even after the list refreshes.
- In agent mode (`GROVE_AGENT_MODE` set and agent stacks enabled), `grove to <name> --up` now says when it did not bring the stack. It names the worktree the stack is on and points to `grove up --isolated`. Before, it printed nothing about Docker and the stack stayed on the other worktree. The agent docs and `grove agent-help` now state this effect, and no longer describe `--slot` flags that never existed.
- With an absolute `template_path`, `grove down`, `logs`, `restart`, and `test` now find a worktree's isolated stack. They read the slot ledger from the wrong directory before and acted on the shared stack.
- With `NO_COLOR` set, the footer now shows which key you pressed (reverse video). Before, the highlight looked the same as every other key.
- The issue browser fills in the branch `issue-N` again when it opens the New Worktree form.
- In external Docker mode, creating a worktree no longer rewrites the shared stack's env file. This covers `grove new` (including `--no-switch` and `spawn`), `grove open`, `grove fork`, `grove fetch`, `grove adopt`, `grove init`, and creating or forking from the dashboard. Before, the env file moved to the new worktree while the containers kept the old mount, so the two drifted after every create. The stack now moves only on `grove up`, `grove to <name> --up`, `grove new <name> --up`, or when `auto_up = true`. (#195)
- Saving the protected or immutable list from the config editor writes a valid TOML array. Before, it wrote the bare text (`protected = main, staging`), and grove then ignored the whole config file. A value with a control character in it is now escaped the way TOML allows, for the same reason. Saving a key whose value spans several lines (an array or a `"""` string) replaces the whole value, not just its first line.
- Saving from the config editor also handles a quoted key containing `=`, and a top-level key no longer overwrites a key of the same name under a `[section]`.
- `grove which` now reports the shared external stack honestly. It says `running, on <worktree>` or `running, on <worktree> (not here)` (the env file setting) and points to `grove here --check-mount` for what the containers have mounted. When the env var is unset it says `not on any worktree`. Only the configured services decide the state, so shared infrastructure no longer reads as "running" after the app stops. A Docker error or timeout shows `state unknown`, not "not running". A worktree with no agent stack falls through to the shared-stack report. `grove ls` and the dashboard use the same verdict. In `--json`, `services.running_for` is replaced by `services.state`, `services.stack_on`, and `services.slot`.
- `grove to <name>` from inside `<name>` now prints where the stack is. With `--up` it also brings the stack here when it is on another worktree, and starts it when it is already here but down. Before, it printed "Already in" and nothing else.
- A quoted value in the shared stack's env file (`APP_DIR="/work/myapp-feature"`) is now read without its quotes. Before, grove resolved the quoted text as a relative path and reported the stack as not here.
- `grove down` in external mode says which worktree the stack is on when that is not here, before it stops the stack.
- A toast now clears after its few seconds even when nothing else is happening on the dashboard. Before, toasts such as `slot 3 is empty` or `no previous worktree` could stay on screen indefinitely.
- The header bar's background now runs behind its whole row, not just the edges.
- Moving uncommitted changes to a copy (`f`, or `grove fork --move-wip`) now also cleans the source in a worktree that tracks no files.
- Creating a worktree from the dashboard shows hook and Docker output in the activity log as it is printed. Before, the log froze on `Bootstrapping worktree...` for the whole bootstrap and then showed everything at once. (#143)
- A pull request or issue whose title, labels, or body holds terminal control characters can no longer drive the terminal: titles and labels show them as symbols (`␛`), and bodies drop them, including ones written as character references such as `&#x1b;`, which the markdown renderer would otherwise turn back into control characters.

## [0.11.0] - 2026-09-25

> **Upgrading:** One breaking change, for scripts that read grove's JSON: the session field was renamed from `tmux` to `session`. `grove ls --json` now reports `.worktrees[].session` (was `.worktrees[].tmux`), and `grove here --json` reports `.session.{session,status}` (was `.tmux.{session,status}`). Values are unchanged under tmux; under herdr they read `active` / `open`. Otherwise drop-in: tmux users see no behavior change, and shell integration is unchanged, so no re-source is needed. Highlights: **[herdr](https://herdr.dev) support** (`[mux] backend = "herdr"`), with each worktree's coding-agent state in `grove ls` and the dashboard, and a herdr plugin (`herdr plugin install lost-in-the/grove/integrations/herdr --ref v0.11.0`); **`[session] open_in`**; `grove doctor`'s closing action list; and opt-in per-slot git metadata for agent stacks.

### Added
- **[herdr](https://herdr.dev) support.** Grove can now drive herdr — a terminal multiplexer built for coding agents — instead of tmux, selected with `[mux] backend` (`auto` | `tmux` | `herdr` | `off`). `auto` prefers whichever multiplexer grove is already running inside, and falls back to whatever is installed with tmux winning ties, so existing installs are unaffected. `[tmux] mode = "off"` still disables session management outright.
- `grove ls` and the dashboard show each worktree's **coding-agent state** (`idle` / `working` / `blocked` / `done`) when the backend can report one — so a worktree whose agent is blocked waiting for input is visible at a glance. herdr reports this; tmux cannot, so the AGENT column and badge only appear under herdr.
- A **herdr plugin** in [`integrations/herdr/`](integrations/herdr/README.md): a workspace status action, plus `worktree.created` and `worktree.opened` hooks that point at `grove adopt` when a worktree appears through herdr's UI rather than grove's. Install with `herdr plugin install lost-in-the/grove/integrations/herdr --ref v0.11.0`. There is deliberately no dashboard pane — herdr's sidebar already lists every worktree.
- The plugin keeps an **untracked marker in herdr's sidebar**: a `grove=untracked` workspace token on every worktree grove does not track, cleared as soon as grove does, and re-reported by a startup hook after herdr restarts (herdr drops tokens). It shows wherever your `[ui.sidebar.spaces]` rows name `$grove` — see the plugin README for the row to add.
- **`grove adopt`** brings an adopted worktree's herdr workspace in line: grove's canonical `{project}-{name}` label instead of the branch name herdr gave it, a named tab, and no untracked marker.
- **herdr named sessions.** Each herdr session is an independent server, and herdr itself happily opens the same checkout in two of them. Grove now looks across the running sessions when the one it is talking to has no workspace for a worktree: outside herdr it adopts the existing workspace — focusing it there and attaching with `herdr --session NAME` — and inside a pane of another session it says where the worktree is open and just changes directory, rather than opening a duplicate. `grove rm` closes the worktree's workspace in every running session, so no orphan is left pointing at the deleted directory. Calls to other sessions run under a 250ms budget and in parallel, so a wedged session cannot stall a command (it is skipped, and `grove rm` warns that its copy may remain).
- **Renamed worktrees under herdr.** herdr's record of a workspace's path never follows `grove rename`, so a new worktree created at a renamed one's old path used to take over — and re-label — the renamed worktree's workspace, and `grove rm` of the new one closed it. Grove now recognizes a workspace whose shells sit in another worktree of the repository and leaves it alone, declining with a hint instead.
- The plugin also subscribes to **`worktree.removed`**: when a worktree is removed through herdr (UI or CLI), grove drops its state entry, clears `last_worktree` if it pointed there (so `grove last` doesn't error on a checkout that no longer exists), and — on the tmux backend — kills a session left over the dead directory. No remove hooks fire and git is never touched; herdr's removal is already a clean `git worktree remove`. A running docker stack is *not* stopped — stop stacks first, or remove with `grove rm`.
- `grove doctor` reports herdr availability, and — when herdr is the active backend — whether its server is running and speaks the installed CLI's protocol. After a herdr upgrade the old server refuses every call until it is restarted; doctor says so instead of reporting it reachable, and `grove to` falls back to a plain directory change with a one-line warning rather than failing.
- **`[session] open_in`** (`new` | `current`) decides where a worktree lands when you switch to it: a session of its own, or the shell you are already in. Backend-neutral — under tmux that is the tmux session, under herdr the workspace. `--peek` remains the one-shot form, and additionally skips hooks.
- The herdr plugin's adoption prompt is raised as a **herdr notification**, not only written to the hook's stderr — which goes to `herdr plugin log list` and nowhere a person looks.
- Sessions now **name the window they create** after the worktree — a herdr tab label, a tmux window name. Previously nothing set one, so ghostty and cmux titled the window after the running process, showing `grove` or the whole `grove to <name>` command line.

Verified end to end against herdr 0.8.0 and 0.9.1: create, list, switch, rename, remove, `grove open` with a session command, directory drift correction, agent state, named sessions, and the plugin's hooks all round-trip correctly, and `grove ls` stays around 50ms with the herdr backend active. CI runs the same validation suite (`scripts/validate-herdr.sh`) against a pinned headless herdr.

### Changed
- Session handling moved behind a backend-neutral `internal/mux` abstraction. No behavior change under tmux; `[tmux] mode`, `on_switch`, and `control_mode` keep working (`control_mode` is tmux-only and ignored by herdr).
- Under herdr, `grove open` with `[session] popup = true` falls back to a full-window workspace switch — herdr has no popup placement grove can use.
- Under herdr with shell integration, grove focuses the target workspace before printing its `Run: herdr` hint, so running the hint lands there instead of on whatever workspace herdr last had focused.
- The `grove ls` session column is **named after the active backend** (`TMUX`, `HERDR`, or `SESSION`) instead of always reading `TMUX`. Under herdr its values are `active` / `open` rather than `attached` / `detached`: herdr's focus is a single server-wide "current workspace" that stays set with no client attached, so it cannot say whether anyone is looking. The same values appear in the `session` field of `grove ls --json` / `grove here --json` (renamed from `tmux` — see the upgrade note) and on the dashboard's badges.
- **Grove never calls `herdr workspace create`**, nor `worktree create` / `worktree remove`. Every session goes through `herdr worktree open`, which adopts an existing checkout; for the repository's own checkout herdr answers by opening its parent workspace — the one its sidebar groups the project's worktrees under — so `grove to root` lands there.
- `mux.Index` ignores checkout paths that no longer exist on disk. herdr never updates a workspace's recorded checkout, so after `grove rename` a stale path could shadow the workspace of whatever worktree later occupied it.
- `grove doctor` ends a failing run with a numbered **"action required"** list that repeats every failed required check in one place, instead of a bare "some checks failed — see above" pointing back into the scroll. Informational checks (tmux, GitHub CLI, Docker availability) stay inline-only.
- `grove doctor --fix` re-evaluates each check it fixed, so the report and the closing summary reflect the **post-fix** state — a run that repaired everything now ends green instead of counting the just-fixed findings as failures.
- The one-time config-layout upgrade notice now points directly at `grove doctor --fix` and names the doctor check it corresponds to ("Config symlinks"), so the notice and the doctor report are recognizably about the same thing.
- **`[plugins.docker.external.agent] export_git_metadata`** opts an agent stack slot into `GROVE_SLOT_GIT_SHA` / `GROVE_SLOT_GIT_BRANCH` exports, resolved host-side from the slot's worktree path — the consumer can't compute this itself, since mise evaluates per-directory rather than per-slot and a linked worktree's `.git` file points outside the container's mount. Off by default (the two git lookups run on every agent-stack compose command for the slot — up, down, run, exec — not just start, since compose re-interpolates the template each time); a resolution failure warns and degrades to empty rather than failing stack start.
- `grove here --check-mount --require-current` exits with a distinct code (`13`, `MountCheckMismatch`) when the current worktree isn't the one the stack's env file is configured for — a pre-test guard for "am I even in the worktree this stack serves?", separate from the env-vs-container `MountDrift` (`12`) check. It fails closed the same way when the configured worktree can't be resolved at all (env var unset, or the worktree manager errored) — a guard that can't tell which worktree the stack serves must not silently pass.

### Fixed
- `grove here --check-mount`'s header no longer reads as a verdict before any comparison has run. It printed `Mount drift — '<worktree>'` unconditionally, so standing in a worktree the stack wasn't configured for showed "Mount drift" followed several lines later by a clean report — it now reads `Mount check — '<worktree>'`.
- `grove here --check-mount` now notes when the worktree you're standing in differs from the one the stack's env file is configured for (`note: you are in 'X'; the stack is configured for 'Y'`), instead of silently reporting a clean bill of health about a worktree you aren't in. Exit code is unaffected unless `--require-current` is also passed.
- `grove repair` no longer flags a sibling project's own root session (e.g. a "grove-web" session, matching prefix "grove-") as an orphan of this project when the trimmed remainder is the reserved name "root" — a real worktree of this project can never produce that session name (#116).
- Agent-stack template failures name the actual problem instead of an opaque compose error. `docs/CONFIGURATION_REFERENCE.md` now documents exactly which variables an agent compose template may interpolate (`<env_var>`; `AGENT_SLOT` when a slot is in use; and, opt-in, the `GROVE_SLOT_GIT_*` pair), and when `grove up --isolated` fails after compose warns a template variable is unset, the error now names the unset variable(s) plus the variable names grove exported, rather than leaving the user to trace `invalid spec: :/app:delegated: empty section between colons` back to a template typo.
- **Agent slot occupancy is now scoped to the shared compose stack, not the calling grove project (#147).** When `[plugins.docker.external] path` is mounted by more than one grove project (e.g. the stack repo itself and an app repo nested inside it), each project used to track slots 1..max_slots purely from its own `.slots.json` and had no way to see the other's allocations — `grove up` could hand out a slot another project's stack already occupied, surfacing as an opaque `container name already in use` daemon error (or silent double-occupancy when the template doesn't pin `container_name`), and `grove down --slot N` couldn't clean it up. Grove now checks running containers at the resolved stack path (via the `com.docker.compose.project.working_dir` label) before allocating a slot and skips ones a different compose project already holds; if a race still produces a container-name conflict on `docker compose up`, the error now names the compose project holding the slot instead of passing through the raw daemon error. `grove ps` does the same reconciliation and reports a foreign-held slot as `held by <compose-project>` rather than attributing it to a worktree in the current project.

## [0.10.0] - 2026-07-22

> **Upgrading:** Shell integration is now **version 9** — re-source your shell (`grove setup` / `eval "$(grove install zsh)"`) or `grove doctor` will nag. Two behavior changes to know about. **First:** `.grove/config.toml` is committable now (and should be committed — it's the shared project config). Older grove git-ignored it; the first command you run in an existing repo migrates the exclude file automatically and prints a one-time notice. Worktrees no longer receive per-worktree config symlinks — config always resolves from the main worktree — and `grove doctor` lists any legacy symlinks with exact cleanup commands. **Second:** hooks.toml actions marked `required` / `on_failure = "fail"` now genuinely abort the operation (create, switch, remove — CLI and dashboard alike). Everything else is drop-in.

### Security
- Hook command injection closed across **every** sink: command hooks spliced `{{.branch}}` — attacker-influenced via `grove fetch pr/<n>` — literally into `sh -c`, and the same value reached `docker:compose` / `docker:exec` handlers inside `bash -cil`. Values now travel by environment reference (into the container as `-e KEY=VALUE`), never spliced. The reference rewriter is quote-context-aware and models nested shell contexts — command substitution, POSIX arithmetic (`$(( … ))`, which broke on dash), backticks, and heredocs — so bare, double-, and single-quoted tokens all expand correctly (`pkill -f '{{.worktree}}'` works again) and none can execute, anywhere.
- `state.json` — and every atomic file write — respects the process umask again: an explicit chmod in the write path made grove's state world-readable `0644` on hosts running `umask 077`.

### Fixed
- `Manager.Move` now validates the new worktree name's characters (not just non-emptiness), so any future caller — not just `grove rename` — rejects names like `a/b`, `-foo`, or `foo bar` before touching git.
- State no longer fragments per worktree: `.grove` (state *and* config) resolves via git's common dir from any worktree or subdirectory, so `grove new`/`rm`/`last` run inside a worktree stopped reading and writing a phantom `state.json`. Config **writes** anchor there too — `grove config set` and the TUI settings editor from a linked worktree previously materialized a private, silently diverging config copy.
- `grove rm`/`to`/`rename` can no longer hit the wrong worktree: resolution uses precedence tiers (name → directory → branch) so a branch name can't shadow the worktree you actually named; plain `grove rm` never escalates to `os.RemoveAll` (that now requires `--force`), and a git-locked worktree is never force-deleted.
- Worktrees are born clean on fresh clones too: grove's machine-local files are recorded in `$GIT_COMMON_DIR/info/exclude` during worktree bootstrap, not just `grove init`.
- `grove graft` no longer panics on short SHAs; `grove diff --stat` no longer reports zero changes; `grove fork` skips the network fetch that could silently move the forked base; `grove fetch pr/<n>`, `grove new --from-branch`, and the dashboard create-from-base flow fast-forward a stale local branch to the remote tip instead of building the worktree from a stale commit.
- Switch flow: `grove last` behaves exactly like `grove to` (dirty handling, pre/post-switch hooks, `--json` emitted before any tmux relocation); switching to the worktree you're already in is a clean no-op; **any** aborted switch — a required pre- *or* post-switch hook failure, or a tmux error — pops its auto-stash back and records `last_worktree`/`last_accessed` only once the switch actually commits, instead of swallowing your changes for a switch that never happened. Switch hooks receive the resolved worktree short name as `{{.worktree}}`, not the raw argument (which may have matched by branch).
- Hooks: documented `pre_switch`/`post_switch`/`pre_create` recipes actually run; `pre_create` receives the branch the worktree will really be created on (not the raw `--branch`, empty in the default/`--from-branch`/`--mirror` flows); `{{.worktree_full}}` is the real directory name under custom `[naming]` patterns; command actions without `working_dir` — including `[[overrides]]` `extra_run` — run from the main worktree on `pre_create`/`post_remove` (the "new" path is guaranteed absent exactly there); hook output can no longer corrupt `grove new --json` stdout or the dashboard alt screen.
- `grove rm`/`grove trim` resolve their hooks.toml from the main worktree, not the current directory, so running them from inside another worktree can't execute that worktree's local hooks.
- `grove adopt` run from a subdirectory registers the worktree root, not the subdirectory (which previously became a bogus state entry).
- `grove sync --json` emits the result document (with the skip reason) before exiting non-zero — error paths previously produced empty stdout.
- Config layering: partial `[plugins.docker.external]` and `[…external.agent]` overrides merge field-by-field instead of wiping the section, and merging never mutates the underlying config layers.
- TUI ↔ CLI parity: dashboard deletes fire the same hooks.toml pre_remove **and post_remove** actions as `grove rm` (with `{{.main_path}}` set, so a `working_dir="main"` cleanup runs in the project root rather than a root-anchored path), honor required-hook aborts, and run docker slot teardown; dashboard creates fire the `pre_create` gate before creating; dashboard **forks** run the full bootstrap (excludes, SetupFiles, plugin + config post_create) instead of registering state and tmux only; plugin/docker output is captured off the alt screen instead of corrupting it. Bulk delete marks dirty candidates and counts them before the single confirm; list refreshes keep an active filter; esc clears a filter before quitting.
- Durability and races: state writes fsync before the atomic rename; docker slot reads happen under the file lock; the worktree manager's lazy caches are race-free under `go test -race`.
- Fewer subprocess spawns on `ls`, `here`, and the update check.
- The dashboard no longer spawns git to re-discover `.grove` on every refresh: TUI config loads anchor at the already-resolved project root instead of walking up from the cwd (#142) — which also guarantees the dashboard reads the project it was launched for, not whatever project the cwd happens to be in.

### Added
- Self-healing upgrade path: every command migrates a legacy exclude file, rekeys the main worktree's state entry from `"main"` to `"root"` (so upgraded repos stop silently missing root lookups), and shows the config-layout notice **once** — now keyed on the legacy per-worktree config symlinks a real upgrader actually carries, so it reaches them rather than only mid-development builds. `grove doctor` flags those symlinks with exact removal commands; `grove init` nudges `git add .grove && git commit`.
- `grove fork` validates worktree names like every other creation path — `grove fork root` is rejected instead of colliding with the main worktree's reserved state and tmux keys.
- `AGENTS.md` gained a config-layout upgrade section, and `docs/AGENT_GUIDE.md` a full walkthrough for agents assisting the upgrade (including the verbatim notice text for stderr pattern-matching).

### Changed
- Docker auto-start after worktree creation is one explicit knob shared by every surface: `plugins.docker.auto_up = true` opts in for `grove new` **and** the dashboard create flow (which previously never auto-started, #141), and agent stacks no longer flip it on implicitly — set `auto_up = true` to keep that behavior.
- The shell wrapper's capture path explicitly clears an inherited `GROVE_CD_FILE` (`ShellVersion` 7 → 9), and the binary — including the dashboard's switch handoff — now requires that file to already exist before writing (the wrapper `mktemp`s it), so a stale value leaked into a tmux pane from an `issues`/`prs` session no longer resurrects a dead temp file — directory switching falls through to the stdout `cd:` line instead of silently breaking.
- `git rev-parse --git-common-dir` is memoized per process, collapsing the duplicate resolutions each command previously spawned.
- Release workflow hardened (`set -euo pipefail`, verified downloads, non-empty tarball checks) and the Homebrew formula license corrected to **Apache-2.0** (template and published formula — companion tap PR).
- The audit trail for all of the above lives in [`AUDIT.md`](AUDIT.md) (findings `B1`–`B38`, `P*`, `D*`, review items `R1`–`R24`, and the third-pass review `R25`–`R40`).

### Fixed (third review pass)
- The `"main"`→`"root"` state rekey (and the timestamp backfill) now actually **persists**: `save()` migrates the on-disk state before rebasing tracked mutations onto it, so upgraded repos no longer silently revert to the legacy key on the first write (which froze the root's access time and made every later root lookup miss); a half-applied rekey from an affected build (duplicate `"main"` + `"root"` root entries) is cleaned up on load.
- An aborted switch pops exactly the auto-stash it created (targeted by SHA) instead of whatever sits at `stash@{0}`, so a hook that pushes its own stash can no longer swap its stash for yours; and the commit point moved after the tmux client switch, so a failed `switch-client` also rolls back — stash restored, `last_worktree`/access time untouched.
- Self-switch (`grove to <current>`) still cd's back to the worktree root from a subdirectory and creates/attaches the tmux session when run outside tmux — the no-op shortcut no longer drops the epilogue.
- Hook interpolation: `<<` inside double quotes is no longer treated as a heredoc, a subshell/case `)` inside `$( )` no longer desyncs the quoting context (both previously degraded values with spaces to word-splitting — never injection), `\{{.var}}` substitutes instead of emitting the token literally, and `$'…'` ANSI-C strings keep their escape semantics across a spliced value.
- The locked-worktree guard works on Git 2.30–2.35 too: lock state is read from the worktree's on-disk `locked` marker, not just the porcelain attribute git only emits since 2.36.
- Dashboard fork surfaces bootstrap failures (warning toast) instead of an unconditional success; dashboard create skips docker auto-up and the tmux session after a failed bootstrap, matching the CLI; dashboard delete removes the branch before `post_remove` hooks (CLI order) and aborts before any hook when the worktree can't be resolved; the TUI's output capture is panic-safe and bounded, so a backgrounded child can't hang an operation.
- Atomic-write temp files (`.grove/*.tmp-*`) are covered by the managed exclude block, so a crash-leaked temp can't make the main worktree read dirty again.
- The "wasn't created by grove" drift notice no longer misfires from a worktree subdirectory; the numeric worktree chooser rejects trailing-garbage input (`2abc`); the release tarball download retries transient failures; the bash wrapper gained real behavioral test coverage (previously zsh-only).

## [0.9.0] - 2026-07-16

> **Upgrading:** Shell integration is now **version 7** — re-source your shell (`grove setup` / `eval "$(grove install zsh)"`) or `grove doctor` will nag. Two behavior changes: the `w` alias is now **opt-in** (run `grove setup --alias` to keep it; the `alias` config key is gone and silently ignored if present), and interactive bare `grove` outside a project now prints a diagnosis and exits 10 instead of showing help. Everything else is drop-in.

### Fixed
- Bare `grove` in a directory outside any git repository no longer false-positives on the
  global `~/.grove` dir (debug logs, update-check cache) and launches the TUI against a
  non-repo. `FindRoot` never walks outside a git work tree, and interactive bare `grove`
  outside a project now prints the same "not a grove project" diagnosis as other commands
  (exit 10) instead of a raw doubly-wrapped git error with leaked terminal escape
  sequences (#138).
- Shell integration survives rc re-sourcing: the binary resolver now uses function-immune
  lookups (`whence -p` in zsh, `type -P` in bash) so a second `eval "$(grove install …)"`
  no longer resolves the previously-defined `grove()` wrapper function and permanently
  trips the recursion guard (`ShellVersion` bumped to 7 — re-source your shell) (#137).
- zsh integration sourced before `compinit` no longer errors with `command not found:
  compdef` at shell startup — completion registration is guarded and degrades to no tab
  completion (place the eval line after `compinit` for completion to register). README no
  longer claims Homebrew ships static completions; completions come from the shell
  integration line.

### Changed
- The `w` shorthand is now **opt-in**: `grove install <shell> --alias[=name]` (bare
  `--alias` means `w`), plumbed through `grove setup --alias`. The integration no longer
  claims `w` (which shadows the standard `w(1)` command) by default, and the unused
  per-project `alias` config field was removed — it was never read by the generator and a
  project config can't drive a shell-wide alias.
- `grove setup` is self-healing: it migrates a deprecated `eval "$(grove init …)"` line or
  an out-of-date `eval "$(grove install …)"` variant in place (keeping the rest of the rc
  file untouched) instead of only warning, so rc files never need hand-editing.
- The `grove-worktree-management` Claude Code plugin now ships from the shared
  [`lost-in-the/plugins`](https://github.com/lost-in-the/plugins) marketplace suite instead of
  this repo's own root marketplace. The suite references the skill via a `git-subdir` source,
  so installs fetch only `skills/grove-worktree-management/` (~80 KB) rather than caching the
  entire repo (~4 MB). The repo-root `.claude-plugin/` is removed; the plugin manifest now
  lives at `skills/grove-worktree-management/.claude-plugin/plugin.json` (the plugin root).
  New install: `/plugin marketplace add lost-in-the/plugins` then
  `/plugin install grove-plugin@lost-in-the-plugins`.
- The skill gained a **Version Preflight** step (run `grove version` + `grove --check-update`,
  operate only against the installed version) so agents on an older grove don't invoke commands
  or flags their binary lacks, and surface available updates to the user.

## [0.8.0] - 2026-07-09

> **Upgrading:** One breaking change — standalone `docker-compose` (Compose v1) support was removed; the docker plugin now requires the `docker` CLI with Compose v2 (#107). Otherwise drop-in: shell integration is unchanged, so no re-source is needed. Highlights: grove now ships as a **Claude Code plugin**, `[naming] pattern` controls worktree directory names (#104), and `grove to/new --no-tmux` land (#106). `grove last` on a fresh project is now a graceful no-op (exit 0) instead of an error (#132).

### Fixed (2026-07 repo audit — issues #109–#123)
- TUI create wizard: the typed new-branch name and the selected fork base are now actually used — previously `git worktree add -b <worktreeName>` ran from HEAD regardless of what the confirm screen showed (#109).
- TUI dashboard: `grove prs`/`grove issues` entry points now populate worktree badges and the "worktree exists" prompt; PR/issue detail no longer shows stale content after filtering; cancelled WIP checks can't corrupt the next overlay; the config overlay's save confirmation works instead of silently discarding on esc; the rename overlay validates names like create/fork (#110).
- `grove fetch` (and the `prs`/`issues` CLI path) runs the full worktree bootstrap — config symlink, state, hooks, Docker — instead of a bare `git worktree add` (#112).
- `grove last` recreates the tmux session instead of failing when it's gone; `down`/`logs`/`restart`/`up` resolve the worktree root via git instead of the cwd basename; `grove config --global` shows global values, not mislabeled merged config; `adopt` rejects repos that aren't worktrees of the current project; `ls --json` aggregates container statuses from all providers; `new --mirror` creates the documented `env/{name}` branch; `open` no longer prints a raw `cd:` directive without shell integration; `to`'s drift-reset handles single-quoted paths (#113).
- `grove fork --json` emits clean JSON (human output moved off stdout); `grove trim` fires the same pre/post-remove hooks as `rm` (Docker teardown included); `grove init --with-*` honors the naming pattern and registers state/hooks (#114).
- `grove rm` can no longer validate one worktree and remove another: `Remove` resolves names with the same matcher as `Find`, and `[protection]` is checked against the resolved name too (#115, #116).
- tmux operations use exact-match session targets, so `grove-foo` can't kill/attach `grove-foo-bar`; `grove repair` confirms each orphan session kill individually (#116).
- Layered config no longer resets explicit settings: a project/local file that omits a key no longer overrides an earlier layer's value with the default (#117).
- Concurrent grove processes no longer resurrect removed worktrees or clobber `LastWorktree` in state.json; `FindRoot` resolves symlinked cwds (macOS `/tmp`, `/var`) so the git-root boundary holds; linked worktrees discover the main worktree's `hooks.toml` instead of silently skipping project hooks; compose detection matches all four compose filenames (#118).
- `grove browse` PR lookup works again: the tracker called `gh pr view` with a nonexistent `--head` flag and always fell back to the compare page (#119).
- Update check actually persists its cache (the fire-and-forget goroutine died with the process), and failed/timed-out checks record the attempt so offline hosts don't block 300ms on every command (#119).
- Shell integration: `grove new` output is captured by the zsh/bash wrappers so its `cd:` directive is honored (`ShellVersion` bumped to 6 — re-source your shell); stale duplicate `shell/` wrappers are no longer shipped in release archives (#121).
- Docs realigned with the code across command specs, agent guides, and configuration/plugin/data-flow references — removed nonexistent flags and hooks, corrected defaults and placeholders (#111, #122, #123).

### Performance (2026-07 repo audit)
- `grove ls` and status displays stay within the <500ms budget in external Docker mode (300ms status timeout instead of 3s probe timeout); cold worktree listing no longer runs `git worktree list --porcelain` three times; `GetStatus` no longer double-execs `git rev-parse @{upstream}`; `grove here -q`/`--check-mount` skip enrichment they never display (#120).

### Removed
- Standalone `docker-compose` (Compose v1) support. The docker plugin now requires the `docker` CLI with Compose v2. The v1 fallback only accepted a single `--env-file`, silently bypassing the `.env` layering fix from #98 (v1 has been EOL since mid-2023) (closes #107).

### Added
- Grove now ships as a **Claude Code plugin**. The repo is its own single-plugin marketplace (`.claude-plugin/plugin.json` + `marketplace.json`, `source: "./"`), distributing the existing `grove-worktree-management` skill so agents can install grove guidance with `/plugin marketplace add lost-in-the/grove` then `/plugin install grove-plugin@grove-plugins`. Skill helper scripts are referenced via `${CLAUDE_PLUGIN_ROOT}` so they resolve from the installed plugin cache. See [README → Claude Code plugin](README.md#claude-code-plugin).
- `grove to --no-tmux` and `grove new --no-tmux` — per-invocation tmux suppression (no session creation, switch, or attach) without the isolated-Docker coupling of `GROVE_AGENT_MODE`. Hooks and Docker still run (closes #106).
- `[naming] pattern` now actually controls worktree directory names. Placeholders `{project}` and `{name}` (each required exactly once, literals limited to `[A-Za-z0-9._-]`), default `{project}-{name}`. Loaded via standard config layering (global → project → `config.local.toml`); short-name display, lookup, rename, adopt, and TUI create previews all honor the pattern. Invalid patterns warn on stderr and fall back to the default. Tmux session names intentionally keep the canonical `{project}-{name}` form. Previously the key was parsed and displayed but never applied (closes #104).

### Fixed
- `grove last` no longer errors on a fresh project: with no in-project `last_worktree`, it prints a graceful hint and exits 0 instead of chasing a stale cross-project session from the global `~/.config/grove/last_session` file, and `--json` emits a valid object (`{"switch_to":"","message":…}`) on that path. Also fixed `TestGetLastSession` writing `test-last-session` into the real user's global grove state (the test now isolates `HOME`) (#132).
- Command-reference documentation realigned with the code: `grove browse` is documented as implemented (it was wrongly listed as "not implemented"); the phantom `grove run` token was removed from the shell wrappers and docs; missing shell completions (`adopt`, `agent-help`, `browse`, `context`, `rename`) and command aliases (`fork` → `fo`, `new` → `n`) were added; and the bundled skill's `pr_review.py` no longer passes a nonexistent `grove fetch --repo` flag.
- Documented per-directory trust tools (mise, direnv) in the hooks reference, including why the untrusted-config errors appear and the security tradeoff of pre-trusting fetched third-party code.
- `grove to --peek` no longer relocates the caller's tmux client. Peek now skips tmux entirely (session creation, `switch-client`, and attach) in addition to hooks, matching its documented "observational" intent (closes #105).

## [0.7.1] - 2026-05-11

> **Upgrading:** No breaking changes. New surface added for adopting existing branches into worktrees, auditing per-worktree provisioning, and detecting Docker bind-mount drift. One latent bug fix for projects using `env_file` set to anything other than `.env`.

### Added
- `grove new --from-branch <branch>` — adopts an existing local or remote branch into a new worktree without creating a new branch (calls `git worktree add <path> <branch>`). Mutually exclusive with `--from`, `--branch`, and `--mirror`. Git's "branch already checked out" guardrail still fires when the branch is in use elsewhere (closes #95).
- `grove new --dirty` — when paired with `--from-branch`, transfers `git diff HEAD` (working tree + staged tracked changes) from the current worktree into the new one via `git apply`. Untracked files are intentionally excluded. Transferred changes land as unstaged in the destination; re-stage manually if needed. A patch that fails to apply (conflict, etc.) emits a warning rather than aborting — the new worktree is intact and the source is unmodified.
- `grove doctor <worktree>` — audits one existing worktree's `copy_files` / `symlink_files` / `symlink_dirs` entries against the project config. Classifies each entry as `ok`, `missing`, or `override` (user has replaced the configured type with something else). Read-only without `--fix` (closes #96).
- `grove doctor --all` — runs the per-worktree audit against every registered worktree.
- `grove doctor <worktree> --fix` (and `--all --fix`) — restores `missing` entries by copying or symlinking from the main worktree, matching the configured action type. Override entries are left untouched so user customizations aren't silently reverted.
- `grove here --check-mount` — compares the env-configured worktree (the path written to `env_file` by grove's external Docker mode) against each running container's actual bind-mount source. Exits non-zero (code `12` / `MountDrift`) when they disagree on any service, with a clear `Restart needed — run grove up to apply` hint. Use to script pre-test guards or CI pre-checks ("did anyone forget to grove up after switching?") (closes #97).
- `[plugins.docker.external].mount_dest` config option (default `/app`) — container path that grove inspects for the bind-mount source when checking drift. Override for projects whose source lives at a different container path (e.g. `/srv/app`, `/workspace`).

### Fixed
- `[plugins.docker.external] env_file` set to a non-default file (e.g. `.env.local`) no longer shadows the project's `.env` for compose interpolation. Grove now passes both `--env-file .env --env-file <configured>` when `.env` is present alongside, matching developer intuition (defaults from `.env`, per-worktree overrides from the configured file). Previously, variables defined only in `.env` would silently become blank during interpolation (issue #98).

## [0.7.0] - 2026-05-11

> **Upgrading:** No breaking config changes — all new fields have defaults and existing configs continue to work. Docker users should run `grove doctor` to surface host install commands that should now be `docker:compose` hooks (`grove doctor --fix` rewrites them automatically). See "Behavior changes" and "Migration / consumer-side" below.

### Behavior changes (read before upgrading)

- **`grove here --json`, `grove ls --json`, and `grove ps --json` field names changed to snake_case for consistency with `grove context --json`.** Scripts parsing these outputs need to update field-name lookups: `fullName → full_name` (here, ls), `agentSlot → agent_slot`, `agentURL → agent_url`, `shortHash → short_hash` (here), `composeProject → compose_project` (ps).
- **Post-create hook ordering inverted.** Plugin Go hooks now fire BEFORE config-driven hooks in `.grove/hooks.toml` (so containers are up by the time user setup commands run). Pre-existing hook setups that rely on the old ordering may need verification.
- **`grove test` defaults to `--no-deps`.** Tests that rely on `depends_on` services starting must opt in via `[test] include_deps = true` in `.grove/config.toml` or pass `--with-deps`.
- **External compose path resolution changed.** Relative paths in `[plugins.docker.external] path` resolve against the directory containing `.grove/`, not grove's CWD.
- **`grove up`/`grove ps` honor `non_blocking_services`.** A stack where only non-blocking services have exited cleanly is now treated as `up`, not `degraded`, and `grove up` no longer exits non-zero in that case.

### Added
- `grove adopt [path]` command — bootstraps a git worktree that grove doesn't know about (config symlink, state registration, post-create hooks).
- `grove context` command — prints full worktree context (branch, commit, remote tracking/sync, status, stash count, recent commits) for CLI/scripting use; `--json` flag emits structured machine-readable output (closes #16). JSON includes `has_remote` boolean to distinguish "no remote" from "remote, in sync" (0/0 ahead/behind).
- `grove repair` lifecycle command for fixing common worktree-state issues.
- `grove doctor --fix` rewrites flagged host install commands to `docker:compose` hooks in place.
- `grove doctor` Tier-2 "Worktree registration" check — reports drifted worktrees with a `grove adopt` hint. `doctor` now lists configured non-blocking services for external compose stacks and `stat()`s every entry in `copy_files`/`symlink_files`/`symlink_dirs`, surfacing typos that previously failed silently.
- Drift detection — running any grove command from a worktree not in `state.json` prints a non-fatal warning suggesting `grove adopt`.
- New hook action types `docker:compose` and `docker:exec` for routing config-driven hooks into containers (see `docs/CONFIGURATION_REFERENCE.md`). Action type names use a `pluginname:action` namespace convention.
- Pluggable hook action handler registry — plugins can register custom action types via `hooks.RegisterActionHandler` (idempotent, last-write-wins). See `docs/PLUGIN_DEVELOPMENT.md`.
- `grove init` now picks between `auto` (preview + confirm) and `walkthrough` (step-by-step) modes when running interactively. New flags: `--auto`, `--walkthrough`, `--yes`. Non-TTY behavior preserved as silent auto.
- Docker-aware project detection: when a compose file is present alongside Rails/Node/Python markers, install commands (`bundle install`, `npm install`, `pip install`) are auto-generated as `docker:compose` hooks instead of host commands. Service name inferred from `docker-compose.yml` (single service used, or first non-infra service). Dockerfile-only projects (no compose file) keep host commands and emit a manual-setup note rather than generating broken compose hooks.
- `grove doctor` detects host install commands inside a Docker project and stray `.grove/.grove-backup/` directories.
- Per-developer config overlay at `.grove/config.local.toml` (gitignored). Overrides values from the committed `.grove/config.toml` for individual developers — e.g., `[tmux] mode = "off"` for someone who prefers no tmux without changing team defaults. Precedence: defaults → global → `.grove/config.toml` → `.grove/config.local.toml` → env vars (closes #79).
- Optional update-available notification on command exit when a newer grove release is published (closes #35). Checks at most once per 24 hours, in a detached background process — never blocks command execution. Suppressed in CI, non-TTY contexts, and when `NO_UPDATE_NOTIFIER`, `GROVE_NO_UPDATE_NOTIFIER`, `GROVE_AGENT_MODE`, or `GROVE_NONINTERACTIVE` env vars are set, or when `--no-update-notifier` is passed. Use `--check-update` to force a synchronous check at any time.
- TUI shows a passive `↑ X.Y.Z → X.Y+1.Z press u` footer badge when a newer grove release is available, plus a richer modal (opened via `u`) showing all install methods (Brew, Go install, binary) and the changelog link (issue #77, PR #82). Reuses the existing `~/.grove/update-check.json` cache. Same opt-outs as the CLI box.
- `grove version` output now appends `(update available: X.Y.Z)` when a newer release is cached. Suppressed in non-TTY contexts and when update-notifier opt-outs are set.
- `[test]` config: `include_deps` (bool, default false) and `bind_mount` (string) — control `compose run` dependency resolution and worktree bind-mount path.
- `grove test --with-deps` and `--bind` flags — per-invocation overrides of `[test]` config.
- `[plugins.docker.external]` config: `non_blocking_services` — services allowed to exit (one-shot init, etc.) without marking the stack unhealthy.
- `[plugins.docker.external] env_file` config option — grove writes the configured env-var assignment additively to the named env file (appending or updating only the configured key).
- `[plugins.docker.external.agent] template_overlays` — multi-template overlay support, replacing the single-template-file limitation.
- `COMPOSE_PROJECT_NAME` and the configured `[plugins.docker.external] env_var` are now exported into agent worktree shells, so slot-routing tooling can target the correct container without manual wiring.
- `grove trim` accepts `prune` as an alias for git-flavored discoverability (issue #10).
- `symlink_files` documented in top-level README and CONFIGURATION_REFERENCE alongside `symlink_dirs`.
- README beta notice, edge install path (`go install ...@main`), and per-install-method update guidance (issue #11).
- TUI branch selector now includes remote-only branches; selecting a remote-only branch fetches from origin automatically.

### Changed
- **Performance:** TUI dashboard loads worktrees substantially faster on large projects. `tui.FetchWorktrees` ~6.7s → ~2.4s on a 38-worktree project; `grove which`/`grove here` ~2.5s → <0.2s. Commit-count and stash-count metrics now load asynchronously after first paint, with a generation counter to drop stale results from superseded fetches (#85).
- Hook execution order on worktree create: plugin Go hooks now fire **before** config-driven `[[hooks.post_create]]` so containers are up by the time user setup commands run. This removes a workaround in the `docker:compose` handler and lets `mode = "exec"` work without a stealth `compose up`.
- `grove trim`/`grove repair` confirmation prompts now respond to Ctrl+C and ESC instead of hanging on raw `fmt.Scanln` (issue #17). `trim` keeps its literal "yes" guard and continues to support scripted `echo yes | grove trim`.
- Update notification now uses contextual labels: `Run:` for shell commands (Brew, `go install`), `Download:` for the binary URL fallback. Previously rendered `Run: Visit https://...` which read awkwardly.
- When `grove test` exits non-zero with a connection-refused or DNS error (e.g. "connection refused", "no such host") and the user has not opted into `include_deps`, grove appends a hint pointing at `--with-deps` and `[test] include_deps = true`.
- `TestConfig.IncludeDeps` is now `*bool` so a project-level `false` can override a global `true`.
- `BootstrapWorktree` extracted from `setupCreatedWorktree` so `grove new` and `grove adopt` share the same post-`git worktree add` sequence.
- `grove adopt` strips the project prefix from directory names (e.g., `myproj-feature` → `feature`) so adopted worktrees match grove's naming convention.
- Service-health probe timeout raised from 1s to 3s to tolerate slow systems.
- Compose `--env-file` is now honored when reading the active-worktree env var (previously hardcoded to `.env`).
- Worktree ages now reflect real timestamps (no more "9999 days").
- `docs/COMMAND_SPECIFICATIONS.md` clarifies `grove context` exit codes: exit 10 only when the command runs outside any grove project; exit 1 when in a grove project but the current directory is not a registered worktree.

### Fixed
- TUI update-available opt-outs now also gate the Skip flow for full parity with the CLI box (issue #84, PR #83). Previously the Skip-cache gate didn't honor every documented opt-out env var.
- Agent docker strategy now applies the same error translation as local and external strategies — dependency-failure rewrites and `--with-deps` hints now surface for users on the agent strategy (closes #72).
- `teeBuffer` (Docker compose stderr capture) now correctly caps single writes larger than the 8KB sliding window — the previous path stored the full oversized chunk before trimming, briefly exceeding the cap.
- `grove test` translates `compose run` "service didn't complete successfully" errors into actionable grove-styled messages.
- `grove up` no longer silently swallows compose-up failures when the post-up health probe returns no statuses.
- `grove up` skips the post-up health probe when compose-up succeeded (previously paid up to 1s on every successful run).
- `grove rm --force` now actually forces removal via a 3-tier fallback and succeeds on worktrees containing non-empty untracked directories (e.g. `node_modules` left by a post-create hook). When git's own `worktree remove --force` refuses, grove falls back to removing the directory itself and pruning git's metadata (issues #24, #28).
- `Manager.Remove` refuses to remove the main worktree as a defense-in-depth backstop for the new `os.RemoveAll` fallback.
- `bundle install`/`npm install` post-create hooks no longer fail on the host for Docker-based dev stacks (issue #28).
- `grove trim` no longer reports "9999 days since last access" for worktrees missing state. `grove init` now stamps `created_at`/`last_accessed_at` on the main worktree, and `trim` falls back to the worktree's HEAD commit time (or "last access unknown") when no state timestamp is available (issue #9).
- State load backfills zero-valued `created_at`/`last_accessed_at` timestamps on worktrees from earlier versions, so upgraders no longer see lingering `"0001-01-01T00:00:00Z"` in their `state.json`.
- `grove adopt` refuses to "adopt" the main worktree (it is always registered).
- `grove adopt` errors out on detached HEAD instead of storing the literal `"HEAD"` as a branch name.
- Post-create hook execution failures are now logged to grove's debug log (previously discarded silently).
- `docs/COMMAND_SPECIFICATIONS.md` `grove init` section now documents the actual command (it had been showing `grove install <shell>` content). New init flags (`--auto`, `--walkthrough`, `--yes`) and Docker-aware install routing are now discoverable from the spec, the Docker plugin README, and the agent guide.
- `docs/TUI.md` keybind reference now includes `v` (view-mode toggle) and `u` (update modal).
- `grove rm` now clears `LastWorktree` in state.json when removing the worktree it points at, so `grove last` no longer returns a removed name.
- `IsWorktreeInState` resolves symlinks on both the stored path and the caller's path, so drift detection remains correct when state.json was written before symlink-aware path normalization.

### Migration / consumer-side

Downstream consumers integrating with grove via `.grove/config.toml` or `.grove/hooks.toml` should review the following after upgrading:

1. **Audit `.grove/hooks.toml` for host install commands on Dockerized stacks.** Hooks of `type = "command"` running things like `bundle install` or `npm install` against a project that uses Docker-based development should migrate to `type = "docker:compose"`. Run `grove doctor --fix` to apply the migration automatically.
2. **Bump downstream version pins** if you have tooling that gates on grove's version (e.g. a `MIN_VERSION` check in setup scripts) — bump to `0.7.0` once this release ships.
3. **Slot-routing tooling can now consume grove-emitted env vars.** Grove now exports `COMPOSE_PROJECT_NAME` and the configured `[plugins.docker.external] env_var` into agent worktree shells. Consumer-side binstubs and dev helpers that need to target the right container in agent worktrees can read these directly instead of inferring them.
4. **Discard manual env-file copy hooks.** If a consumer was copying an env file from parent to child via a `[[hooks.post_create]]` of `type = "copy"`, the new `[plugins.docker.external] env_file` config option supersedes that. Grove writes the configured env-var assignment additively (appending or updating only the configured key), so it doesn't propagate parent-worktree values into children incorrectly.
5. **Run `grove doctor` post-upgrade.** Doctor now `stat()`s every entry in `copy_files`/`symlink_files`/`symlink_dirs`, surfacing typos that previously failed silently.
6. **Update consumer-facing docs/skills** that reference older grove behavior (no `COMPOSE_PROJECT_NAME` export, single-template-file limit, no `--fix`, no `prune` alias, no slot-aware exports). The behaviors above are all new in this release.

### Internal
- `internal/grove.IsWorktreeInState` — shared helper for state.json drift detection.
- `state.Manager.Batch()` and the new `worktreeinfo` package extracted to consolidate git fan-out (#74, #85).
- Removed unused `matchesActive` parameter from external-status classifier; removed `_ = name` dead wiring in env-loader doctor checks; removed dead `BootstrapOpts.Now` injection field.
- Test fixtures in `internal/tui/update_overlay_test.go` now reference `version.Version` instead of a hardcoded `0.7.0-dev` literal, so they don't silently break on the next dev-cycle version bump.
- TUI render hot path no longer reallocates lipgloss styles per frame in update overlay and footer badge — promoted to package-level vars.
- Atomic-write helper extracted to `internal/fsutil` and used by state migration/backup paths and project-config writes. Crashes mid-write no longer corrupt `state.json` or user `.grove/config.toml`.
- CI's release workflow now runs `make test-integration` and `make lint` before publishing, mirroring the gate fix applied to the main CI workflow in PR #83.
- CI test matrix now includes macOS in addition to Linux, surfacing platform-specific issues (especially around symlink resolution and path handling) before release. The `plugins/docker` unit tests are excluded on the macOS runner (it has no Docker daemon and many of those tests don't gate on `exec.LookPath`); Docker-aware integration tests already self-skip when Docker isn't reachable.

### Documentation
- `docs/AGENT_GUIDE.md` updated to cover `grove context`, `--check-update`/`--no-update-notifier` persistent flags and `GROVE_NO_UPDATE_NOTIFIER`, and `grove adopt` edge cases (detached HEAD, already-registered).
- `docs/PLUGIN_DEVELOPMENT.md` now documents `docker:compose` and `docker:exec` action-type handler signatures and the post-create hook ordering invariant (plugin Go hooks fire before config-driven hooks).

## [0.6.1] - 2026-03-19

### Fixed
- TUI branch selector fetches remote branches before creating a worktree from a remote-only ref, so the new worktree's checkout doesn't fail on a missing local ref.

### Internal
- Repository-identity / context7 indexing config maintenance.

## [0.6.0] - 2026-03-18

### Added
- TUI: major UX overhaul — panels, Huh forms, scrollable detail view, streaming logs.
- TUI: context-sensitive help overlay with Glamour rendering (later replaced with manual lipgloss in the same release).
- TUI: PR/issue creation flow — exists prompt, fork support, wizard routing.
- TUI: open-in-browser (`B`) for PRs and issues, including from the detail panel.
- TUI: wizard UX — return-to-source navigation, branch badges, shift+tab nav.
- TUI: branch selector includes remote branches.
- Anomic-aphasia-friendly command aliases and renames for easier word-finding.

### Changed
- Repository moved to `github.com/lost-in-the/grove`. Homebrew install now uses the shorthand tap form.
- TUI markdown help renderer switched from Glamour to manual lipgloss for tighter control over layout.
- `teatest` upgraded to v2; goldens regenerated.

### Fixed
- Shell integration: prevent infinite recursion when the `grove` binary is not on PATH.
- TUI: name input no longer overlaps cursor with the placeholder.
- TUI: branch step split out so `j`/`k` work in text input without triggering navigation.
- TUI: `creationLogMsg` dispatched by source instead of fanning out to all logs.
- General CLI/TUI UX polish.

### Internal
- Constants extracted; prealloc and lint cleanup.
- Function complexity reduced across packages.
- TUI: dead code, unused functions, and duplicate PR/issue rendering removed.
- 62 tests added for UX polish coverage gaps.
- Autonomous optimization loop scripts added under `scripts/`.
- CI: release workflow uses `go-version-file` instead of a hardcoded Go version.

## [0.5.0] - 2026-03-10

### Added
- `grove which` command for operational context — shows current worktree, branch, project, and Docker status
- `-CC` tmux control mode for iTerm2 integration
- Configurable container lifecycle on `grove to` via `container_switch` config (restart, stop, none)
- `--branch` and `--from` flags for `grove new` — override branch name or base ref
- Auto-switch to new worktree after `grove new` (shell integration)
- `Find()` now matches worktrees by branch name in addition to short name
- Progress indicator during worktree deletion in the TUI
- Dynamic compact toggle label and preference persistence in the TUI
- VHS showcase GIF and demo fixture automation
- `symlink_files` option for external compose config
- Two-tier `grove doctor` with contextual errors and config symlink detection

### Fixed
- Dirty worktree handling no longer blocks switching in valid cases
- Key flash on TUI status badges resolved
- Worktree rename and checkout edge cases fixed
- TUI fork from root no longer skips the name input step
- PR browser no longer swallows the 'o' key when filter input is focused
- Command timeouts, signal handling, and correctness fixes
- General hardening: bug fixes, timeout enforcement, improved error handling

## [0.4.0] - 2026-03-04

### Added
- `grove agent-help` command: concise reference for AI agents — env vars, common commands, and tips for programmatic use
- `grove test` command: Run the configured test command in a worktree, with optional Docker service support for running tests in an ephemeral container
- Config resolution from `.grove` directory for secondary worktrees, so non-main worktrees correctly inherit project configuration
- Tmux mode setting (`auto`/`manual`/`off`) with shell auto-attach support, giving finer control over tmux session behavior
- Config overlay save confirmation and changed-field indicators in the TUI, making it clear which fields have been modified before saving
- External compose mode with plugin hook registry, enabling Docker services defined in a shared external directory to be managed per-worktree
- "For AI Agents" section in README pointing to `grove agent-help` and Agent Guide

### Fixed
- Shell integration binary resolution: use `command -v grove` instead of hardcoded `os.Executable()` path, which broke when installed via `go run` or after brew upgrades (ShellVersion bumped to 3 — re-run `grove setup` to update)

### Previously Added
- **Phase 5: Polish & Production Readiness**
  - GoReleaser configuration for automated releases
  - Homebrew formula for easy installation
  - GitHub Actions workflow for release automation
  - Shell integration files (grove.zsh, grove.bash)
  - Shell completions (zsh and bash)
  - Multi-platform binary builds (Linux, macOS, Windows)
  - Release notes automation
- **Phase 4: Issue Integration**
  - Tracker plugin with adapter pattern
  - GitHub adapter using `gh` CLI
  - `grove fetch pr/<number>` command
  - `grove fetch issue/<number>` command
  - `grove issues` command with fzf browsing
  - `grove prs` command with fzf browsing
  - Smart worktree naming from issue/PR metadata
  - Filtering options (state, labels, assignee, author)
- **Phase 3: Time Tracking**
  - Time tracking plugin with automatic session management
  - `grove time` command to show time for current or all worktrees
  - `grove time week` command for weekly summary
  - Hook integration for automatic time tracking on worktree switch
  - JSON output support for `grove time` commands
  - Notification system for macOS and Linux
- **Phase 2: State Management**
  - `grove freeze` and `grove resume` commands
  - State persistence for frozen worktrees
  - Docker integration with freeze/resume lifecycle
- **Phase 1: Docker Plugin**
  - Docker container management integrated with worktrees
  - `grove up`, `grove down`, `grove logs`, `grove restart` commands
  - Hook-based auto-start/stop functionality
- **Phase 0: Foundation**
  - Core commands: ls, new, to, rm, here, last
  - Shell integration for zsh and bash with cd directive
  - TOML configuration system
  - Git worktree operations
  - Tmux session management
  - Hook system foundation

### Changed
- Updated README with Homebrew installation as primary method
- Updated roadmap to mark all phases complete
- Improved installation documentation

### Fixed

## [0.1.0] - 2026-02-28

Initial release

package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/internal/cmdexec"
	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/git"
	"github.com/lost-in-the/grove/internal/hooks"
	"github.com/lost-in-the/grove/internal/log"
	"github.com/lost-in-the/grove/internal/mux"
	"github.com/lost-in-the/grove/internal/worktree"
	"github.com/lost-in-the/grove/plugins/docker"
)

func isGitRepo(dir string) bool {
	gitDir := filepath.Join(dir, ".git")
	_, err := os.Stat(gitDir)
	return err == nil
}

func detectProjectName(dir string) string {
	output, err := cmdexec.Output(context.TODO(), "git", []string{"remote", "get-url", "origin"}, dir, cmdexec.GitLocal)
	if err != nil {
		return filepath.Base(dir)
	}

	url := strings.TrimSpace(string(output))
	url = strings.TrimSuffix(url, ".git")
	parts := strings.Split(url, "/")
	if len(parts) == 0 {
		return filepath.Base(dir)
	}

	name := parts[len(parts)-1]
	if idx := strings.LastIndex(name, ":"); idx != -1 {
		name = name[idx+1:]
	}
	if name != "" {
		return name
	}

	return filepath.Base(dir)
}

// detectMainBranch resolves the branch `grove init` records as
// default_base_branch. It delegates to git.DetectDefaultBranch — the same
// detector `grove rm`/`grove trim` use — so init and the branch-cleanup checks
// agree (origin/HEAD → init.defaultBranch → main/master → HEAD), instead of
// init's older main/master-only heuristic recording a different branch.
func detectMainBranch(dir string) string {
	if branch, err := git.DetectDefaultBranch(dir); err == nil && branch != "" {
		return branch
	}
	return "main"
}

// muxTarget builds the full multiplexer target for a worktree, including the
// repository root herdr needs to resolve the source repo when adopting a
// checkout. Use this for anything that may create a session.
func muxTarget(mgr *worktree.Manager, worktreeName, path string) mux.Target {
	t := muxLookupTarget(mgr.GetProjectName(), worktreeName, path)
	t.Repo = mgr.GetRepoRoot()
	return t
}

// muxLookupTarget builds the identifiers needed to *find* a session: the
// canonical session name tmux keys on, and the checkout path herdr keys on.
// It omits the repository root, which only session creation needs.
func muxLookupTarget(projectName, worktreeName, path string) mux.Target {
	return mux.Target{
		Name:  worktree.TmuxSessionName(projectName, worktreeName),
		Path:  path,
		Short: worktreeName,
	}
}

// loadSessionIndex returns a lookup over every live multiplexer session, or
// nil when the backend is unavailable or listing fails — a nil *mux.Index
// reports "no session" for every target. One call serves a whole listing.
// Shared by `grove ls` and `grove here`.
func loadSessionIndex(ctx *GroveContext) *mux.Index {
	m := ctx.Mux()
	if !m.Available() {
		return nil
	}
	sessions, err := m.List()
	if err != nil {
		return nil
	}
	return mux.NewIndex(sessions)
}

// landsHere reports whether the placement is "here": the shell that is already
// running, not the worktree's own session. The --here flag asks for it for one
// run, [session] open_in = "here" for every run.
func landsHere(cfg *config.Config, here bool) bool {
	return here || (cfg != nil && cfg.EffectiveOpenIn() == config.OpenInHere)
}

func addHereFlag(cmd *cobra.Command, here *bool) {
	cmd.Flags().BoolVar(here, "here", false, "Stay in the shell or pane you are in: change directory only, no session")
}

// addDeprecatedNoTmuxFlag keeps --no-tmux working as the old spelling of
// --here on the commands that had it.
func addDeprecatedNoTmuxFlag(cmd *cobra.Command, here *bool) {
	cmd.Flags().BoolVar(here, "no-tmux", false, "Old spelling of --here")
	// The flag was registered on the line above, so this cannot fail.
	_ = cmd.Flags().MarkDeprecated("no-tmux", "use --here")
}

// ensureSession creates or adopts the target's session and reports whether the
// backend is managing one.
//
// A backend that declines the target is not a failure. herdr returns
// mux.ErrUnmanaged when its server is unusable or the path is not a worktree it
// can open. That means there is no session, and the caller should carry on with
// the plain directory switch it would perform with session management turned
// off — saying why when the reason is one the user should act on.
func ensureSession(m mux.Multiplexer, t mux.Target, stderr *cli.Writer) (bool, error) {
	err := m.Ensure(t)
	switch {
	case err == nil:
		return true, nil
	case mux.ErrUnmanaged(err):
		warnDegraded(stderr, err)
		return false, nil
	default:
		return false, err
	}
}

// attachHint readies the target where the backend needs it (mux.AttachPreparer
// — herdr's client starts on whichever workspace is focused, so the workspace
// is focused now) and returns the command the user runs to attach. Without the
// preparation the printed hint would land them wherever focus last was.
func attachHint(m mux.Multiplexer, t mux.Target) string {
	if p, ok := m.(mux.AttachPreparer); ok {
		if err := p.PrepareAttach(t); err != nil {
			log.Printf("prepare attach for %q: %v", t.Name, err)
		}
	}
	return m.AttachHint(t)
}

// locatedIn names the other server a SessionLocator backend adopted t's
// session from, or "".
func locatedIn(m mux.Multiplexer, t mux.Target) string {
	if l, ok := m.(mux.SessionLocator); ok {
		return l.LocatedIn(t)
	}
	return ""
}

// reportEnsured announces the session Ensure produced for a target that had
// none: a new one, or — on a backend with several independent servers — an
// existing one it found in another server and adopted instead of duplicating.
func reportEnsured(stderr *cli.Writer, m mux.Multiplexer, t mux.Target) {
	if where := locatedIn(m, t); where != "" {
		cli.Info(stderr, "Using '%s' from %s session '%s'", t.Name, m.Backend(), where)
		return
	}
	cli.Success(stderr, "Created %s session '%s'", m.Backend(), t.Name)
}

// warnDegraded explains an unmanaged target when the backend says it deserves
// explaining (see mux.DegradedHint), and stays quiet otherwise.
func warnDegraded(stderr *cli.Writer, err error) {
	if stderr == nil {
		return
	}
	if hint := mux.DegradedHint(err); hint != "" {
		cli.Warning(stderr, "%s", hint)
	}
}

// sessionColumnTitle names the session column after the backend actually being
// driven.
//
// The header used to read "TMUX" unconditionally, which labeled herdr
// workspace state as tmux state — the one place the multiplexer abstraction
// leaked into what the user sees.
func sessionColumnTitle(m mux.Multiplexer) string {
	switch m.Backend() {
	case mux.BackendTmux:
		return "TMUX"
	case mux.BackendHerdr:
		return "HERDR"
	default:
		return "SESSION"
	}
}

// controlModeFor returns the backend's control-mode support when it both
// implements the capability and decides it applies right now (tmux -CC under
// iTerm2). Returning the interface alongside the decision keeps the caller from
// re-asserting the type to use it.
func controlModeFor(m mux.Multiplexer, cfg *bool) (mux.ControlModer, bool) {
	cm, ok := m.(mux.ControlModer)
	if !ok || !cm.UseControlMode(cfg) {
		return nil, false
	}
	return cm, true
}

// attachToSession lands the user in a target's session.
//
// With shell integration active, backends that can express attachment as a
// wrapper directive do so, letting grove exit before the client starts.
// Backends without a directive (herdr) can only attach by running their
// interactive client in-process — which must never happen under shell
// integration, where grove's stdout is the wrapper's command-substitution
// pipe: the client would draw its UI into the pipe (the terminal appears
// hung), and on exit the wrapper would parse the captured escape bytes as
// directives. The caller has already emitted the cd directive, so the switch
// still lands; grove just leaves attaching to the user and says how.
func attachToSession(m mux.Multiplexer, t mux.Target, controlModeCfg *bool, hasShellIntegration bool, stderr *cli.Writer) error {
	cm, useCC := controlModeFor(m, controlModeCfg)

	if hasShellIntegration {
		if d, ok := m.(mux.AttachDirectiver); ok && d.AttachDirective(t, useCC) {
			return nil
		}
		cli.Faint(stderr, "Run: %s", attachHint(m, t))
		return nil
	}

	if useCC {
		return cm.AttachControlMode(t)
	}
	return m.Attach(t)
}

// emitCdOrExplain emits the cd: directive for the shell wrapper when shell
// integration is active; otherwise it explains how to set up shell
// integration and change directory manually. Shared by every command that
// lands the user in a different worktree without a tmux client switch.
func emitCdOrExplain(stderr *cli.Writer, path string) {
	// Prefers GROVE_CD_FILE when the wrapper set one (un-captured commands),
	// else a cd: line on stdout for capture-based commands.
	if cli.CdDirective(path) {
		return
	}
	cli.Faint(stderr, "Note: Directory switching requires shell integration.")
	cli.Faint(stderr, "Add this to your shell config (~/.zshrc or ~/.bashrc):")
	_, _ = fmt.Fprintf(stderr, "\n")
	cli.Faint(stderr, "  eval \"$(grove install zsh)\"   # for zsh")
	cli.Faint(stderr, "  eval \"$(grove install bash)\"  # for bash")
	_, _ = fmt.Fprintf(stderr, "\n")
	cli.Faint(stderr, "To change directory manually:")
	cli.Faint(stderr, "  cd %s", path)
}

// switchToWorktree runs the shared switch epilogue used by new/fork
// (`grove to` and `grove last` route through performSwitch instead):
// batches SetLastWorktree + TouchWorktree into a single state save, stores
// the current tmux session as "last", and switches the tmux client to the
// target session (creating it if missing). Returns whether the client was
// actually switched; callers emit the cd-directive fallback when it wasn't.
//
// suppressTmux must be true when the client must not be relocated (agent
// mode, a "here" placement, mode "off"). Compute it via resolveTmuxMode.
func switchToWorktree(ctx *GroveContext, stderr *cli.Writer, prevName, targetName, sessionName, targetPath string, suppressTmux bool) bool {
	// ProjectRoot is the main checkout, which is what herdr needs as the
	// source repo when it has to create the session here.
	repoRoot := ctx.ProjectRoot
	var tmuxSwitched bool
	batchErr := ctx.State.Batch(func() error {
		if prevName != "" {
			if err := ctx.State.SetLastWorktree(prevName); err != nil {
				log.Printf("failed to set last worktree %q: %v", prevName, err)
			}
		}

		// Store current session as last if inside a multiplexer
		m := ctx.Mux()
		if m.Inside() {
			if currentSession, err := m.Current(); err == nil {
				if err := mux.StoreLastSession(currentSession); err != nil {
					log.Printf("failed to store last session %q: %v", currentSession, err)
				}
			}
		}

		// Switch the session, creating it first when missing (e.g. killed
		// by hand, or the worktree was entered with --here). Failures
		// degrade to the cd-directive fallback instead of aborting.
		if !suppressTmux && m.Available() && m.Inside() {
			// Short carries the display name so a session created here labels
			// its tab "feature", not "project-feature" — the same target shape
			// muxTarget builds for `grove to` (and the one `grove rename`'s
			// tab-relabel guard matches against).
			target := mux.Target{Name: sessionName, Path: targetPath, Repo: repoRoot, Short: targetName}
			managed, err := ensureSession(m, target, stderr)
			if err != nil {
				cli.Warning(stderr, "Failed to create session: %v", err)
			}
			// A declined target has no session to switch to; the cd-directive
			// fallback below is the whole switch, and warning about it would
			// be noise rather than news.
			if managed {
				if err := m.Switch(target); err != nil {
					cli.Warning(stderr, "Failed to switch session: %v", err)
				} else {
					tmuxSwitched = true
				}
			}
		}

		// Update last_accessed_at for target worktree
		if err := ctx.State.TouchWorktree(targetName); err != nil {
			log.Printf("failed to touch worktree %q: %v", targetName, err)
		}
		return nil
	})
	if batchErr != nil {
		log.Printf("state save failed: %v", batchErr)
	}
	return tmuxSwitched
}

// currentWorktreeRoot resolves the root directory of the worktree containing
// the current working directory. Docker slot detection keys on the worktree
// directory basename (docker.FindWorktreeSlot), so container commands must
// pass the worktree root — a raw os.Getwd() from a subdirectory would miss
// the isolated stack and silently operate on the shared one instead.
func currentWorktreeRoot(ctx *GroveContext) (string, error) {
	mgr, err := ctx.WorktreeManager()
	if err != nil {
		return "", err
	}
	root, err := mgr.CurrentPath()
	if err != nil {
		return "", fmt.Errorf("failed to resolve current worktree root: %w", err)
	}
	return root, nil
}

// removeWorktreeWithHooks runs the shared removal sequence used by `grove rm`
// and `grove trim`: user pre-remove hooks (hooks.toml), the plugin pre-remove
// hook (e.g. stop agent stacks), git worktree removal, state cleanup, and
// tmux session kill. Required hooks, ownership verification, teardown, and Git
// removal must succeed before the checkout can be considered removed.
func removeWorktreeWithHooks(ctx *GroveContext, mgr *worktree.Manager, w *cli.Writer, projectName, name, wtPath, branchName string, force bool) error {
	if err := mgr.CheckRemovalTarget(name, wtPath); err != nil {
		return err
	}
	// Execute pre-remove hooks (user hooks from hooks.toml). Pin resolution to
	// the main worktree's .grove — a no-arg NewExecutor() resolves from cwd and
	// would honor a linked worktree's own hooks.toml when `grove rm B` runs from
	// inside worktree A, diverging from the project's hooks (and from the TUI
	// delete path, which pins to main).
	hookExecutor, hookErr := hooks.NewExecutor(filepath.Join(ctx.ProjectRoot, ".grove"))
	if hookErr == nil && hookExecutor.HasHooksForEvent(hooks.EventPreRemove) {
		hookCtx := &hooks.ExecutionContext{
			Event:        hooks.EventPreRemove,
			Worktree:     name,
			Branch:       branchName,
			Project:      projectName,
			MainPath:     ctx.ProjectRoot,
			NewPath:      wtPath,
			WorktreeFull: filepath.Base(wtPath),
		}
		cli.Step(w, "Running pre-remove hooks...")
		// A required (on_failure="fail") pre-remove hook failing aborts the
		// removal before the worktree is touched (B7). Non-required failures
		// warn inside Execute and return nil.
		if err := hookExecutor.Execute(hooks.EventPreRemove, hookCtx); err != nil {
			return fmt.Errorf("required pre-remove hook failed: %w", err)
		}
	}

	// Fire plugin pre-remove hook (e.g., stop agent stacks)
	pluginHookCtx := &hooks.Context{
		Worktree:     name,
		Config:       ctx.Config,
		WorktreePath: wtPath,
		Data:         map[string]interface{}{"docker_coordinated_removal": true},
		MainPath:     ctx.ProjectRoot,
	}
	if err := hooks.Fire(hooks.EventPreRemove, pluginHookCtx); err != nil {
		return fmt.Errorf("pre-remove plugin hook failed; worktree retained: %w", err)
	}

	// Remove worktree — the critical step, done before tmux kill
	if err := docker.RemoveCheckout(context.Background(), ctx.Config, wtPath, func(run func(*exec.Cmd) error) error { return mgr.RemoveWithRunner(name, force, wtPath, run) }); err != nil {
		return fmt.Errorf("failed to remove worktree: %w", err)
	}

	// Remove from state
	if err := ctx.State.RemoveWorktree(name); err != nil {
		cli.Warning(w, "worktree removed but state cleanup failed: %v", err)
	}

	cli.Success(w, "Removed worktree '%s'", name)

	// Kill the multiplexer session after the worktree is confirmed gone. This
	// closes session state only — the checkout is already removed above.
	//
	// Exists only answers for the server grove is talking to. A backend that
	// runs several independent servers (herdr's named sessions) may hold the
	// worktree's session in another one, and its Kill closes those too — so it
	// runs even when the ambient server has nothing.
	if m := ctx.Mux(); m.Available() {
		target := muxTarget(mgr, name, wtPath)
		exists, err := m.Exists(target)
		if err == nil {
			if l, ok := m.(mux.SessionLocator); ok {
				report, kerr := l.KillEverywhere(target)
				if kerr != nil {
					cli.Warning(w, "Failed to kill session: %v", kerr)
				} else if exists {
					cli.Success(w, "Killed session '%s'", target.Name)
				}
				for _, where := range report.ClosedIn {
					cli.Success(w, "Closed its %s workspace in session '%s'", m.Backend(), where)
				}
				if warning := mux.UncheckedWarning(report, target); warning != "" {
					cli.Warning(w, "%s", warning)
				}
			} else if exists {
				if err := m.Kill(target); err != nil {
					cli.Warning(w, "Failed to kill session: %v", err)
				} else {
					cli.Success(w, "Killed session '%s'", target.Name)
				}
			}
		}
	}

	return nil
}

// firePostRemoveHooks fires user post-remove hooks (hooks.toml) and the
// plugin post-remove hook for a worktree that was just removed. Kept separate
// from removeWorktreeWithHooks so `grove rm` can interleave branch deletion
// before the post-remove hooks, preserving its established ordering.
func firePostRemoveHooks(ctx *GroveContext, w *cli.Writer, projectName, name, wtPath, branchName string) {
	// Pin to the main worktree's .grove (see removeWorktreeWithHooks) so post-
	// remove cleanup resolves the project's hooks regardless of the cwd.
	hookExecutor, hookErr := hooks.NewExecutor(filepath.Join(ctx.ProjectRoot, ".grove"))
	if hookErr == nil && hookExecutor.HasHooksForEvent(hooks.EventPostRemove) {
		hookCtx := &hooks.ExecutionContext{
			Event:    hooks.EventPostRemove,
			Worktree: name,
			Branch:   branchName,
			Project:  projectName,
			MainPath: ctx.ProjectRoot,
			// Populate the removed worktree's path/name like pre-remove does.
			// Without WorktreeFull, `{{.worktree_full}}` interpolated to "" and
			// a cleanup like `rm -rf cache/{{.worktree_full}}` became
			// `rm -rf cache/` (B28). The directory is already gone, so
			// post_remove actions should use working_dir = "main".
			NewPath:      wtPath,
			WorktreeFull: filepath.Base(wtPath),
		}
		cli.Step(w, "Running post-remove hooks...")
		if err := hookExecutor.Execute(hooks.EventPostRemove, hookCtx); err != nil {
			cli.Warning(w, "Post-remove hook had errors: %v", err)
		}
	}

	pluginHookCtx := &hooks.Context{
		Worktree:     name,
		Config:       ctx.Config,
		WorktreePath: wtPath,
		MainPath:     ctx.ProjectRoot,
	}
	if err := hooks.Fire(hooks.EventPostRemove, pluginHookCtx); err != nil {
		cli.Warning(w, "Post-remove plugin hook failed: %v", err)
	}
}

// loadConfigHookExecutor loads the hooks.toml executor rooted at mainPath's
// .grove directory, sending hook progress to out. Returns nil (logged, not
// fatal) when the config can't be loaded — callers skip hooks in that case.
// Load once per command and reuse across events: every construction re-reads
// global + project hooks.toml from disk.
func loadConfigHookExecutor(out *cli.Writer, mainPath string) *hooks.Executor {
	executor, err := hooks.NewExecutor(filepath.Join(mainPath, ".grove"))
	if err != nil {
		log.Printf("hooks: failed to load config: %v", err)
		return nil
	}
	if out != nil {
		executor.Output = out
	}
	return executor
}

// runConfigHooksWith fires one lifecycle event's hooks.toml actions on a
// previously loaded executor (nil-safe — a nil executor means the config
// failed to load and hooks are skipped).
//
// Returns a non-nil error only when a required (on_failure="fail") action
// failed, so callers can abort the operation (B7); a non-required hook
// failure warns inside Execute and returns nil.
// The caller passes a *hooks.ExecutionContext built with named fields rather
// than a run of same-typed positional strings — a transposed pair there
// compiled silently and mis-filled hook variables. Event is stamped here, and
// WorktreeFull is derived from NewPath when the caller left it unset.
func runConfigHooksWith(executor *hooks.Executor, event string, ec *hooks.ExecutionContext) error {
	if executor == nil || !executor.HasHooksForEvent(event) {
		return nil
	}
	ec.Event = event
	if ec.WorktreeFull == "" && ec.NewPath != "" {
		ec.WorktreeFull = filepath.Base(ec.NewPath)
	}
	return executor.Execute(event, ec)
}

// runConfigHooks executes the user's hooks.toml actions for a lifecycle event —
// the config-file counterpart to the plugin hooks.Fire registry. Wiring this in
// is what makes documented pre_switch / post_switch / pre_create recipes
// actually run; before it, those events silently did nothing (B6).
//
// out receives the hooks' own progress lines — route it to stderr on the switch
// path so hook output never lands on the cd: stdout channel the shell wrapper
// parses. mainPath is the project root, whose .grove holds hooks.toml.
//
// Loads the hooks config on every call; commands firing multiple events
// should load once with loadConfigHookExecutor and use runConfigHooksWith.
func runConfigHooks(out *cli.Writer, event string, ec *hooks.ExecutionContext) error {
	return runConfigHooksWith(loadConfigHookExecutor(out, ec.MainPath), event, ec)
}

// worktreeSetupOpts configures the post-create setup sequence.
type worktreeSetupOpts struct {
	IsEnvironment bool
	Mirror        string
	NoDocker      bool
	Up            bool // bring the stack up for this worktree even without auto_up
	JSONOutput    bool
}

// setupCreatedWorktree runs the shared post-create sequence: find the worktree,
// record git excludes, register state, copy files, execute hooks, and
// auto-start Docker.
//
// File and state problems are printed to stderr here (in every mode, JSON
// included) and returned as provisioning. The caller prints its result and then
// calls prov.exitIfIncomplete(). Only a failed required hook comes back as err.
func setupCreatedWorktree(ctx *GroveContext, mgr *worktree.Manager, name, branchName string, opts worktreeSetupOpts, w *cli.Writer) (*worktree.Worktree, provisioning, error) {
	// Compute the canonical path directly. The worktree was just created by
	// the caller at the standard location, so re-running List() to find it
	// would only burn another N parallel git status calls.
	wtPath := mgr.PathForName(name)
	if _, err := os.Stat(wtPath); err != nil {
		return nil, provisioning{}, fmt.Errorf("created worktree not found at %s: %w", wtPath, err)
	}
	wt := &worktree.Worktree{
		Name:      filepath.Base(wtPath),
		Path:      wtPath,
		Branch:    branchName,
		ShortName: name,
	}

	if !opts.JSONOutput {
		cli.Step(w, "Bootstrapping worktree...")
	}

	bootstrapOpts := worktree.BootstrapOpts{
		Name:          name,
		Branch:        branchName,
		WorktreePath:  wt.Path,
		MainPath:      ctx.ProjectRoot,
		ProjectName:   mgr.GetProjectName(),
		IsEnvironment: opts.IsEnvironment,
		Mirror:        opts.Mirror,
	}
	var bootstrapWriter *cli.Writer
	if !opts.JSONOutput {
		bootstrapWriter = w
	}
	res, err := worktree.Bootstrap(ctx.State, ctx.Config, bootstrapOpts, bootstrapWriter)
	prov := newProvisioning(res, err)
	prov.report(name, wt.Path)
	// A required post-create hook failing fails the command (B7).
	if errors.Is(err, worktree.ErrRequiredHookFailed) {
		return wt, prov, err
	}
	if err != nil && prov.complete() {
		// Neither files nor state: nothing else bootstrap returns today, but
		// say so rather than swallow it.
		cli.Warning(cli.NewStderr(), "Bootstrap failed: %v", err)
	}

	if err := autoStartDocker(w, ctx.Config, wt.Path, opts.Up, opts.NoDocker, opts.JSONOutput); err != nil {
		return wt, prov, err
	}
	return wt, prov, nil
}

// wantsStackUp is true when create should bring the stack: --up for this
// invocation, or [plugins.docker] auto_up as the standing form. --no-docker wins.
func wantsStackUp(cfg *config.Config, up, noDocker bool) bool {
	return !noDocker && (up || docker.ShouldAutoUp(cfg))
}

// autoStartDocker starts the Docker stack for a new worktree if configured.
// The decision (docker.ShouldAutoUp) and the stack start (docker.AutoUp) are
// shared with the TUI create path so both surfaces provision identically.
func autoStartDocker(w *cli.Writer, cfg *config.Config, wtPath string, up, noDocker, jsonOutput bool) error {
	if !wantsStackUp(cfg, up, noDocker) {
		return nil
	}
	if !jsonOutput {
		cli.Step(w, "Bringing the stack up...")
	}
	started, err := docker.AutoUp(cfg, wtPath)
	if err != nil {
		return fmt.Errorf("worktree created but automatic runtime startup failed: %w", err)
	}
	if started && !jsonOutput {
		cli.Success(w, "Stack is up")
	}
	return nil
}

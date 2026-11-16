package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/hooks"
	"github.com/lost-in-the/grove/internal/log"
	"github.com/lost-in-the/grove/internal/mux"
	"github.com/lost-in-the/grove/internal/output"
	"github.com/lost-in-the/grove/internal/worktree"
	"github.com/lost-in-the/grove/plugins/docker"
)

var toFlags switchFlags

// switchFlags are the flags `grove to` and `grove last` share. Registering
// them in one place keeps the two commands from drifting apart.
type switchFlags struct {
	json    bool
	here    bool
	noHooks bool
	peek    bool
	up      bool
}

func (f *switchFlags) register(cmd *cobra.Command) {
	cmd.Flags().BoolVarP(&f.json, "json", "j", false, jsonSwitchHelp)
	addHereFlag(cmd, &f.here)
	cmd.Flags().BoolVar(&f.noHooks, "no-hooks", false, "Skip hooks and the dirty check for this run")
	cmd.Flags().BoolVar(&f.peek, "peek", false, "Look without side effects: short for --here --no-hooks")
	cmd.Flags().BoolVarP(&f.up, "up", "u", false, "Also bring the stack to the worktree you move to")
	// --up works through the switch hooks, so it cannot be combined with a
	// flag that skips them.
	cmd.MarkFlagsMutuallyExclusive("up", "peek")
	cmd.MarkFlagsMutuallyExclusive("up", "no-hooks")
}

func (f switchFlags) options() switchOptions {
	return switchOptions{
		JSON:    f.json,
		Here:    f.here || f.peek,
		NoHooks: f.noHooks || f.peek,
		Up:      f.up,
	}
}

// switchOptions are the per-invocation choices of a switch. Placement (Here)
// and side effects (NoHooks) are independent.
type switchOptions struct {
	JSON bool
	// Here stays in the calling shell: no session is created, switched to, or
	// attached.
	Here bool
	// NoHooks skips the switch hooks and the dirty gate, so the run changes
	// nothing but where you are.
	NoHooks bool
	// Up brings the stack to the target as well: it forces container_switch to
	// "auto" for this invocation. Without it the setting decides, and its
	// default ("off") means a switch never touches Docker.
	Up bool
	// Path, when set, is the worktree to switch to and wins over the name. The
	// dashboard sets it: it knows the exact row, and a name can be ambiguous.
	Path string
}

// switchConfigForStack returns the config the Docker switch hooks should see.
// With --up that is a copy with container_switch forced to "auto"; the loaded
// config is never modified.
func switchConfigForStack(cfg *config.Config, up bool) *config.Config {
	if !up {
		return cfg
	}
	forced := *cfg
	forced.Switch.ContainerSwitch = "auto"
	return &forced
}

// stackStatus says where the shared external stack is, as the env file records
// it. Tracked is false when there is no shared stack to report on (local mode,
// agent mode).
type stackStatus struct {
	Tracked bool
	On      string // display name of the worktree the stack is on; empty when unset
	Here    bool
}

// stackStatusFor reads the env file only (no Docker calls) and compares it to
// the worktree you are moving to.
func stackStatusFor(cfg *config.Config, herePath string, nameFor func(string) string) stackStatus {
	if !usesSharedExternalStack(cfg) {
		return stackStatus{}
	}
	configured, ok := docker.ConfiguredWorktreePath(cfg)
	if !ok {
		return stackStatus{Tracked: true}
	}
	return stackStatus{
		Tracked: true,
		On:      nameFor(configured),
		Here:    filepath.Clean(configured) == filepath.Clean(herePath),
	}
}

// Line is the one-line report printed on stderr, or "" when not tracked.
func (s stackStatus) Line() string {
	switch {
	case !s.Tracked:
		return ""
	case s.On == "":
		return "Stack: not on any worktree. Run `grove up` to bring it."
	case s.Here:
		return fmt.Sprintf("Stack: on %s (here).", s.On)
	default:
		return fmt.Sprintf("Stack: on %s (not here). Run `grove up` to bring it.", s.On)
	}
}

// switchResult builds the --json payload, adding the stack fields when tracked.
func switchResult(tree *worktree.Worktree, stack stackStatus) output.SwitchResult {
	result := output.SwitchResult{
		SwitchTo: tree.Path,
		Name:     tree.DisplayName(),
		Branch:   tree.Branch,
		Path:     tree.Path,
	}
	if stack.Tracked {
		here := stack.Here
		result.StackOn = stack.On
		result.StackHere = &here
	}
	return result
}

// reportStack prints the stack line on stderr, never in --json mode.
func reportStack(stderr *cli.Writer, stack stackStatus, jsonOut bool) {
	if line := stack.Line(); line != "" && !jsonOut {
		cli.Faint(stderr, "%s", line)
	}
}

// stackFollowsSwitch reports whether container_switch lets a switch touch the
// stack at all ("auto", or "prompt" in an interactive session).
func stackFollowsSwitch(cfg *config.Config) bool {
	return docker.ResolveContainerSwitch(cfg.Switch.ContainerSwitch, cli.IsInteractive()) != docker.ContainerSwitchOff
}

var toCmd = &cobra.Command{
	Use:     "to [name]",
	Aliases: []string{"switch", "t"},
	Short:   "Move to a worktree",
	Long: `Move to a worktree by name.

Where you land is the placement. There are two:

  session   The worktree's own session (a tmux session or a herdr
            workspace). Grove creates it if needed and moves you to it.
            This is the default.
  here      The shell or pane you are in. Grove only changes directory.

Set the placement for every move with [session] open_in = "session" or
"here". Use --here to stay here for one run. With no multiplexer, every move
lands here.

Hooks are a separate choice. They run on every move unless you pass
--no-hooks, which also skips the dirty check. --peek is short for
--here --no-hooks: a look at a worktree with no side effects.

This moves you only. It does not touch the Docker stack. Run 'grove up' to
bring the stack to the worktree you are in, or use --up to move and bring the
stack in one step. To make every move bring the stack, set
[switch] container_switch = "auto". --up needs the hooks, so it cannot be
combined with --no-hooks or --peek.

When using shell integration, this will also change your current directory.`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeWorktreeNames,
	RunE: RequireGroveContext(func(cmd *cobra.Command, args []string, ctx *GroveContext) error {
		var name string
		if len(args) == 0 {
			selected, err := selectWorktree(ctx, "Switch to which worktree?")
			if err != nil {
				return err
			}
			name = selected
		} else {
			name = args[0]
		}

		if name == "" {
			return fmt.Errorf("worktree name cannot be empty")
		}

		return performSwitch(ctx, name, toFlags.options())
	}),
}

// uncommittedNotice is the line dirty_handling = "warn" prints about the
// worktree being left. A count of zero means the files could not be listed.
func uncommittedNotice(worktreeName string, files int) string {
	switch files {
	case 0:
		return fmt.Sprintf("%s has uncommitted changes", worktreeName)
	case 1:
		return fmt.Sprintf("%s has 1 uncommitted file", worktreeName)
	default:
		return fmt.Sprintf("%s has %d uncommitted files", worktreeName, files)
	}
}

// findSwitchTarget resolves the worktree a switch goes to: by path when one is
// given, otherwise by name.
func findSwitchTarget(mgr *worktree.Manager, name, path string) (*worktree.Worktree, error) {
	if path != "" {
		return mgr.FindByPath(path)
	}
	return mgr.Find(name)
}

// performSwitch executes the full switch-to-worktree flow shared by `grove to`
// and `grove last`: resolve the target, honor dirty handling, fire pre/post
// switch hooks, manage the session, and emit the cd/attach directives.
// The JSON result is emitted before the tmux client is relocated, so a machine
// caller (--json) never has its terminal moved (B20); sharing this flow also
// gives `grove last` the hooks and dirty handling it previously skipped (B19).
// opts holds the per-invocation flags.
func performSwitch(ctx *GroveContext, name string, opts switchOptions) error {
	jsonOut, here, noHooks := opts.JSON, opts.Here, opts.NoHooks
	stderr := cli.NewStderr()
	hookConfig := switchConfigForStack(ctx.Config, opts.Up)

	mgr, err := ctx.WorktreeManager()
	if err != nil {
		return err
	}

	// Find worktree by short name or full name, or by the exact path when the
	// caller already knows which one it means.
	targetTree, err := findSwitchTarget(mgr, name, opts.Path)
	if err != nil {
		return fmt.Errorf("failed to find worktree: %w", err)
	}
	if targetTree == nil {
		return fmt.Errorf("worktree '%s' not found", name)
	}

	// Check if worktree is stale (directory missing)
	if targetTree.IsPrunable {
		return fmt.Errorf("worktree '%s' is stale (directory missing). Run 'grove rm %s' to clean up", name, name)
	}

	// Resolve the current worktree once (used for the already-here check,
	// hook context, and state update).
	currentPath, _ := mgr.CurrentPath()

	// Already in the target worktree — no-op (spec: "Already in X", exit 0).
	// Without this, a self-switch runs the dirty gate against the worktree
	// you're standing in (refusing a no-op move when dirty_handling="refuse")
	// and mis-records last_worktree as the current one, breaking the A↔B
	// toggle (B18).
	if currentPath != "" && currentPath == targetTree.Path {
		// The shared external stack follows the env file, not the shell. When
		// the stack is on another worktree, a self-switch with --up (or a
		// container_switch of auto/prompt) is the way to bring it here. --up
		// also starts a stack that is already here but down.
		configured, configuredOK := docker.ConfiguredWorktreePath(ctx.Config)
		events := selfSwitchStackEvents(ctx.Config.IsExternalDockerMode(), stackFollowsSwitch(hookConfig), opts.Up, configured, configuredOK, targetTree.Path, noHooks)
		if docker.CoordinatedLifecycle(ctx.Config) && !noHooks && stackFollowsSwitch(hookConfig) {
			events = []string{hooks.EventPostSwitch}
			configured = currentPath
		}
		if len(events) > 0 {
			if err := runStackSwitchHooks(ctx, hookConfig, mgr, targetTree, configured, events, jsonOut, stderr); err != nil {
				return err
			}
		}

		stack := stackStatusFor(ctx.Config, targetTree.Path, mgr.DisplayNameForPath)
		if jsonOut {
			return output.PrintJSON(switchResult(targetTree, stack))
		}
		if peeking := here && noHooks; !peeking {
			cli.Info(stderr, "Already in '%s'", targetTree.DisplayName())
		}
		reportStack(stderr, stack, jsonOut)
		// Skipping the dirty gate, hooks, and state recording (B18) doesn't
		// mean skipping the epilogue: from a subdirectory the shell should
		// still return to the worktree root, and outside the multiplexer the
		// session should be created/attached exactly as a real switch would
		// (spec: "Tmux not running → start server, create session, attach").
		// Inside it there is nothing to do — the client is already there.
		if !ctx.Mux().Inside() {
			emitCdOrExplain(stderr, targetTree.Path)
			return selfSwitchTmuxEpilogue(ctx, mgr, targetTree, stderr, here)
		}
		return nil
	}

	// Get current worktree for hook context and state update. Path +
	// display name are all that's needed — the WIP handler does its own
	// per-path dirty check below.
	var prevWorktree string
	var prevWorktreePath string
	var wip *worktree.WIPHandler
	autoStashed := false
	stashRef := ""
	if currentPath != "" {
		prevWorktree = mgr.DisplayNameForPath(currentPath)
		prevWorktreePath = currentPath

		// Check for dirty worktree before allowing switch
		wip = worktree.NewWIPHandler(currentPath)
		hasDirty, wipErr := wip.HasWIP()
		if wipErr != nil {
			log.Printf("failed to check dirty state: %v", wipErr)
			// Treat check failure as clean to avoid blocking the user
		}
		action := worktree.ResolveDirtyAction(ctx.Config.Switch.DirtyHandling, hasDirty, noHooks, cli.IsInteractive())
		switch action {
		case worktree.DirtyWarn:
			files, _ := wip.ListWIPFiles()
			cli.Warning(stderr, "%s", uncommittedNotice(prevWorktree, len(files)))
		case worktree.DirtyRefuse:
			files, _ := wip.ListWIPFiles()
			msg := fmt.Sprintf("worktree '%s' has uncommitted changes", prevWorktree)
			if len(files) > 0 {
				msg += ":\n  " + strings.Join(files, "\n  ")
			}
			msg += "\n\nCommit or stash your changes, or set dirty_handling = \"warn\" in .grove/config.toml"
			return fmt.Errorf("%s", msg)
		case worktree.DirtyStash:
			stashMsg := fmt.Sprintf("grove: auto-stash before switch to %s", name)
			ref, stashErr := wip.StashWithRef(stashMsg)
			if stashErr != nil {
				return fmt.Errorf("failed to auto-stash changes: %w", stashErr)
			}
			autoStashed = true
			stashRef = ref
			if !jsonOut {
				cli.Success(stderr, "Stashed changes in '%s'", prevWorktree)
			}
		case worktree.DirtyPrompt:
			files, _ := wip.ListWIPFiles()
			details := files
			if len(details) == 0 {
				details = []string{"(uncommitted changes detected)"}
			}
			confirmed, promptErr := cli.ConfirmWithDetails(
				stderr,
				fmt.Sprintf("Worktree '%s' has uncommitted changes:", prevWorktree),
				details,
				"Switch anyway?",
				false,
			)
			if promptErr != nil || !confirmed {
				return fmt.Errorf("switch aborted: worktree has uncommitted changes")
			}
		}
	}

	// If we auto-stashed, guarantee the user's working tree is restored on any
	// abort before the switch is committed — a required hook failing OR a tmux
	// error. A completed switch keeps the stash parked; `git stash pop` in the
	// worktree restores it. One rollback covers every early return, so no site
	// has to remember to pop. The pop targets the exact stash entry created
	// above (by SHA): hooks run arbitrary commands between stash and rollback
	// and may push their own entries, which a blind pop would restore instead.
	switchCommitted := false
	if autoStashed {
		defer func() {
			if switchCommitted {
				return
			}
			if popErr := wip.PopStashRef(stashRef); popErr != nil {
				cli.Warning(stderr, "switch aborted, but restoring the auto-stash failed: %v", popErr)
				cli.Faint(stderr, "recover with: git -C %s stash pop", prevWorktreePath)
			} else if !jsonOut {
				cli.Info(stderr, "Restored auto-stashed changes after aborted switch")
			}
		}()
	}

	// Build hook context (used by pre/post-switch hooks unless --no-hooks). Worktree
	// is the resolved short name — Find also matches by branch or directory, so
	// the raw argument could name something that isn't the worktree (B21).
	hookCtx := &hooks.Context{
		Worktree:         targetTree.DisplayName(),
		PrevWorktree:     prevWorktree,
		Config:           hookConfig,
		WorktreePath:     targetTree.Path,
		PrevWorktreePath: prevWorktreePath,
		MainPath:         ctx.ProjectRoot,
	}

	// Load the hooks.toml config once for both switch events — each load
	// re-reads global + project hooks.toml from disk — and build the shared
	// execution context once (both events use the same fields; only the event
	// differs).
	var switchHooks *hooks.Executor
	switchEC := &hooks.ExecutionContext{
		Worktree: targetTree.DisplayName(),
		Branch:   targetTree.Branch,
		Project:  mgr.GetProjectName(),
		MainPath: ctx.ProjectRoot,
		NewPath:  targetTree.Path,
		PrevPath: prevWorktreePath,
	}
	if !noHooks {
		switchHooks = loadConfigHookExecutor(stderr, ctx.ProjectRoot)
	}

	if !noHooks {
		if !jsonOut {
			cli.Step(stderr, "Switching to '%s'...", name)
		}
		if err := hooks.Fire(hooks.EventPreSwitch, hookCtx); err != nil {
			if docker.CoordinatedLifecycle(ctx.Config) {
				return fmt.Errorf("pre-switch runtime hook: %w", err)
			}
			cli.Warning(stderr, "pre-switch hooks failed: %v", err)
		}
		// Config-file (hooks.toml) pre-switch actions. Output to stderr so it
		// never collides with the cd: directive on stdout. A required action
		// failing aborts the switch (B7); the deferred rollback restores the
		// auto-stash so the tree is left as it was found.
		if err := runConfigHooksWith(switchHooks, hooks.EventPreSwitch, switchEC); err != nil {
			return err
		}
	}

	// Store current session as last if inside a multiplexer
	m := ctx.Mux()
	if m.Inside() {
		currentSession, err := m.Current()
		if err == nil {
			if err := mux.StoreLastSession(currentSession); err != nil {
				log.Printf("failed to store last session %q: %v", currentSession, err)
			}
		}
	}

	cfg := ctx.Config
	tmuxMode := resolveTmuxMode(cfg, here)

	// Handle the multiplexer session (unless mode is "off")
	var target mux.Target
	var sessionName string
	var tmuxSwitched bool
	if tmuxMode != tmuxModeOff && m.Available() {
		target = muxTarget(mgr, targetTree.DisplayName(), targetTree.Path)
		sessionName = target.Name
		exists, err := m.Exists(target)
		if err != nil {
			return fmt.Errorf("failed to check session: %w", err)
		}

		if !exists {
			managed, err := ensureSession(m, target, stderr)
			if err != nil {
				return fmt.Errorf("failed to create session: %w", err)
			}
			// Clearing the name is what disables the switch and attach below,
			// leaving the plain cd: directive as the whole outcome — the right
			// behavior when the backend declines to manage this target.
			if !managed {
				sessionName = ""
			} else if !jsonOut {
				reportEnsured(stderr, m, target)
			}
		}

		if m.Inside() && sessionName != "" {
			// Detect and correct directory drift before switching
			if exists {
				handleDirectoryDrift(m, target, targetTree.Path, cfg.Tmux.OnSwitch, stderr)
			}
		} else if tmuxMode == "manual" && sessionName != "" && !jsonOut {
			// sessionName is cleared when the backend declines the target —
			// there is no session to report ready or attach to, so say nothing
			// (selfSwitchTmuxEpilogue returns early in the same situation).
			cli.Success(stderr, "Session '%s' ready", sessionName)
			cli.Faint(stderr, "Run: %s", attachHint(m, target))
		}
		// auto mode outside the multiplexer: handled below via shell directive
		// or direct attach
	}

	// Fire post-switch hooks (Docker start, etc.) BEFORE the tmux switch
	// so the user sees Docker progress in the current session. After the
	// tmux switch the old session's stderr is no longer visible.
	// Also fire before the JSON return so machine consumers get hooks too.
	if !noHooks {
		if hooks.HasHooks(hooks.EventPostSwitch) && stackFollowsSwitch(hookConfig) {
			cli.Step(stderr, "Bringing the stack up...")
		}
		if err := hooks.Fire(hooks.EventPostSwitch, hookCtx); err != nil {
			if docker.CoordinatedLifecycle(ctx.Config) {
				return fmt.Errorf("post-switch runtime hook: %w", err)
			}
			cli.Warning(stderr, "post-switch hooks failed: %v", err)
		}
		// Config-file (hooks.toml) post-switch actions run after plugin
		// hooks so a docker:compose action sees a started stack (e.g. the
		// documented `bin/rails db:migrate` recipe). Output to stderr. A
		// required action failing fails the command (B7); the deferred
		// rollback restores the auto-stash.
		if err := runConfigHooksWith(switchHooks, hooks.EventPostSwitch, switchEC); err != nil {
			return err
		}
	}

	stack := stackStatusFor(ctx.Config, targetTree.Path, mgr.DisplayNameForPath)
	reportStack(stderr, stack, jsonOut)

	// Commit the switch: record state and mark it committed so the deferred
	// rollback keeps the auto-stash instead of restoring it. Called only at
	// the point the user is actually moved — right before the terminal
	// directive/relocation for each output mode — so a failure anywhere
	// earlier (hooks, session checks, the tmux client switch itself) still
	// rolls back. Recording last_worktree/last_accessed only here keeps an
	// aborted attempt from corrupting the A↔B toggle or the target's access
	// time.
	commitSwitch := func() {
		if prevWorktree != "" {
			if err := ctx.State.SetLastWorktree(prevWorktree); err != nil {
				log.Printf("failed to set last worktree %q: %v", prevWorktree, err)
			}
		}
		if err := ctx.State.TouchWorktree(targetTree.DisplayName()); err != nil {
			log.Printf("failed to touch worktree %q: %v", targetTree.DisplayName(), err)
		}
		switchCommitted = true
	}

	// JSON output mode: PrintJSON is the success terminal — the machine
	// caller performs the cd — so the switch commits here.
	if jsonOut {
		result := switchResult(targetTree, stack)
		commitSwitch()
		return output.PrintJSON(result)
	}

	// Output directory change command for shell integration
	hasShellIntegration := os.Getenv("GROVE_SHELL") == "1"

	// Now perform the tmux session switch (if inside tmux). This can still
	// fail, so the switch is only committed after it succeeds — a failed
	// client switch leaves the user exactly where they were, and the rollback
	// restores the auto-stash.
	if tmuxMode != tmuxModeOff && sessionName != "" && m.Inside() {
		if err := m.Switch(target); err != nil {
			return err
		}
		tmuxSwitched = true
	}
	commitSwitch()

	// Skip cd directive when tmux switch already moved the user to the
	// target session — emitting cd: here would change the OLD session's
	// directory, not the one the user is now viewing.
	if !tmuxSwitched {
		emitCdOrExplain(stderr, targetTree.Path)
		// In auto mode outside tmux: emit the tmux-attach directive for
		// the shell wrapper, or attach directly without it.
		if tmuxMode == tmuxModeAuto && sessionName != "" {
			if err := attachToSession(m, target, cfg.Tmux.ControlMode, hasShellIntegration, stderr); err != nil {
				return fmt.Errorf("failed to attach session: %w", err)
			}
		}
	}

	return nil
}

// shouldRepointStack reports whether a self-switch (`grove to <current>`) runs
// the Docker switch hooks. It needs three things: external mode, a stack that
// follows a move (--up, or container_switch auto/prompt), and a stack that is
// not already on the target (unset counts). --no-hooks never has side effects.
func shouldRepointStack(external, follows bool, configured string, configuredOK bool, target string, noHooks bool) bool {
	if !external || !follows || noHooks {
		return false
	}
	return !configuredOK || filepath.Clean(configured) != filepath.Clean(target)
}

// selfSwitchStackEvents returns the Docker switch events a self-switch
// (`grove to <current>`) fires, or nil when it leaves the stack alone.
//
// A stack on another worktree gets both events, as a real switch would. With
// --up and nothing to repoint (the stack is already here, or local mode has no
// env file) only post-switch fires: it starts a stack that is down, and
// pre-switch would stop one that is up. Without --up that case stays a no-op.
func selfSwitchStackEvents(external, follows, up bool, configured string, configuredOK bool, target string, noHooks bool) []string {
	if shouldRepointStack(external, follows, configured, configuredOK, target, noHooks) {
		return []string{hooks.EventPreSwitch, hooks.EventPostSwitch}
	}
	if up && !noHooks {
		return []string{hooks.EventPostSwitch}
	}
	return nil
}

// repointSucceeded reports whether the env file, re-read after the hooks ran,
// names the target. It keeps the "Stack is now on" line true in every mode: in agent
// mode the plugin may decline to bring the shared stack and says so itself.
func repointSucceeded(configured string, configuredOK bool, target string) bool {
	return configuredOK && filepath.Clean(configured) == filepath.Clean(target)
}

// usesSharedExternalStack is true in external mode unless agent mode selects
// isolated stacks, where the env file is not what a switch repoints.
func usesSharedExternalStack(cfg *config.Config) bool {
	return cfg.IsExternalDockerMode() && !cfg.AgentMode && !docker.CoordinatedLifecycle(cfg)
}

// runStackSwitchHooks runs only the Docker plugin's switch hooks for the given
// events on the target, exactly as a real switch would (hookConfig carries
// --up, and container_switch and auto_start still apply). It deliberately
// skips the dirty gate, other plugins' hooks, and state recording so the
// A<->B toggle (B18) is unaffected.
func runStackSwitchHooks(ctx *GroveContext, hookConfig *config.Config, mgr *worktree.Manager, targetTree *worktree.Worktree, configuredPath string, events []string, jsonOut bool, stderr *cli.Writer) error {
	plugin := docker.New()
	if err := plugin.Init(ctx.Config); err != nil {
		cli.Warning(stderr, "could not bring the stack: %v", err)
		return err
	}
	registry := hooks.NewRegistry()
	if err := plugin.RegisterHooks(registry); err != nil {
		cli.Warning(stderr, "could not bring the stack: %v", err)
		return err
	}

	from := mgr.DisplayNameForPath(configuredPath)
	hookCtx := &hooks.Context{
		Worktree:         targetTree.DisplayName(),
		PrevWorktree:     from,
		Config:           hookConfig,
		WorktreePath:     targetTree.Path,
		PrevWorktreePath: configuredPath,
		MainPath:         ctx.ProjectRoot,
	}

	for _, event := range events {
		if err := registry.Fire(event, hookCtx); err != nil {
			if docker.CoordinatedLifecycle(ctx.Config) {
				return fmt.Errorf("%s runtime hook: %w", event, err)
			}
			cli.Warning(stderr, "%s hooks failed: %v", event, err)
		}
	}
	// Only a repoint moved the stack; a start-only run found it already here.
	moved := slices.Contains(events, hooks.EventPreSwitch)
	if after, ok := docker.ConfiguredWorktreePath(ctx.Config); moved && !jsonOut && repointSucceeded(after, ok, targetTree.Path) {
		if from == "" {
			cli.Info(stderr, "Stack is now on '%s'", targetTree.DisplayName())
		} else {
			cli.Info(stderr, "Stack is now on '%s' (was on '%s')", targetTree.DisplayName(), from)
		}
	}
	return nil
}

// selfSwitchTmuxEpilogue ensures the target worktree's session exists and is
// reachable when `grove to <current>` runs outside the multiplexer, mirroring the
// session handling a real switch performs, minus hooks/dirty/state (which a
// self-switch deliberately skips, B18).
func selfSwitchTmuxEpilogue(ctx *GroveContext, mgr *worktree.Manager, targetTree *worktree.Worktree, stderr *cli.Writer, here bool) error {
	tmuxMode := resolveTmuxMode(ctx.Config, here)
	m := ctx.Mux()
	if tmuxMode == tmuxModeOff || !m.Available() {
		return nil
	}

	target := muxTarget(mgr, targetTree.DisplayName(), targetTree.Path)
	exists, err := m.Exists(target)
	if err != nil {
		return fmt.Errorf("failed to check session: %w", err)
	}
	if !exists {
		managed, err := ensureSession(m, target, stderr)
		if err != nil {
			return fmt.Errorf("failed to create session: %w", err)
		}
		// Nothing to ready or attach to; the caller already emitted the cd.
		if !managed {
			return nil
		}
		reportEnsured(stderr, m, target)
	}

	if tmuxMode != tmuxModeAuto {
		cli.Success(stderr, "Session '%s' ready", target.Name)
		cli.Faint(stderr, "Run: %s", attachHint(m, target))
		return nil
	}

	if err := attachToSession(m, target, ctx.Config.Tmux.ControlMode, os.Getenv("GROVE_SHELL") == "1", stderr); err != nil {
		return fmt.Errorf("failed to attach session: %w", err)
	}
	return nil
}

// effectiveTmuxMode returns the session mode after per-invocation overrides.
// Agent mode turns session handling off to prevent terminal takeover. A "here"
// placement does the same without implying agent Docker isolation.
func effectiveTmuxMode(mode string, agentMode, here bool) string {
	if agentMode || here {
		return tmuxModeOff
	}
	return mode
}

// resolveTmuxMode returns the effective session mode for this invocation: the
// configured mode (defaulting to "auto" when unset) filtered through the
// placement. Shared by performSwitch and `grove open` so the defaulting rule
// can't drift between them. Hooks do not depend on it.
func resolveTmuxMode(cfg *config.Config, here bool) string {
	mode := cfg.Tmux.Mode
	if mode == "" {
		mode = tmuxModeAuto
	}
	return effectiveTmuxMode(mode, cfg.AgentMode, landsHere(cfg, here))
}

// handleDirectoryDrift detects if a session's active pane has drifted from the
// worktree root and corrects it based on the configured on_switch mode.
func handleDirectoryDrift(m mux.Multiplexer, target mux.Target, worktreePath, onSwitch string, stderr *cli.Writer) {
	pane, err := m.PaneInfo(target)
	if err != nil {
		log.Printf("failed to get pane info for drift check on %q: %v", target.Name, err)
		return
	}

	if mux.SamePath(pane.CurrentPath, worktreePath) {
		return
	}

	if !pane.IsShell() {
		return
	}

	switch onSwitch {
	case "warn":
		cli.Warning(stderr, "session directory drifted from %s", worktreePath)
	case "ignore":
		// Do nothing
	default: // "reset" or ""
		// Single-quote for shell safety. The path derives from the repo's
		// parent directory plus the naming pattern (and externally created
		// worktrees can live anywhere), so it may legally contain single
		// quotes — escape them with the standard '\'' idiom.
		if err := m.SendCommand(target, "cd "+shellSingleQuote(worktreePath)); err != nil {
			log.Printf("failed to reset directory in session %q: %v", target.Name, err)
		}
	}
}

// shellSingleQuote wraps s in single quotes for safe interpolation into a
// POSIX shell command line, escaping embedded single quotes with '\”.
func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func init() {
	toFlags.register(toCmd)
	addDeprecatedNoTmuxFlag(toCmd, &toFlags.here)
	rootCmd.AddCommand(toCmd)
}

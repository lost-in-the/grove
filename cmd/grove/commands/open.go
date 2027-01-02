package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/internal/log"
	"github.com/lost-in-the/grove/internal/mux"
	"github.com/lost-in-the/grove/internal/output"
	"github.com/lost-in-the/grove/internal/worktree"
)

var (
	openNoCreate bool
	openCommand  string
	openNoPopup  bool
	openFlags    createFlags
	openHere     bool
)

func init() {
	openCmd.Flags().BoolVar(&openNoCreate, "no-create", false, "Only attach to existing worktree, error if not found")
	openCmd.Flags().StringVar(&openCommand, "command", "", "Override session command")
	openCmd.Flags().BoolVar(&openNoPopup, "no-popup", false, "Skip popup, switch or attach to the session instead")
	openFlags.registerJSON(openCmd)
	openFlags.registerStack(openCmd)
	addHereFlag(openCmd, &openHere)
	rootCmd.AddCommand(openCmd)
}

var openCmd = &cobra.Command{
	Annotations:       map[string]string{createsWorktreesAnnotation: "true"},
	Use:               "open [name]",
	Aliases:           []string{"o"},
	Short:             "Open a worktree session (create if needed)",
	ValidArgsFunction: completeWorktreeNames,
	Long: `Open a worktree by creating it if needed, ensuring its session exists,
launching the configured session command, and attaching.

Use --here to stay in the shell or pane you are in: the worktree is created
if needed, and grove only changes directory. No session is created and the
session command does not run. To do that every time, set
[session] open_in = "here".

This is idempotent — safe to run repeatedly. If the worktree and session
already exist, it reattaches without recreating.

The session command is configured in .grove/config.toml:

  [session]
  command = "claude"   # What to run (default: shell)
  popup = true         # Use tmux display-popup
  popup_width = "80%"
  popup_height = "80%"

Examples:
  grove open feature-x              # Create if needed + attach + launch command
  grove open feature-x --no-create  # Attach only, error if doesn't exist
  grove open feature-x --command sh # Override the session command`,
	Args: cobra.MaximumNArgs(1),
	RunE: RequireGroveContext(func(cmd *cobra.Command, args []string, ctx *GroveContext) (retErr error) {
		w := cli.NewStdout()
		stderr := cli.NewStderr()

		// Set only when this command creates the worktree. The exit waits for
		// the end so the session and result are not cut short.
		var created *provisioning
		defer func() {
			if retErr == nil && created != nil {
				created.exitIfIncomplete()
			}
		}()

		var name string
		if len(args) == 0 {
			selected, err := selectWorktree(ctx, "Open which worktree?")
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

		mgr, err := ctx.WorktreeManager()
		if err != nil {
			return err
		}

		// Step 1: Ensure worktree exists
		wt, err := mgr.Find(name)
		if err != nil {
			return fmt.Errorf("failed to find worktree '%s': %w", name, err)
		}

		if wt == nil {
			if err := ctx.RequireConfig("create the worktree"); err != nil {
				return err
			}
			if openNoCreate {
				return fmt.Errorf("worktree '%s' not found (use 'grove open %s' without --no-create to create it)", name, name)
			}

			// Only reached when creating a brand-new worktree (Find matched
			// nothing), so validate the name before it becomes a path/branch.
			if msg := worktree.ValidateWorktreeName(name); msg != "" {
				return fmt.Errorf("invalid worktree name '%s': %s", name, msg)
			}

			// Create the worktree
			branchName := name
			if err := mgr.Create(name, branchName); err != nil {
				return fmt.Errorf("failed to create worktree: %w", err)
			}

			// Post-create setup: find, symlink, state, hooks, docker
			var prov provisioning
			wt, prov, err = setupCreatedWorktree(ctx, mgr, name, branchName, worktreeSetupOpts{
				NoDocker:   openFlags.noDocker,
				Up:         openFlags.up,
				JSONOutput: openFlags.json,
			}, w)
			if err != nil {
				return err
			}
			created = &prov

			if !openFlags.json {
				cli.Success(w, "Created worktree '%s'", name)
			}
		}

		// Operate on the resolved short name, not the raw argument — Find also
		// matches by branch or full directory name, and the canonical tmux
		// session name and state key are both keyed on the short name (B21).
		displayName := wt.DisplayName()
		if created == nil {
			ctx.warnConfigFallback()
			// auto_up is about new worktrees. On one that exists, only an
			// explicit --up brings the stack.
			if openFlags.up {
				if err := autoStartDocker(w, ctx.Config, wt.Path, true, false, openFlags.json); err != nil {
					return err
				}
			}
		}

		// Record the access before any tmux branching: agent-mode and
		// tmux-off users reach worktrees through `grove open` too, and
		// skipping the touch on that path made `grove trim` flag their
		// actively-used worktrees as stale.
		if err := ctx.State.TouchWorktree(displayName); err != nil {
			log.Printf("failed to touch worktree %q: %v", displayName, err)
		}

		// Step 2: Ensure the session exists, unless agent mode, a "here"
		// placement, or mode "off" suppresses it (grove open outside the
		// multiplexer would otherwise run a blocking attach and take over an
		// agent's terminal, the thing agent mode exists to prevent).
		tmuxMode := resolveTmuxMode(ctx.Config, openHere)

		m := ctx.Mux()
		if tmuxMode == tmuxModeOff || !m.Available() {
			if openFlags.json {
				return printOpenJSON(wt, displayName, created)
			}
			if !m.Available() {
				cli.Faint(stderr, "no terminal multiplexer available, skipping session management")
			}
			// Only emit the raw cd: protocol line when the shell wrapper is
			// listening; otherwise explain how to switch manually.
			emitCdOrExplain(stderr, wt.Path)
			return nil
		}

		target := muxTarget(mgr, displayName, wt.Path)
		sessionName := target.Name
		sessionExists, err := m.Exists(target)
		if err != nil {
			return fmt.Errorf("failed to check session: %w", err)
		}

		// Determine the session command
		sessionCmd := ctx.Config.Session.Command
		if openCommand != "" {
			sessionCmd = openCommand
		}

		sessionManaged := true
		if !sessionExists {
			// Create session with command if configured
			err := m.EnsureWithCommand(target, sessionCmd)
			switch {
			case err == nil && locatedIn(m, target) != "":
				// The backend adopted an existing session from another server
				// (herdr's named sessions) and left its panes alone: that is
				// an existing session, so the command goes through the
				// existing-session path below rather than being claimed here.
				if !openFlags.json {
					reportEnsured(w, m, target)
				}
				sessionExists = true
			case err == nil:
				if !openFlags.json {
					if sessionCmd != "" {
						cli.Success(w, "Created session '%s' running '%s'", sessionName, sessionCmd)
					} else {
						cli.Success(w, "Created session '%s'", sessionName)
					}
				}
			case mux.ErrUnmanaged(err):
				// The backend declines this target — herdr does when its
				// server is unusable or the path is not a worktree it can
				// open. There is no pane to launch the session command into
				// and nothing to attach to.
				warnDegraded(w, err)
				sessionManaged = false
			default:
				return fmt.Errorf("failed to create session: %w", err)
			}
		}
		if sessionExists && sessionCmd != "" {
			// Session exists — check if command is already running
			pane, pErr := m.PaneInfo(target)
			if pErr == nil && pane.IsShell() && pane.CurrentCommand != sessionCmd {
				if err := m.SendCommand(target, sessionCmd); err != nil {
					if !openFlags.json {
						cli.Warning(w, "Session exists but failed to launch '%s': %v", sessionCmd, err)
					}
				} else if !openFlags.json {
					cli.Success(w, "Launched '%s' in existing session", sessionCmd)
				}
			}
		}

		// JSON output mode
		if openFlags.json {
			return printOpenJSON(wt, displayName, created)
		}

		// No session is being managed for this target: land the shell in the
		// worktree and stop, exactly as `mode = "off"` would.
		if !sessionManaged {
			emitCdOrExplain(stderr, wt.Path)
			return nil
		}

		// Step 3: Attach — popup or switch/attach
		usePopup := ctx.Config.Session.Popup != nil && *ctx.Config.Session.Popup && !openNoPopup

		if usePopup && m.Inside() {
			// Popup placement is a tmux capability; herdr exposes overlays only
			// through its plugin pane surface. Backends without it fall through
			// to a plain switch rather than silently doing nothing.
			if p, ok := m.(mux.Popuper); ok {
				return p.Popup(target, ctx.Config.Session.PopupWidth, ctx.Config.Session.PopupHeight)
			}
		}

		// Standard attach/switch
		if m.Inside() {
			return m.Switch(target)
		}

		// Outside the multiplexer: land the shell in the worktree too, so a
		// detach leaves the user in the right directory.
		hasShellIntegration := os.Getenv("GROVE_SHELL") == "1"
		if hasShellIntegration {
			cli.Directive("cd", wt.Path)
		}
		return attachToSession(m, target, ctx.Config.Tmux.ControlMode, hasShellIntegration, stderr)
	}),
}

// printOpenJSON prints the result object. created is nil when the worktree
// already existed.
func printOpenJSON(wt *worktree.Worktree, name string, created *provisioning) error {
	result := output.NewWorktreeResult{
		SwitchTo: wt.Path,
		Name:     name,
		Branch:   wt.Branch,
		Path:     wt.Path,
		Created:  created != nil,
	}
	if created != nil {
		result.Provisioned, result.FileSetup = created.jsonFields()
	}
	return output.PrintJSON(result)
}

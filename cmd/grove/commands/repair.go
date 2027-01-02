package commands

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/internal/exitcode"
	"github.com/lost-in-the/grove/internal/mux"
	"github.com/lost-in-the/grove/internal/state"
	"github.com/lost-in-the/grove/internal/worktree"
	"github.com/lost-in-the/grove/plugins/docker"
)

var (
	repairDryRun bool
)

// RepairIssue represents a single repair issue found
type RepairIssue struct {
	Type        string // "orphan_state", "missing_state", "orphan_tmux", "corrupt_state"
	Description string
	Action      string
	Resolved    bool
	// Session is the orphaned session, for "orphan_tmux". The type keeps its
	// name under every backend.
	Session mux.Session
}

var repairCmd = &cobra.Command{
	Use:   "repair",
	Short: "Repair state and worktree inconsistencies",
	Long: `Detect and repair inconsistencies between grove state and actual worktrees.

Repairs performed:
  1. Remove state entries for missing worktree directories
  2. Add state entries for worktrees not tracked in state
  3. Offer to kill orphaned sessions (tmux sessions or herdr workspaces
     whose worktree is gone)
  4. Reinitialize corrupted state file

Examples:
  grove repair           # Detect and fix issues
  grove repair --dry-run # Show what would be fixed without making changes`,
	RunE: RequireGroveContext(func(cmd *cobra.Command, args []string, ctx *GroveContext) error {
		mgr, err := ctx.WorktreeManager()
		if err != nil {
			return err
		}

		projectName := mgr.GetProjectName()
		issues := []RepairIssue{}

		// 1. Get actual git worktrees
		gitWorktrees, err := mgr.List()
		if err != nil {
			return fmt.Errorf("failed to list git worktrees: %w", err)
		}

		// Build map of git worktree paths
		gitWorktreeByPath := make(map[string]*worktree.Worktree)
		gitWorktreeByName := make(map[string]*worktree.Worktree)
		for _, wt := range gitWorktrees {
			gitWorktreeByPath[wt.Path] = wt
			gitWorktreeByName[wt.ShortName] = wt
		}

		// 2. Check state entries against actual worktrees
		stateWorktrees := ctx.State.ListWorktrees()
		for _, name := range stateWorktrees {
			ws, _ := ctx.State.GetWorktree(name)
			if ws == nil {
				continue
			}

			// Check if the path still exists
			if _, err := os.Stat(ws.Path); os.IsNotExist(err) {
				issues = append(issues, RepairIssue{
					Type:        "orphan_state",
					Description: fmt.Sprintf("State entry '%s' points to missing directory: %s", name, ws.Path),
					Action:      fmt.Sprintf("Remove '%s' from state", name),
				})
			}
		}

		// 3. Check git worktrees not in state
		for _, wt := range gitWorktrees {
			if wt.IsMain {
				continue // Main worktree doesn't need state entry
			}

			// Check if worktree is in state
			ws, _ := ctx.State.GetWorktree(wt.ShortName)
			if ws == nil {
				issues = append(issues, RepairIssue{
					Type:        "missing_state",
					Description: fmt.Sprintf("Worktree '%s' at %s not tracked in state", wt.ShortName, wt.Path),
					Action:      fmt.Sprintf("Add '%s' to state", wt.ShortName),
				})
			}
		}

		// 4. Check for orphaned multiplexer sessions
		if m := ctx.Mux(); m.Available() {
			sessions, err := m.List()
			if err == nil {
				for _, session := range orphanSessions(projectName, sessions, gitWorktrees) {
					issues = append(issues, orphanSessionIssue(m.Backend(), session))
				}
			}
		}

		// Display findings — use stderr so output is visible through shell wrapper
		if len(issues) == 0 {
			fmt.Fprintln(os.Stderr, "No issues found. State is consistent with worktrees.")
			return nil
		}

		fmt.Fprintf(os.Stderr, "Found %d issue(s):\n\n", len(issues))
		for i, issue := range issues {
			fmt.Fprintf(os.Stderr, "  %d. [%s] %s\n", i+1, issue.Type, issue.Description)
			fmt.Fprintf(os.Stderr, "     Action: %s\n\n", issue.Action)
		}

		if repairDryRun {
			fmt.Fprintln(os.Stderr, "Dry run - no changes made.")
			return nil
		}

		if docker.CoordinatedLifecycle(ctx.Config) {
			for _, issue := range issues {
				if issue.Type == "orphan_state" {
					return fmt.Errorf("runtime reconciliation required; orphan state retained for agent-enabled project (use repair --dry-run to inspect)")
				}
			}
		}

		// Prompt for confirmation
		if !cli.IsInteractive() {
			fmt.Fprintln(os.Stderr, "Non-interactive mode: use --dry-run to preview or run interactively to repair")
			return nil
		}

		// State repairs (orphan_state/missing_state) are confirmed together — they're
		// derived from this project's own git worktree list, so low-risk. orphan_tmux
		// is confirmed per-session below instead: the backend listing returns every
		// session on the server, and for a session that reports no path the
		// "starts with {project}-" prefix match can't tell this project's sessions
		// apart from a sibling project whose name shares the prefix (e.g. "grove" vs
		// "grove-web-checkout"). A single blanket "yes" must not be enough to kill a
		// live session that may belong to someone else.
		hasStateIssues := false
		for _, issue := range issues {
			if issue.Type == "orphan_state" || issue.Type == "missing_state" {
				hasStateIssues = true
				break
			}
		}

		confirmedState := false
		if hasStateIssues {
			confirmed, err := cli.Confirm("Proceed with state repairs?", false)
			if err != nil && !errors.Is(err, cli.ErrPromptCanceled) {
				fmt.Fprintf(os.Stderr, "%v\n", err)
			}
			confirmedState = confirmed
		}

		// Perform repairs
		repaired := 0
		failed := 0
		skipped := 0

		for i := range issues {
			issue := &issues[i]
			switch issue.Type {
			case "orphan_state":
				if !confirmedState {
					skipped++
					continue
				}
				// Extract name from description (hacky but works)
				name := extractQuotedName(issue.Description)
				if err := ctx.State.RemoveWorktree(name); err != nil {
					fmt.Fprintf(os.Stderr, "  Failed to remove '%s' from state: %v\n", name, err)
					failed++
				} else {
					fmt.Fprintf(os.Stderr, "  Removed '%s' from state\n", name)
					issue.Resolved = true
					repaired++
				}

			case "missing_state":
				if !confirmedState {
					skipped++
					continue
				}
				// Find the worktree and add it to state
				name := extractQuotedName(issue.Description)
				if wt, exists := gitWorktreeByName[name]; exists {
					now := time.Now()
					ws := &state.WorktreeState{
						Path:           wt.Path,
						Branch:         wt.Branch,
						CreatedAt:      now, // Best guess
						LastAccessedAt: now,
					}
					if err := ctx.State.AddWorktree(name, ws); err != nil {
						fmt.Fprintf(os.Stderr, "  Failed to add '%s' to state: %v\n", name, err)
						failed++
					} else {
						fmt.Fprintf(os.Stderr, "  Added '%s' to state\n", name)
						issue.Resolved = true
						repaired++
					}
				}

			case "orphan_tmux":
				m := ctx.Mux()
				label := sessionLabel(m.Backend(), issue.Session)
				confirmed, err := cli.Confirm(orphanSessionPrompt(m.Backend(), issue.Session), false)
				if err != nil && !errors.Is(err, cli.ErrPromptCanceled) {
					fmt.Fprintf(os.Stderr, "%v\n", err)
				}
				if !confirmed {
					skipped++
					continue
				}
				if err := killOrphanSession(m, issue.Session); err != nil {
					fmt.Fprintf(os.Stderr, "  Failed to kill %s: %v\n", label, err)
					failed++
				} else {
					fmt.Fprintf(os.Stderr, "  Killed %s\n", label)
					issue.Resolved = true
					repaired++
				}
			}
		}

		if repaired == 0 && failed == 0 {
			fmt.Fprintln(os.Stderr, "Canceled")
			os.Exit(exitcode.UserCancelled)
		}
		if skipped > 0 {
			fmt.Fprintf(os.Stderr, "%d issue(s) skipped (not confirmed)\n", skipped)
		}

		fmt.Fprintf(os.Stderr, "\nRepairs complete: %d fixed, %d failed\n", repaired, failed)

		if failed > 0 {
			os.Exit(exitcode.WorktreeMissing)
		}

		return nil
	}),
}

// orphanSessions returns the sessions that belong to this project and have no
// worktree behind them.
//
// A session that reports its checkout path (herdr) is judged by that path and
// never by its label, which a user can change and another repository can
// share. It is an orphan only when its repository is this one and no
// registered worktree claims it: by path, or by label when the recorded path
// went stale, as it does after a rename. A session with a path and any other
// repository is not ours.
//
// A session that reports no path (tmux) is judged by its label alone, see
// sessionWorktreeName.
func orphanSessions(projectName string, sessions []mux.Session, worktrees []*worktree.Worktree) []mux.Session {
	ix := mux.NewIndex(sessions)
	claimed := make(map[string]bool, len(worktrees))
	names := make(map[string]bool, len(worktrees))
	repoRoot := ""
	for _, wt := range worktrees {
		names[wt.ShortName] = true
		if wt.IsMain {
			repoRoot = wt.Path
		}
		if s, ok := ix.Lookup(muxLookupTarget(projectName, wt.ShortName, wt.Path)); ok {
			claimed[s.ID] = true
		}
	}

	var orphans []mux.Session
	for _, s := range sessions {
		if s.Path == "" {
			if name, ok := sessionWorktreeName(projectName, s.Name); ok && !names[name] {
				orphans = append(orphans, s)
			}
			continue
		}
		if claimed[s.ID] || !mux.SamePath(s.Repo, repoRoot) || isWorktreePath(s.Path, worktrees) {
			continue
		}
		orphans = append(orphans, s)
	}
	return orphans
}

func isWorktreePath(path string, worktrees []*worktree.Worktree) bool {
	for _, wt := range worktrees {
		if mux.SamePath(path, wt.Path) {
			return true
		}
	}
	return false
}

// sessionLabel names a session for a person, with the backend it lives in.
func sessionLabel(backend mux.Backend, s mux.Session) string {
	return fmt.Sprintf("%s session '%s'", backend, s.Name)
}

func orphanSessionIssue(backend mux.Backend, s mux.Session) RepairIssue {
	label := sessionLabel(backend, s)
	description := fmt.Sprintf("%s has no corresponding worktree", label)
	if s.Path != "" {
		description = fmt.Sprintf("%s points at %s, which is not a worktree of this project", label, s.Path)
	}
	return RepairIssue{
		Type:        "orphan_tmux",
		Description: description,
		Action:      fmt.Sprintf("Kill %s", label),
		Session:     s,
	}
}

func orphanSessionPrompt(backend mux.Backend, s mux.Session) string {
	if s.Path != "" {
		return fmt.Sprintf("Kill %s (%s)?", sessionLabel(backend, s), s.Path)
	}
	return fmt.Sprintf("Kill %s? (may belong to a different project sharing this name prefix)", sessionLabel(backend, s))
}

// killOrphanSession closes the listed session itself where the backend can
// (see mux.SessionKiller), and otherwise the session its name and path find.
func killOrphanSession(m mux.Multiplexer, s mux.Session) error {
	if k, ok := m.(mux.SessionKiller); ok {
		return k.KillSession(s)
	}
	return m.Kill(mux.Target{Name: s.Name, Path: s.Path})
}

// sessionWorktreeName reports whether a server-wide multiplexer session could
// plausibly belong to this project, and if so, the worktree name it would
// correspond to.
//
// The backend's session list (ctx.Mux().List()) returns every session on the
// server, not just this project's — a sibling project whose name shares this
// project's name as a prefix (e.g. "grove" vs "grove-web") produces sessions
// that also start with "{project}-", and a bare TrimPrefix can't tell them
// apart from this project's own worktree sessions. Round-tripping the trimmed
// candidate back through worktree.TmuxSessionName rules out names that could
// never have been produced for THIS project: most notably a sibling's own
// root session (e.g. "grove-web"'s root session is literally "grove-web"),
// where the trimmed remainder happens to be the reserved name "root" —
// TmuxSessionName treats "root" specially and returns just the project name,
// never "{project}-root", so a session named that way cannot be this
// project's.
//
// This narrows false positives but does not fully disambiguate: a sibling
// project's own worktree sessions (e.g. "grove-web-checkout" for project
// "grove-web") are structurally indistinguishable from a same-named worktree
// of this project and still pass. That residual ambiguity is why orphan_tmux
// kills are confirmed individually by the caller rather than resolved here.
//
// Only sessions that report no checkout path are matched this way.
func sessionWorktreeName(projectName, sessionName string) (string, bool) {
	prefix := projectName + "-"
	if !strings.HasPrefix(sessionName, prefix) {
		return "", false
	}
	candidate := strings.TrimPrefix(sessionName, prefix)
	if worktree.TmuxSessionName(projectName, candidate) != sessionName {
		return "", false
	}
	return candidate, true
}

// extractQuotedName extracts the first single-quoted token from a description string.
// Used for both worktree names ("State entry 'name' ...") and session names ("Session 'name' ...").
func extractQuotedName(desc string) string {
	start := strings.Index(desc, "'")
	if start < 0 {
		return ""
	}
	end := strings.Index(desc[start+1:], "'")
	if end < 0 {
		return ""
	}
	return desc[start+1 : start+1+end]
}

func init() {
	repairCmd.Flags().BoolVar(&repairDryRun, "dry-run", false, "Show what would be repaired without making changes")
	rootCmd.AddCommand(repairCmd)
}

package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/internal/cmdexec"
	"github.com/lost-in-the/grove/internal/exitcode"
	"github.com/lost-in-the/grove/internal/git"
	"github.com/lost-in-the/grove/internal/log"
)

var (
	cleanOlderThan      int
	cleanIncludeDirty   bool
	cleanDryRun         bool
	cleanKeepBranches   bool
	cleanDeleteBranches bool
)

// CleanCandidate represents a worktree that may be cleaned
type CleanCandidate struct {
	Name          string
	Path          string
	Branch        string
	LastAccess    time.Time
	DaysSince     int
	IsDirty       bool
	ExcludeReason string // If set, worktree cannot be cleaned
}

var cleanCmd = &cobra.Command{
	Use:     "trim",
	Aliases: []string{"prune", "clean", "tm"},
	Short:   "Trim old unused worktrees",
	Long: `Trim worktrees that haven't been accessed recently.

By default, targets worktrees not accessed in 30 days.
Dirty worktrees are excluded unless --include-dirty is specified.
After removing worktrees, you'll be prompted to delete associated branches.

Always excludes:
  - Root/main worktree
  - Current worktree
  - Protected worktrees (configured in config.toml)
  - Environment worktrees (--mirror)

This command ALWAYS prompts for confirmation, even in non-interactive mode.

Examples:
  grove trim                      # Trim worktrees older than 30 days
  grove trim --older-than 7       # Trim worktrees older than 7 days
  grove trim --include-dirty      # Include dirty worktrees
  grove trim --delete-branches    # Delete branches without prompting
  grove trim --keep-branches      # Keep all branches
  grove trim --dry-run            # Show what would be trimmed`,
	RunE: RequireGroveContext(func(cmd *cobra.Command, args []string, ctx *GroveContext) error {
		w := cli.NewStdout()

		mgr, err := ctx.WorktreeManager()
		if err != nil {
			return err
		}

		cfg := ctx.Config

		// CurrentPath avoids the porcelain listing + per-worktree dirty
		// check that GetCurrent would do — clean only needs the path.
		currentPath, _ := mgr.CurrentPath()

		// List all worktrees
		trees, err := mgr.List()
		if err != nil {
			return fmt.Errorf("failed to list worktrees: %w", err)
		}

		projectName := mgr.GetProjectName()
		now := time.Now()

		candidates := []CleanCandidate{}

		for _, tree := range trees {
			candidate := CleanCandidate{
				Name:    tree.ShortName,
				Path:    tree.Path,
				Branch:  tree.Branch,
				IsDirty: tree.IsDirty,
			}

			// Get last access time from state, falling back to the worktree's
			// HEAD commit time when state is missing or has zero-value timestamps.
			// Commit time is a more honest "last activity" proxy than directory
			// mtime, which gets bumped by routine churn (e.g. `npm install`).
			ws, _ := ctx.State.GetWorktree(tree.ShortName)
			candidate.DaysSince = -1 // sentinel meaning "unknown"
			if ws != nil && !ws.LastAccessedAt.IsZero() {
				candidate.LastAccess = ws.LastAccessedAt
				candidate.DaysSince = int(now.Sub(ws.LastAccessedAt).Hours() / 24)
			} else if t, ok := worktreeHeadTime(tree.Path); ok {
				candidate.LastAccess = t
				candidate.DaysSince = int(now.Sub(t).Hours() / 24)
			}

			// Check exclusions
			if tree.IsMain {
				candidate.ExcludeReason = "root worktree"
			} else if tree.Path == currentPath {
				candidate.ExcludeReason = "current worktree"
			} else if cfg != nil && cfg.IsProtected(tree.ShortName) {
				candidate.ExcludeReason = "protected"
			} else if ws != nil && ws.Environment {
				candidate.ExcludeReason = "environment worktree"
			} else if tree.IsDirty && !cleanIncludeDirty {
				candidate.ExcludeReason = "dirty (use --include-dirty)"
			} else if candidate.DaysSince < 0 {
				// Unknown age (no state timestamp, no reachable HEAD time) — never
				// trim it. We can't confirm it's older than the threshold, and a
				// negative sentinel used to slip past the age check as eligible (B24).
				candidate.ExcludeReason = "last access unknown"
			} else if candidate.DaysSince < cleanOlderThan {
				candidate.ExcludeReason = fmt.Sprintf("accessed %d days ago (threshold: %d)", candidate.DaysSince, cleanOlderThan)
			}

			candidates = append(candidates, candidate)
		}

		// Filter to cleanable candidates
		cleanable := []CleanCandidate{}
		for _, c := range candidates {
			if c.ExcludeReason == "" {
				cleanable = append(cleanable, c)
			}
		}

		if len(cleanable) == 0 {
			cli.Info(w, "No worktrees eligible for cleanup.")
			if len(candidates) > 0 {
				_, _ = fmt.Fprintln(w)
				cli.Header(w, "Excluded worktrees")
				for _, c := range candidates {
					if c.ExcludeReason != "" {
						cli.Faint(w, "  %s - %s", c.Name, c.ExcludeReason)
					}
				}
			}
			return nil
		}

		// Display candidates
		cli.Header(w, "Found %d worktree(s) eligible for cleanup", len(cleanable))
		for _, c := range cleanable {
			dirtyMark := ""
			if c.IsDirty {
				dirtyMark = " [dirty]"
			}
			_, _ = fmt.Fprintf(w, "  %s ", c.Name)
			ageStr := fmt.Sprintf("%d days since last access", c.DaysSince)
			if c.DaysSince < 0 {
				ageStr = "last access unknown"
			}
			cli.Faint(w, "  (%s) - %s%s", c.Branch, ageStr, dirtyMark)
		}

		if cleanDryRun {
			_, _ = fmt.Fprintln(w)
			cli.Info(w, "Dry run - no changes made.")
			return nil
		}

		// ALWAYS prompt - mandatory confirmation. Require typing the literal
		// word "yes" rather than using cli.Confirm: the operation is permanently
		// destructive (worktree + tmux removal, no undo), and the trim spec
		// requires this confirmation to work in non-interactive mode too.
		// cli.ReadLine handles Ctrl+C/ESC and falls back to cooked-mode read for
		// piped stdin, so scripted `echo yes | grove trim` still works.
		_, _ = fmt.Fprintln(w)
		cli.Warning(w, "This will permanently remove %d worktree(s) and their associated tmux sessions.", len(cleanable))

		response, err := cli.ReadLine("Type 'yes' to confirm: ")
		if err != nil || response != "yes" {
			if err != nil && !errors.Is(err, cli.ErrPromptCanceled) {
				cli.Error(w, "%v", err)
			}
			fmt.Println("Canceled")
			os.Exit(exitcode.UserCancelled)
		}

		// Perform cleanup
		removed := 0
		failed := 0
		removedBranches := []string{}

		for _, c := range cleanable {
			// Shared removal sequence (same as `grove rm`): pre-remove hooks
			// — including the plugin hook that stops agent Docker stacks —
			// git removal, state cleanup, and tmux session kill.
			// force only when the user opted into removing dirty worktrees;
			// otherwise a plain removal is used and git-locked/dirty trees are
			// surfaced rather than force-deleted.
			if err := removeWorktreeWithHooks(ctx, mgr, w, projectName, c.Name, c.Path, c.Branch, cleanIncludeDirty); err != nil {
				cli.Warning(w, "Failed to remove '%s': %v", c.Name, err)
				failed++
				continue
			}

			// User + plugin post-remove hooks (branch deletion is batched
			// after the loop, unlike `grove rm`)
			firePostRemoveHooks(ctx, w, projectName, c.Name, c.Path, c.Branch)

			removed++

			// Track branch for later deletion
			if c.Branch != "" {
				removedBranches = append(removedBranches, c.Branch)
			}
		}

		_, _ = fmt.Fprintln(w)
		cli.Info(w, "Cleanup complete: %d removed, %d failed", removed, failed)
		if failed > 0 {
			return fmt.Errorf("%d worktree removals failed; retained worktrees require inspection", failed)
		}

		// Handle branch deletion
		if len(removedBranches) > 0 && !cleanKeepBranches {
			if err := handleBatchBranchDeletion(ctx.ProjectRoot, removedBranches, cleanDeleteBranches); err != nil {
				cli.Warning(w, "Branch cleanup: %v", err)
			}
		}

		return nil
	}),
}

// BranchInfo holds branch status for batch processing
type BranchInfo struct {
	Name          string
	Status        *git.BranchStatus
	SafeToDelete  bool
	StatusSummary string
}

// worktreeHeadTime returns the commit time of HEAD in the given worktree,
// used as a fallback "last activity" proxy when state has no timestamp.
// Returns ok=false if the path is unreadable as a git worktree.
func worktreeHeadTime(path string) (time.Time, bool) {
	out, err := cmdexec.Output(context.TODO(), "git", []string{"log", "-1", "--format=%ct", "HEAD"}, path, cmdexec.GitLocal)
	if err != nil {
		return time.Time{}, false
	}
	secs, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(secs, 0), true
}

func collectBranchInfos(branchMgr *git.BranchManager, branches []string) []BranchInfo {
	var infos []BranchInfo
	for _, branch := range branches {
		status, err := branchMgr.GetStatus(branch, "")
		if err != nil {
			log.Printf("skipping branch %q during cleanup: %v", branch, err)
			continue
		}
		if status.UsedByWorktree != "" {
			continue
		}
		infos = append(infos, classifyBranch(branch, status))
	}
	return infos
}

func classifyBranch(name string, status *git.BranchStatus) BranchInfo {
	info := BranchInfo{Name: name, Status: status}
	switch {
	case status.IsMerged && status.UnpushedCount == 0:
		info.SafeToDelete = true
		info.StatusSummary = "merged, safe to delete"
	case status.UnpushedCount > 0:
		info.StatusSummary = fmt.Sprintf("%d unpushed commit(s)", status.UnpushedCount)
	default:
		info.StatusSummary = "not merged"
	}
	return info
}

func deleteBranches(w *cli.Writer, branchMgr *git.BranchManager, infos []BranchInfo, forceAll bool) {
	deleted := 0
	for _, info := range infos {
		force := forceAll || !info.SafeToDelete
		if err := branchMgr.Delete(info.Name, force); err != nil {
			cli.Warning(w, "Failed to delete branch '%s': %v", info.Name, err)
		} else {
			cli.Success(w, "Deleted branch '%s'", info.Name)
			deleted++
		}
	}
	if deleted > 0 {
		cli.Info(w, "Deleted %d branch(es)", deleted)
	}
}

func displayBranchSummary(w *cli.Writer, infos []BranchInfo) {
	_, _ = fmt.Fprintln(w)
	cli.Header(w, "Associated branches")
	hasUnsafe := false
	for _, info := range infos {
		if !info.SafeToDelete {
			hasUnsafe = true
			cli.Warning(w, "%s (%s)", info.Name, info.StatusSummary)
		} else {
			_, _ = fmt.Fprintf(w, "  • %s ", info.Name)
			cli.Faint(w, "  (%s)", info.StatusSummary)
		}
	}
	if hasUnsafe {
		_, _ = fmt.Fprintln(w)
		cli.Warning(w, "Some branches have unpushed commits or are not merged")
	}
}

// handleBatchBranchDeletion handles batch deletion of branches after grove clean
func handleBatchBranchDeletion(repoPath string, branches []string, forceDelete bool) error {
	w := cli.NewStdout()

	branchMgr, err := git.NewBranchManager(repoPath)
	if err != nil {
		return fmt.Errorf("failed to initialize branch manager: %w", err)
	}

	branchInfos := collectBranchInfos(branchMgr, branches)
	if len(branchInfos) == 0 {
		return nil
	}

	if forceDelete {
		deleteBranches(w, branchMgr, branchInfos, true)
		return nil
	}

	displayBranchSummary(w, branchInfos)

	question := fmt.Sprintf("Delete %d associated branch(es)?", len(branchInfos))
	confirmed, err := cli.Confirm(question, false)
	if err != nil {
		cli.Info(w, "Branches not deleted (use --delete-branches or --keep-branches)")
		return nil
	}

	if confirmed {
		deleteBranches(w, branchMgr, branchInfos, false)
	} else {
		cli.Info(w, "Kept all branches")
	}

	return nil
}

func init() {
	cleanCmd.Flags().IntVar(&cleanOlderThan, "older-than", 30, "Remove worktrees not accessed in this many days")
	cleanCmd.Flags().BoolVar(&cleanIncludeDirty, "include-dirty", false, "Include worktrees with uncommitted changes")
	cleanCmd.Flags().BoolVar(&cleanDryRun, "dry-run", false, "Show what would be cleaned without making changes")
	cleanCmd.Flags().BoolVar(&cleanKeepBranches, "keep-branches", false, "Do not delete associated branches")
	cleanCmd.Flags().BoolVar(&cleanDeleteBranches, "delete-branches", false, "Delete associated branches without prompting")
	cleanCmd.MarkFlagsMutuallyExclusive("keep-branches", "delete-branches")
	rootCmd.AddCommand(cleanCmd)
}

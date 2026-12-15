package commands

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/internal/exitcode"
	"github.com/lost-in-the/grove/internal/output"
	"github.com/lost-in-the/grove/plugins/docker"
)

var psJSON bool

type psSlotOutput struct {
	Slot       int    `json:"slot"`
	Name       string `json:"worktree,omitempty"`
	Project    string `json:"compose_project,omitempty"`
	URL        string `json:"url,omitempty"`
	Foreign    bool   `json:"foreign,omitempty"`
	Held       bool   `json:"held,omitempty"`
	Running    bool   `json:"running"`
	Containers int    `json:"containers"`
}

func init() {
	psCmd.Flags().BoolVarP(&psJSON, "json", "j", false, "Output as JSON")
	rootCmd.AddCommand(psCmd)
}

var psCmd = &cobra.Command{
	Use:     "ps",
	Aliases: []string{"agent-status"},
	Short:   "Show active stacks",
	Long: `List all active Docker stacks, their reference IDs, and URLs.

Each stack started with 'grove up --isolated' or auto-started by 'grove new'
runs its own containers independently.

Examples:
  grove ps          # Show active stacks
  grove ps --json   # Machine-readable output`,
	PersistentPreRun:   func(cmd *cobra.Command, args []string) {},
	PersistentPostRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, _, err := readOnlyRuntimeContext(cmd.Context())
		if err != nil {
			if psJSON {
				output.ExitWithJSONError(exitcode.InvalidInput, err.Error())
			}
			return err
		}
		w := cli.NewStdout()

		slots, err := docker.ListStackSlots(cfg)
		if err != nil {
			if psJSON {
				output.ExitWithJSONError(exitcode.ExternalCommandFailed, fmt.Sprintf("failed to list stacks: %v", err))
				return nil
			}
			if !errors.Is(err, docker.ErrAgentStackNotConfigured) {
				return fmt.Errorf("failed to list stacks: %w", err)
			}
			cli.Info(w, "Stacks not configured for this project")
			cli.Faint(w, "")
			cli.Faint(w, "To enable, add to .grove/config.toml:")
			cli.Faint(w, "")
			cli.Faint(w, "  [plugins.docker.external.agent]")
			cli.Faint(w, "  enabled = true")
			cli.Faint(w, "  services = [\"app\"]")
			cli.Faint(w, "  template_path = \"agent-stacks/template.yml\"")
			return nil
		}

		if psJSON {
			out := make([]psSlotOutput, 0, len(slots))
			for _, s := range slots {
				entry := psSlotOutput{
					Slot:       s.Slot,
					Name:       s.Worktree,
					Project:    s.Project,
					Foreign:    s.Foreign,
					Held:       s.Held,
					Running:    s.Running,
					Containers: s.Containers,
				}
				if !s.Foreign {
					entry.URL = s.URL
				}
				out = append(out, entry)
			}
			return output.PrintJSON(out)
		}

		if len(slots) == 0 {
			cli.Info(w, "No active stacks")
			return nil
		}

		maxSlots := 5
		if cfg != nil && cfg.Plugins.Docker.External != nil &&
			cfg.Plugins.Docker.External.Agent != nil &&
			cfg.Plugins.Docker.External.Agent.MaxSlots > 0 {
			maxSlots = cfg.Plugins.Docker.External.Agent.MaxSlots
		}

		renderPsSlots(w, slots, maxSlots)
		return nil
	},
}

func renderPsSlots(w *cli.Writer, slots []docker.StackSlotStatus, maxSlots int) {
	cli.Header(w, "STACKS (%d/%d)", len(slots), maxSlots)

	var ownStopped []string
	var legacyEmpty []string
	var foreignStopped []string
	var heldStopped []string
	hasEmptyHold := false
	for _, s := range slots {
		if s.Foreign {
			if s.Held && s.Project == "" {
				cli.Bold(w, "  #%d  reconciliation hold (no containers)", s.Slot)
				hasEmptyHold = true
				continue
			}
			holder := s.Project
			if holder == "" {
				holder = "foreign stack"
			}
			if !s.Running {
				// Held only by stopped/exited containers — still blocks
				// this project from using the slot (a pinned
				// container_name conflicts either way), but it isn't a
				// live stack, so don't imply otherwise.
				if s.Held {
					cli.Bold(w, "  #%d  held by %s (stopped; reconciliation hold)", s.Slot, holder)
					if s.Project != "" {
						heldStopped = append(heldStopped, s.Project)
					} else {
						hasEmptyHold = true
					}
				} else {
					cli.Bold(w, "  #%d  held by %s (stopped)", s.Slot, holder)
					if s.Project != "" {
						foreignStopped = append(foreignStopped, s.Project)
					}
				}
			} else if s.Held {
				cli.Bold(w, "  #%d  held by %s (reconciliation hold)", s.Slot, holder)
			} else {
				cli.Bold(w, "  #%d  held by %s", s.Slot, holder)
			}
			continue
		}
		if !s.Running {
			if s.Containers == 0 {
				if s.CheckoutPath == "" {
					cli.Bold(w, "  #%d  %s (no containers; unverified legacy reservation)", s.Slot, s.Worktree)
					legacyEmpty = append(legacyEmpty, s.Worktree)
					continue
				}
				cli.Bold(w, "  #%d  %s (no containers; stale reservation)", s.Slot, s.Worktree)
			} else {
				cli.Bold(w, "  #%d  %s (stopped)", s.Slot, s.Worktree)
			}
			if s.Worktree != "" {
				ownStopped = append(ownStopped, s.Worktree)
			}
			continue
		}
		url := s.URL
		if url != "" {
			cli.Bold(w, "  #%d  %-16s %s", s.Slot, s.Worktree, url)
		} else {
			cli.Bold(w, "  #%d  %s", s.Slot, s.Worktree)
		}
	}

	if len(ownStopped) > 0 || len(legacyEmpty) > 0 || len(foreignStopped) > 0 || len(heldStopped) > 0 || hasEmptyHold {
		cli.Faint(w, "")
		if len(ownStopped) > 0 {
			cli.Faint(w, "Release stopped/stale slot: grove down %s", shellSingleQuote(ownStopped[0]))
		}
		if len(legacyEmpty) > 0 {
			cli.Faint(w, "Unverified legacy reservation cannot be released by grove down; inspect with: grove reconcile --json")
		}
		if hasEmptyHold {
			cli.Faint(w, "Retire reconciliation hold: inspect with: grove reconcile --json")
		}
		if len(heldStopped) > 0 {
			cli.Faint(w, "Reconciliation hold with stopped containers: remove %s from its owning checkout, then retire the hold via: grove reconcile --json", heldStopped[0])
		}
		if len(foreignStopped) > 0 {
			cli.Faint(w, "Release stopped foreign slot: run 'grove down' from the checkout that owns %s", foreignStopped[0])
		}
	}
}

package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/plugins/docker"
)

func init() {
	rootCmd.AddCommand(restartCmd)
}

var restartCmd = &cobra.Command{
	Use:     "kick [services...]",
	Aliases: []string{"restart", "k"},
	Short:   "Restart the stack's services",
	Long: `Kick (restart) the stack's services.

If no service is specified, restarts all services. Multiple services may be
listed and are each restarted.

With agent stacks enabled, all selected services must have verified running
container IDs for this checkout. Missing, stopped, or unknown ownership refuses
shared fallback.

Examples:
  grove kick           # Restart all services
  grove kick web       # Restart 'web' service only
  grove kick web db    # Restart 'web' and 'db'
  w kick db            # Using alias`,
	RunE: RequireGroveContext(func(cmd *cobra.Command, args []string, ctx *GroveContext) error {
		w := cli.NewStdout()

		// Resolve canonical checkout ownership before selecting services.
		root, err := currentWorktreeRoot(ctx)
		if err != nil {
			return err
		}

		// Create docker plugin — auto-detect isolated stacks
		plugin := docker.New()
		if err := plugin.Init(ctx.Config); err != nil {
			return fmt.Errorf("failed to initialize docker plugin: %w", err)
		}

		cli.Step(cli.NewStderr(), "Restarting verified containers...")
		if err := plugin.RestartCheckout(cmd.Context(), root, args); err != nil {
			return fmt.Errorf("failed to restart: %w", err)
		}
		cli.Success(w, "Selected services restarted")
		return nil
	}),
}

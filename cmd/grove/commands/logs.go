package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/plugins/docker"
)

var (
	logsFollow bool
)

func init() {
	logsCmd.Flags().BoolVarP(&logsFollow, "follow", "f", true, "Follow log output")
	rootCmd.AddCommand(logsCmd)
}

var logsCmd = &cobra.Command{
	Use:     "logs [service]",
	Aliases: []string{"lo"},
	Short:   "Tail the stack's logs",
	Long: `Tail the stack's logs.

If no service is specified, shows logs from all services.
By default, follows log output (like tail -f).

With agent stacks enabled, logs use verified running or stopped container IDs
for this checkout. Unknown ownership refuses shared fallback. Select one service
when following logs from a stack with multiple configured services.

Examples:
  grove logs           # Show logs from all services
  grove logs web       # Show logs from 'web' service only
  grove logs -f=false  # Show logs without following
  w logs db            # Using alias`,
	PersistentPreRun:   func(cmd *cobra.Command, args []string) {},
	PersistentPostRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		// Canonical caller checkout, including subdirectory invocations.
		cfg, root, err := readOnlyRuntimeContext(cmd.Context())
		if err != nil {
			return err
		}

		// Get service name if provided
		service := ""
		if len(args) > 0 {
			service = args[0]
		}

		// Create docker plugin — auto-detect isolated stacks
		plugin := docker.New()
		if err := plugin.Init(cfg); err != nil {
			return fmt.Errorf("failed to initialize docker plugin: %w", err)
		}

		// Show logs
		if err := plugin.LogsCheckout(cmd.Context(), root, service, logsFollow); err != nil {
			return fmt.Errorf("failed to show logs: %w", err)
		}

		return nil
	},
}

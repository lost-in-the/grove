package commands

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/exitcode"
	"github.com/lost-in-the/grove/internal/output"
	"github.com/lost-in-the/grove/plugins/docker"
)

var identityCmd = &cobra.Command{
	Use:                "identity",
	Short:              "Read the caller checkout's configured DNS identity as JSON",
	Long:               "Read canonical Git checkout identity, configured naming and domain claims without Docker, locks or writes. This snapshot neither reserves a domain nor authorizes runtime execution.",
	PersistentPreRun:   func(cmd *cobra.Command, args []string) {},
	PersistentPostRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 {
			output.ExitWithJSONError(exitcode.InvalidInput, "identity accepts no positional arguments")
		}
		dir, err := os.Getwd()
		if err != nil {
			output.ExitWithJSONError(exitcode.InvalidInput, err.Error())
		}
		identity, err := docker.ReadCheckoutIdentity(cmd.Context(), dir)
		if err != nil {
			output.ExitWithJSONError(exitcode.InvalidInput, err.Error())
		}
		return output.PrintJSON(identity)
	},
}

func init() {
	identityCmd.Flags().BoolP("json", "j", false, "Output versioned JSON (always enabled)")
	identityCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		output.ExitWithJSONError(exitcode.InvalidInput, err.Error())
		return nil
	})
	rootCmd.AddCommand(identityCmd)
}

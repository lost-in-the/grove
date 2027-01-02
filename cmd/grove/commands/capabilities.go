package commands

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/capabilities"
	"github.com/lost-in-the/grove/internal/exitcode"
	"github.com/lost-in-the/grove/internal/output"
)

var capabilitiesCmd = &cobra.Command{
	Use:                "capabilities",
	Short:              "Declare compiled runtime contracts as offline JSON",
	Long:               "Declare binary capabilities without project, configuration, registry, Git, Docker, or network access. This is not a readiness check or build attestation. Output is always JSON, including --help.",
	PersistentPreRun:   func(cmd *cobra.Command, args []string) {},
	PersistentPostRunE: func(cmd *cobra.Command, args []string) error { return nil },
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 {
			output.ExitWithJSONError(exitcode.InvalidInput, "capabilities accepts no positional arguments")
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error { return output.PrintJSON(capabilities.Current()) },
}

func init() {
	capabilitiesCmd.Flags().BoolP("json", "j", false, "Output versioned JSON (always enabled)")
	capabilitiesCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		output.ExitWithJSONError(exitcode.InvalidInput, err.Error())
		return nil
	})
	capabilitiesCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if len(cmd.Flags().Args()) != 0 {
			output.ExitWithJSONError(exitcode.InvalidInput, "capabilities accepts no positional arguments")
		}
		if err := output.PrintJSON(capabilities.Current()); err != nil {
			output.ExitWithJSONError(exitcode.InvalidInput, err.Error())
		}
	})
	rootCmd.AddCommand(capabilitiesCmd)
}

// Normalize flag prefixes only for the capabilities command or its help topic.
// Cobra otherwise consumes that word as an unknown flag's value during Find,
// falling back to root logging and an unstructured error before the command runs.
func capabilitiesArguments(args []string) ([]string, bool) {
	return readOnlyArguments(args, "capabilities")
}

func readOnlyArguments(args []string, command string) ([]string, bool) {
	for index, arg := range args {
		if arg == "--" {
			return nil, false
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if arg == "help" && index+1 < len(args) && args[index+1] == command {
			normalized := []string{command, "--help"}
			normalized = append(normalized, args[:index]...)
			normalized = append(normalized, args[index+2:]...)
			return normalized, true
		}
		if arg != command {
			return nil, false
		}
		normalized := []string{command}
		normalized = append(normalized, args[:index]...)
		normalized = append(normalized, args[index+1:]...)
		return normalized, true
	}
	return nil, false
}

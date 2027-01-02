package commands

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/exitcode"
	"github.com/lost-in-the/grove/internal/output"
	"github.com/lost-in-the/grove/plugins/docker"
)

var reconcileApply string
var reconcileSelection []string
var reconcileCmd = &cobra.Command{
	Use: "reconcile", Short: "Diagnose or apply selected metadata-only runtime reconciliation",
	Long:               "Produce a read-only JSON plan. Apply a saved plan with --apply and --select. Saved plans contain sensitive machine-local paths; never commit or publish them. No containers, volumes, hooks, or shared env are changed.",
	PersistentPreRun:   func(cmd *cobra.Command, args []string) {},
	PersistentPostRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		fail := func(err error) { output.ExitWithJSONError(exitcode.InvalidInput, err.Error()) }
		checkout, err := os.Getwd()
		if err != nil {
			fail(err)
		}
		if reconcileApply == "" {
			if len(args) != 0 || len(reconcileSelection) != 0 {
				output.ExitWithJSONError(exitcode.InvalidInput, "diagnosis accepts no positional arguments or selection")
			}
			plan, err := docker.DiagnoseReconciliation(cmd.Context(), checkout)
			if err != nil {
				fail(err)
			}
			return output.PrintJSON(plan)
		}
		if len(args) != 0 || len(reconcileSelection) == 0 {
			output.ExitWithJSONError(exitcode.InvalidInput, "apply requires --select action-id or proven, and no positional arguments")
		}
		data, err := os.ReadFile(reconcileApply)
		if err != nil {
			fail(err)
		}
		plan, err := docker.DecodeReconcilePlan(data)
		if err != nil {
			fail(err)
		}
		result, err := docker.ApplyReconciliation(cmd.Context(), checkout, plan, reconcileSelection)
		if err != nil {
			fail(err)
		}
		return output.PrintJSON(result)
	},
}

func init() {
	reconcileCmd.Flags().BoolP("json", "j", false, "Output versioned JSON (always enabled)")
	reconcileCmd.Flags().StringVar(&reconcileApply, "apply", "", "Saved machine-local plan to apply")
	reconcileCmd.Flags().StringSliceVar(&reconcileSelection, "select", nil, "Selected action IDs, or proven (orphan intents only)")
	reconcileCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		output.ExitWithJSONError(exitcode.InvalidInput, err.Error())
		return nil
	})
	rootCmd.AddCommand(reconcileCmd)
}

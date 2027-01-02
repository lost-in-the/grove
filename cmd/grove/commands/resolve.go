package commands

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/lost-in-the/grove/internal/cmdexec"
	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/exitcode"
	"github.com/lost-in-the/grove/internal/grove"
	"github.com/lost-in-the/grove/internal/output"
	"github.com/lost-in-the/grove/plugins/docker"
)

var resolveService string
var resolveCmd = &cobra.Command{
	Use:   "resolve",
	Short: "Resolve the caller checkout to a verified container snapshot",
	Long:  "Inspect Compose labels and bind mounts for the current Git checkout. Output is always versioned JSON. This read-only snapshot is not a runtime lease or readiness check.",
	// Do not inherit logging, state migration, hooks, or update-cache refresh.
	PersistentPreRun:   func(cmd *cobra.Command, args []string) {},
	PersistentPostRunE: func(cmd *cobra.Command, args []string) error { return nil },
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 || strings.TrimSpace(resolveService) == "" {
			output.ExitWithJSONError(exitcode.InvalidInput, "resolve requires --service <compose-service> and no positional arguments")
		}
		root, err := cmdexec.Output(cmd.Context(), "git", []string{"rev-parse", "--show-toplevel"}, "", cmdexec.GitLocal)
		if err != nil {
			output.ExitWithJSONError(exitcode.GitOperationFailed, "resolve Git checkout: "+err.Error())
		}
		checkout, err := filepath.EvalSymlinks(strings.TrimSpace(string(root)))
		if err != nil {
			output.ExitWithJSONError(exitcode.GitOperationFailed, "canonicalize Git checkout: "+err.Error())
		}
		groveDir, err := grove.FindRoot(checkout)
		if err != nil {
			output.ExitWithJSONError(exitcode.GitOperationFailed, err.Error())
		}
		if groveDir == "" {
			output.ExitWithJSONError(exitcode.NotGroveProject, "checkout has no Grove configuration")
		}
		cfg, err := config.LoadFromGroveDir(groveDir)
		if err != nil {
			output.ExitWithJSONError(exitcode.InvalidInput, "load Grove configuration: "+err.Error())
		}
		target := "/app"
		if ext := cfg.Plugins.Docker.External; ext != nil {
			target = ext.MountDestPath()
			if override := ext.MountDests[resolveService]; override != "" {
				target = override
			}
		}
		if !path.IsAbs(target) || path.Clean(target) != target {
			output.ExitWithJSONError(exitcode.InvalidInput, "container mount target must be a clean absolute path")
		}
		result, err := docker.ResolveRuntime(cmd.Context(), checkout, resolveService, target)
		if err != nil {
			output.ExitWithJSONError(exitcode.ExternalCommandFailed, fmt.Sprintf("resolve runtime: %v", err))
		}
		return output.PrintJSON(result)
	},
}

func init() {
	resolveCmd.Flags().StringVar(&resolveService, "service", "", "Compose service to resolve")
	resolveCmd.Flags().BoolP("json", "j", false, "Output versioned JSON (always enabled)")
	resolveCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		output.ExitWithJSONError(exitcode.InvalidInput, err.Error())
		return nil
	})
	rootCmd.AddCommand(resolveCmd)
}

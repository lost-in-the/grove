package commands

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lost-in-the/grove/internal/cmdexec"
	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/grove"
)

// Status/log readers do not initialize Grove state or migrate config/excludes.
func readOnlyRuntimeContext(ctx context.Context) (*config.Config, string, error) {
	out, err := cmdexec.Output(ctx, "git", []string{"rev-parse", "--show-toplevel"}, "", cmdexec.GitLocal)
	if err != nil {
		return nil, "", err
	}
	root, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if err != nil {
		return nil, "", err
	}
	gd, err := grove.FindRoot(root)
	if err != nil {
		return nil, "", err
	}
	if gd == "" {
		return nil, "", fmt.Errorf("checkout has no Grove configuration")
	}
	cfg, err := config.LoadFromGroveDir(gd)
	return cfg, root, err
}

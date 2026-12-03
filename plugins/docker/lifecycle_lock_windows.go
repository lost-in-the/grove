//go:build windows

package docker

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

func lockLifecycle(_ context.Context, _ string) (*os.File, error) {
	return nil, fmt.Errorf("coordinated isolated lifecycle currently requires Unix file-lock inheritance")
}
func closeLifecycle(f *os.File)                { _ = f.Close() }
func inheritLifecycle(_ *exec.Cmd, _ *os.File) {}

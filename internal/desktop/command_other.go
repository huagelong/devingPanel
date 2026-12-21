//go:build !windows

package desktop

import (
	"context"
	"os/exec"
)

func configureBackgroundCommand(*exec.Cmd) {}

func buildShell(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", command)
}

func decodeBuildOutput(data []byte) []byte {
	return data
}

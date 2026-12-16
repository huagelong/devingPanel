//go:build !windows

package desktop

import "os/exec"

func configureBackgroundCommand(*exec.Cmd) {}

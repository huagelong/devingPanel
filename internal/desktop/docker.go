package desktop

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

type dockerStatus struct {
	checking bool
	path     string
	version  string
	failure  string
}

func detectDocker(parent context.Context) dockerStatus {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	path, err := exec.LookPath("docker")
	if err != nil {
		return dockerStatus{failure: "missing"}
	}
	command := exec.CommandContext(ctx, path, "version", "--format", "{{.Server.Version}}")
	configureBackgroundCommand(command)
	output, err := command.Output()
	version := strings.TrimSpace(string(output))
	if err != nil || version == "" {
		return dockerStatus{path: path, failure: "unavailable"}
	}
	return dockerStatus{path: path, version: version}
}

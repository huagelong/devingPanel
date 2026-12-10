package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func releaseBuildCommand(store *localstate.Store, taskID int64) func(context.Context, string, ...string) ([]byte, error) {
	return func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if len(args) < 2 || args[0] != "buildx" || args[1] != "build" {
			return dockerOutput(ctx, dir, args...)
		}
		log := dockerBuildLog{
			steps: make(map[string]dockerBuildStep),
			record: func(line string) {
				save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
				defer cancel()
				_ = store.AppendDockerBuildEvent(save, taskID, line)
			},
		}
		return nil, runDockerBuild(ctx, dir, args, &log)
	}
}

func runDockerBuild(ctx context.Context, dir string, args []string, log *dockerBuildLog) error {
	command := exec.CommandContext(ctx, "docker", append([]string{"buildx", "build", "--progress=rawjson"}, args[2:]...)...)
	configureBackgroundCommand(command)
	command.Dir = dir
	command.Stdout, command.Stderr = log, log
	log.record("Docker build started")
	err := command.Run()
	switch {
	case err == nil:
		log.record("Docker build completed")
	case ctx.Err() != nil:
		log.record("Docker build interrupted")
	default:
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			log.record(fmt.Sprintf("Docker build failed (exit code %d)", exit.ExitCode()))
		} else {
			log.record("Could not start Docker build")
		}
	}
	return err
}

const maxDockerProgressLine = 1 << 20

type dockerBuildLog struct {
	record  func(string)
	steps   map[string]dockerBuildStep
	line    []byte
	discard bool
}

type dockerBuildStep struct {
	number int
	state  string
}

func (log *dockerBuildLog) Write(data []byte) (int, error) {
	size := len(data)
	for len(data) != 0 {
		part, rest, ended := bytes.Cut(data, []byte{'\n'})
		if len(log.line)+len(part) > maxDockerProgressLine {
			log.discard = true
		}
		if !log.discard {
			log.line = append(log.line, part...)
		}
		if ended {
			if !log.discard {
				log.progress(log.line)
			}
			log.line, log.discard = log.line[:0], false
		}
		data = rest
	}
	return size, nil
}

var dockerInstruction = regexp.MustCompile(`^\[[^\]\r\n]+\] (RUN|COPY|ADD|FROM|WORKDIR|ENV|ARG|USER|LABEL|SHELL|EXPOSE|VOLUME|CMD|ENTRYPOINT|HEALTHCHECK|STOPSIGNAL|ONBUILD)( |$)`)
var buildExitCode = regexp.MustCompile(`exit code: ([0-9]{1,3})\b`)

func (log *dockerBuildLog) progress(line []byte) {
	var frame struct {
		Vertexes []struct {
			Digest, Name, Error string
			Started, Completed  *time.Time
			Cached              bool
		}
	}
	if json.Unmarshal(line, &frame) != nil {
		return
	}
	for _, vertex := range frame.Vertexes {
		if vertex.Digest == "" || vertex.Started == nil && vertex.Completed == nil && vertex.Error == "" {
			continue
		}
		step := log.steps[vertex.Digest]
		state := "running"
		switch {
		case vertex.Error != "":
			state = "failed"
			if code := buildExitCode.FindStringSubmatch(vertex.Error); code != nil {
				state += " (exit code " + code[1] + ")"
			}
		case vertex.Cached:
			state = "cached"
		case vertex.Completed != nil:
			state = "completed"
		}
		if step.state == state {
			continue
		}
		if step.number == 0 {
			step.number = len(log.steps) + 1
		}
		step.state = state
		log.steps[vertex.Digest] = step
		log.record(fmt.Sprintf("Docker #%d %s · %s", step.number, dockerStepName(vertex.Name), state))
	}
}

func dockerStepName(name string) string {
	// BuildKit's instruction arguments, error details and subprocess output can contain secrets.
	if match := dockerInstruction.FindStringSubmatch(name); match != nil {
		return match[1]
	}
	for _, known := range []string{
		"[internal] load build definition", "[internal] load .dockerignore", "[internal] load build context",
		"[internal] load metadata", "[auth]", "exporting to image", "exporting to docker image",
		"importing to docker", "resolving provenance",
	} {
		if strings.HasPrefix(name, known) {
			return known
		}
	}
	return "build step"
}

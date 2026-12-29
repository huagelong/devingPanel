package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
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
		return nil, runDockerBuild(ctx, store, dir, args, &log)
	}
}

func runDockerBuild(ctx context.Context, store *localstate.Store, dir string, args []string, log *dockerBuildLog) error {
	command := exec.CommandContext(ctx, "docker", append([]string{"buildx", "build", "--progress=rawjson"}, args[2:]...)...)
	configureBackgroundCommand(command)
	command.Dir = dir
	if err := applyDockerProxy(ctx, store, command); err != nil {
		log.record("Could not load the Docker proxy. Check Settings > Network proxy.")
		return err
	}
	command.Stdout, command.Stderr = log, log
	log.redactArgs = buildArgumentRedactor(args)
	log.record("Docker build started")
	err := command.Run()
	log.finish()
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
	record     func(string)
	steps      map[string]dockerBuildStep
	redactArgs *strings.Replacer
	line       []byte
	discard    bool
}

type dockerBuildStep struct {
	number  int
	state   string
	streams [2]buildOutputStream
}

type buildOutputStream struct {
	pending    []byte
	oversized  bool
	privateKey bool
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

type buildVertex struct {
	Digest, Name, Error string
	Started, Completed  *time.Time
	Cached              bool
}

func (log *dockerBuildLog) progress(line []byte) {
	var frame struct {
		Vertexes []buildVertex
		Logs     []struct {
			Vertex, Data string
			Stream       int
		}
	}
	if json.Unmarshal(line, &frame) != nil {
		return
	}
	// 同一帧可能同时携带最后一段编译输出和步骤结束状态。
	for _, vertex := range frame.Vertexes {
		if vertex.Started != nil && vertex.Completed == nil && vertex.Error == "" && !vertex.Cached {
			log.vertex(vertex)
		}
	}
	var lines []string
	for _, entry := range frame.Logs {
		if entry.Vertex == "" || entry.Stream < 1 || entry.Stream > 2 {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(entry.Data)
		if err != nil || len(data) == 0 {
			continue
		}
		step := log.step(entry.Vertex)
		stream := &step.streams[entry.Stream-1]
		for len(data) > 0 {
			end := bytes.IndexAny(data, "\r\n")
			if end < 0 {
				stream.append(data)
				break
			}
			stream.append(data[:end])
			if text := log.outputLine(step.number, stream); text != "" {
				lines = append(lines, text)
			}
			data = data[end+1:]
		}
		log.steps[entry.Vertex] = step
	}
	if len(lines) > 0 {
		log.record(strings.Join(lines, "\n"))
	}
	for _, vertex := range frame.Vertexes {
		if vertex.Completed != nil || vertex.Error != "" || vertex.Cached {
			log.vertex(vertex)
		}
	}
}

func (log *dockerBuildLog) step(digest string) dockerBuildStep {
	step := log.steps[digest]
	if step.number == 0 {
		step.number = len(log.steps) + 1
	}
	return step
}

func (log *dockerBuildLog) vertex(vertex buildVertex) {
	if vertex.Digest == "" {
		return
	}
	step := log.step(vertex.Digest)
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
		return
	}
	if state != "running" {
		log.flushStep(&step)
	}
	step.state = state
	log.steps[vertex.Digest] = step
	name := dockerStepName(vertex.Name)
	if name == "[internal] load metadata" {
		if image, ok := strings.CutPrefix(vertex.Name, name+" for "); ok && len(image) <= 512 && metadataImage.MatchString(image) {
			if log.redactArgs != nil {
				image = log.redactArgs.Replace(image)
			}
			name += " for " + image
		}
		if reason := metadataFailure(vertex.Error); reason != "" {
			state += fmt.Sprintf("\nDocker #%d · %s", step.number, reason)
		}
	}
	log.record(fmt.Sprintf("Docker #%d %s · %s", step.number, name, state))
}

// 只接受镜像引用，拒绝带凭据的地址、查询参数和额外指令。
var metadataImage = regexp.MustCompile(`^(?:[a-z0-9.-]+:[0-9]+/)?[a-z0-9][a-z0-9._/-]*(?::[A-Za-z0-9_][A-Za-z0-9_.-]*)?(?:@sha256:[a-f0-9]{64})?$`)

// BuildKit 的错误可能包含签名 URL 和完整命令，只返回固定的诊断文案。
func metadataFailure(message string) string {
	s := strings.ToLower(message)
	var reason string
	switch {
	case strings.Contains(s, "no such host"), strings.Contains(s, "server misbehaving"):
		reason = "DNS lookup failed"
	case strings.Contains(s, "i/o timeout"), strings.Contains(s, "handshake timeout"),
		strings.Contains(s, "timed out"), strings.Contains(s, "deadline exceeded"),
		strings.Contains(s, "did not properly respond after a period of time"):
		reason = "connection timed out"
	case strings.Contains(s, "connection refused"), strings.Contains(s, "actively refused"):
		reason = "connection refused"
	case strings.Contains(s, "x509:"):
		reason = "TLS certificate check failed"
	case strings.Contains(s, "too many requests"), strings.Contains(s, "toomanyrequests"):
		reason = "registry rate limit exceeded"
	case strings.Contains(s, "unauthorized"), strings.Contains(s, "401 "):
		reason = "authentication required"
	case strings.Contains(s, "forbidden"), strings.Contains(s, "access denied"):
		reason = "access denied"
	case strings.Contains(s, "manifest unknown"), strings.HasSuffix(s, "not found"):
		reason = "image or tag not found"
	case strings.Contains(s, "failed to fetch anonymous token"):
		reason = "could not fetch anonymous token"
	default:
		return ""
	}
	for _, host := range []string{"auth.docker.io", "registry-1.docker.io", "ghcr.io"} {
		if strings.Contains(s, "https://"+host+"/") {
			return host + " · " + reason
		}
	}
	return reason
}

func (log *dockerBuildLog) flushStep(step *dockerBuildStep) {
	for i := range step.streams {
		if text := log.outputLine(step.number, &step.streams[i]); text != "" {
			log.record(text)
		}
	}
}

func (log *dockerBuildLog) finish() {
	if len(log.line) != 0 && !log.discard {
		log.progress(log.line)
	}
	for _, step := range log.steps {
		log.flushStep(&step)
	}
}

func (stream *buildOutputStream) append(part []byte) {
	if len(stream.pending)+len(part) > 64<<10 {
		stream.oversized = true
	}
	if !stream.oversized {
		stream.pending = append(stream.pending, part...)
	}
}

var (
	buildControl     = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|[\x00-\x08\x0b-\x1f\x7f]`)
	buildCredentials = regexp.MustCompile(`(?i)(?:[\w.-]*(?:password|passwd|secret|token|api[_-]?key|private[_-]?key|authorization|cookie|_auth)[\w.-]*["']?\s*[:=]|--(?:password|token|secret)\s+|\b(?:bearer|basic)\s+[a-z0-9+/_.=-]{8,}|[a-z][\w+.-]*://[^/\s]+@)`)
	buildEnvironment = regexp.MustCompile(`^\s*(?:export\s+)?[A-Z_][A-Z_0-9]*=`)
)

// 构建参数可能被脚本直接打印。先拼好整行，再脱敏和写入发布历史。
func buildArgumentRedactor(args []string) *strings.Replacer {
	var values []string
	for i, arg := range args {
		if arg == "--build-arg" && i+1 < len(args) {
			arg = args[i+1]
		} else if !strings.HasPrefix(arg, "--build-arg=") {
			continue
		}
		_, value, _ := strings.Cut(strings.TrimPrefix(arg, "--build-arg="), "=")
		values = append(values, strings.FieldsFunc(value, func(r rune) bool { return r == '\r' || r == '\n' })...)
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	var pairs []string
	for _, value := range values {
		pairs = append(pairs, value, "[redacted]")
	}
	return strings.NewReplacer(pairs...)
}

func (log *dockerBuildLog) outputLine(number int, stream *buildOutputStream) string {
	line := buildControl.ReplaceAllString(strings.ToValidUTF8(string(stream.pending), "�"), "")
	stream.pending = nil
	switch {
	case stream.oversized:
		stream.oversized = false
		line = "[long line omitted]"
	case strings.TrimSpace(line) == "":
		return ""
	case stream.privateKey || strings.Contains(line, "-----BEGIN ") && strings.Contains(line, "PRIVATE KEY-----"):
		stream.privateKey = !strings.Contains(line, "-----END ")
		line = "[redacted]"
	case buildCredentials.MatchString(line) || buildEnvironment.MatchString(line):
		line = "[redacted]"
	case log.redactArgs != nil:
		line = log.redactArgs.Replace(line)
	}
	return fmt.Sprintf("Docker #%d · %s", number, line)
}

func dockerStepName(name string) string {
	// BuildKit's instruction arguments and raw error details can contain secrets.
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

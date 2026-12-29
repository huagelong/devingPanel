package desktop

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestDockerBuildLogOmitsRawInstructionsAndErrors(t *testing.T) {
	var lines []string
	log := dockerBuildLog{steps: make(map[string]dockerBuildStep), record: func(line string) { lines = append(lines, line) }}
	frame := `{"vertexes":[{"digest":"step","name":"[stage 1/1] RUN echo qa-placeholder","started":"2026-01-01T00:00:00Z"}]}`
	_, _ = log.Write([]byte(frame[:30]))
	_, _ = log.Write([]byte(frame[30:] + "\n" + frame + "\n"))
	_, _ = log.Write([]byte(`{"logs":[{"data":"qa-placeholder"}],"vertexes":[{"digest":"step","name":"[stage 1/1] RUN echo qa-placeholder","error":"qa-placeholder: exit code: 7"}]}` + "\n"))
	want := []string{"Docker #1 RUN · running", "Docker #1 RUN · failed (exit code 7)"}
	if !slices.Equal(lines, want) {
		t.Fatalf("got %q, want %q", lines, want)
	}
}

func TestDockerBuildMetadataFailure(t *testing.T) {
	for _, tc := range []struct{ image, message, want string }{
		{"docker.io/library/python:3.12-slim-bookworm", "failed to authorize: failed to fetch anonymous token: Get https://auth.docker.io/token?scope=hidden: connectex: A connection attempt failed because the connected party did not properly respond after a period of time", "auth.docker.io · connection timed out"},
		{"registry.example:5000/app:hidden", "dial tcp: lookup registry.example: no such host", "DNS lookup failed"},
		{"user:private@registry.example/app", "401 Unauthorized", "authentication required"},
		{"app?token=private", "hidden", "· failed"},
		{"registry.example/timeout", "registry.example/timeout:latest: not found", "image or tag not found"},
		{"app", "Head https://registry-1.docker.io/v2/app: i/o timeout", "registry-1.docker.io · connection timed out"},
	} {
		var lines []string
		log := dockerBuildLog{steps: make(map[string]dockerBuildStep), redactArgs: buildArgumentRedactor([]string{"--build-arg", "TAG=hidden"}), record: func(line string) { lines = append(lines, line) }}
		frame := fmt.Sprintf(`{"vertexes":[{"digest":"step","name":"[internal] load metadata for %s","error":%q}]}`, tc.image, tc.message)
		_, _ = log.Write([]byte(frame + "\n" + frame))
		log.finish()
		got := strings.Join(lines, "\n")
		if strings.Contains(got, "hidden") || strings.Contains(got, "private") || strings.Contains(got, "https://") || strings.Count(got, "· failed") != 1 || !strings.HasSuffix(got, tc.want) {
			t.Errorf("unexpected diagnostic: %q", got)
		}
		if strings.HasPrefix(tc.image, "docker.io/") && !strings.Contains(got, tc.image+" · failed\nDocker #1 · ") {
			t.Errorf("missing image or step number: %q", got)
		}
	}
}

func TestDockerBuildCompilerOutput(t *testing.T) {
	var lines []string
	log := dockerBuildLog{
		steps:      make(map[string]dockerBuildStep),
		redactArgs: buildArgumentRedactor([]string{"--build-arg", "EXAMPLE=qa-placeholder", "--build-arg=SECOND=qa-placeholder-long"}),
		record:     func(text string) { lines = append(lines, strings.Split(text, "\n")...) },
	}
	write := func(vertex string, stream int, data string) {
		frame := fmt.Sprintf(`{"logs":[{"vertex":%q,"stream":%d,"data":%q}]}`, vertex, stream, base64.StdEncoding.EncodeToString([]byte(data)))
		_, _ = log.Write([]byte(frame[:18]))
		_, _ = log.Write([]byte(frame[18:] + "\n"))
	}
	_, _ = log.Write([]byte(`{"vertexes":[{"digest":"app","name":"[stage 1/2] RUN build","started":"2026-01-01T00:00:00Z"}]}` + "\n"))
	write("app", 1, "\x1b[32mCompiling\x1b[0m qa-pla")
	write("app", 2, "main.go:9: warning: unused value\r\n")
	write("web", 1, "vite: 20%\rvite: 80%\n")
	write("app", 1, "ceholder-long\n  编译结束\n")
	if len(lines) != 6 || lines[1] != "Docker #1 · main.go:9: warning: unused value" || lines[3] != "Docker #2 · vite: 80%" || lines[4] != "Docker #1 · Compiling [redacted]" || lines[5] != "Docker #1 ·   编译结束" {
		t.Fatalf("unexpected live output: %q", lines)
	}
	write("app", 1, "export EXAMPLE=qa-hidden\nAuthorization: Bearer qa-hidden\nhttps://user:qa-hidden@invalid.example\n")
	write("app", 1, "-----BEGIN PRIVATE KEY-----\nqa-hidden\n-----END PRIVATE KEY-----\n")
	write("app", 2, strings.Repeat("x", 65537)+"\nfinal compiler diagnostic")
	_, _ = log.Write([]byte(`{"vertexes":[{"digest":"app","name":"[stage 1/2] RUN build","error":"qa-hidden: exit code: 2"}]}`))
	log.finish()
	if strings.Contains(strings.Join(lines, "\n"), "qa-") || !slices.Equal(lines[len(lines)-3:], []string{"Docker #1 · [long line omitted]", "Docker #1 · final compiler diagnostic", "Docker #1 RUN · failed (exit code 2)"}) {
		t.Fatalf("unexpected failure output: %q", lines)
	}
}

func TestDockerBuildFinalFrame(t *testing.T) {
	var events []releaseLogLine
	log := dockerBuildLog{steps: make(map[string]dockerBuildStep), record: func(text string) {
		events = append(events, releaseLogLine{host: "web-1", ReleaseEvent: localstate.ReleaseEvent{
			RecordedAt: "12:08:44", Phase: localstate.DockerBuildEvent, Result: text,
		}})
	}}
	data := base64.StdEncoding.EncodeToString([]byte("building\n2 files compiled\ndone"))
	frame := fmt.Sprintf(`{"vertexes":[{"digest":"app","name":"[1/1] RUN make","completed":"2026-01-01T00:00:00Z"}],"logs":[{"vertex":"app","stream":1,"data":%q}]}`, data)
	_, _ = log.Write([]byte(frame))
	log.finish()
	want := []string{"Docker #1 · building", "Docker #1 · 2 files compiled", "Docker #1 · done", "Docker #1 RUN · completed"}
	prefix := "12:08:44 · web-1 · "
	if got := New(t.Context()).releaseLogText(events); got != prefix+strings.Join(want, "\n"+prefix) {
		t.Fatalf("unexpected final output: %s", got)
	}
}

func TestDockerBuildCompilerHistory(t *testing.T) {
	if os.Getenv("PANEL_DOCKER_TEST") != "1" {
		t.Skip("set PANEL_DOCKER_TEST=1 to run Docker integration tests")
	}
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{Host: "web-1", Phase: "building", Result: "running"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := `FROM golang:1.27.3
ARG EXAMPLE
COPY main.go /work/main.go
RUN echo "Compiling main.go $EXAMPLE" && echo "warning from stderr" >&2 && go tool compile -o /tmp/app.o /work/main.go
`
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(file), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() { missingBuildSymbol() }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := releaseBuildCommand(store, task.ID)(ctx, dir, "buildx", "build", "--network=none", "--no-cache", "--build-arg", "EXAMPLE=qa-placeholder", "."); err == nil {
		t.Fatal("expected compiler error")
	}
	lines, err := readReleaseLogLines(ctx, store, []localstate.ReleaseTask{task})
	if err != nil {
		t.Fatal(err)
	}
	text := New(ctx).releaseLogText(lines)
	for _, want := range []string{"RUN · running", "Compiling main.go [redacted]", "warning from stderr", "undefined: missingBuildSymbol", "RUN · failed", "Docker build failed"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in saved log: %s", want, text)
		}
	}
	if strings.Contains(text, "qa-placeholder") || strings.Contains(text, "go tool compile") {
		t.Fatal("raw build argument or command leaked into history")
	}
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, " · web-1 · ") {
			t.Fatalf("missing host on output line: %q", line)
		}
	}
}

func TestDockerBuildRecordsFailedStep(t *testing.T) {
	if os.Getenv("PANEL_DOCKER_TEST") != "1" {
		t.Skip("set PANEL_DOCKER_TEST=1 to run Docker integration tests")
	}
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{Phase: "building", Result: "running"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\nCOPY missing-qa-fixture /file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := releaseBuildCommand(store, task.ID)(ctx, dir, "buildx", "build", "--load", "."); err == nil {
		t.Fatal("expected Docker build failure")
	}
	events, err := store.ReadReleaseEvents(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events, func(event localstate.ReleaseEvent) bool {
		return event.Phase == localstate.DockerBuildEvent && strings.Contains(event.Result, "COPY · failed")
	}) || !slices.ContainsFunc(events, func(event localstate.ReleaseEvent) bool {
		return event.Phase == localstate.DockerBuildEvent && strings.Contains(event.Result, "Docker build failed (exit code")
	}) {
		t.Fatalf("failed build details missing: %+v", events)
	}
}

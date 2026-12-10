package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestDockerBuildLogKeepsOnlyStepStatus(t *testing.T) {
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

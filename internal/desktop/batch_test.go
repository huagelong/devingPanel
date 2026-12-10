package desktop

import (
	"context"
	"crypto/hmac"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestBatchInputDigestDetectsDeploymentChanges(t *testing.T) {
	key := make([]byte, 32)
	project := localstate.Project{ID: 4, Directory: "/test/project"}
	task := localstate.ReleaseTask{ID: 7, BatchID: "batch", Position: 1, Tag: "v1"}
	target := func() batchTarget {
		return batchTarget{
			Host: localstate.Host{ID: 10, Endpoint: hostcheck.Endpoint{Address: "example.invalid", User: "test", Port: 22}, Fingerprint: "original"},
			Check: releaseCheck{
				platform: "linux/amd64", dockerID: "original-daemon",
				jumpHosts:   []localstate.Host{{ID: 30, Fingerprint: "original-jump"}},
				sources:     []projectconfig.ComposeSource{{Path: "compose.yaml", Data: []byte("original")}},
				images:      []string{"example/test:v1"},
				environment: map[string]string{"TOKEN": "generated-fixture", "REGION": "test"},
			},
		}
	}
	digest := func(target batchTarget, source, commit string, ids []int64) []byte {
		t.Helper()
		sum, err := batchInputDigest(key, project, task, []byte(source), commit, ids, target)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	order := []int64{10, 20}
	original := digest(target(), "manifest", "commit", order)
	for _, tc := range []struct {
		name   string
		change func(*batchTarget)
	}{
		{"host fingerprint", func(t *batchTarget) { t.Host.Fingerprint = "changed" }},
		{"host port", func(t *batchTarget) { t.Host.Port = 2222 }},
		{"jump fingerprint", func(t *batchTarget) { t.Check.jumpHosts[0].Fingerprint = "changed" }},
		{"docker identity", func(t *batchTarget) { t.Check.dockerID = "different-daemon" }},
		{"image", func(t *batchTarget) { t.Check.images[0] = "example/test:v2" }},
		{"compose contents", func(t *batchTarget) { t.Check.sources[0].Data[0] = 'x' }},
		{"environment value", func(t *batchTarget) { t.Check.environment["TOKEN"] = "changed" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := target()
			tc.change(&changed)
			if hmac.Equal(original, digest(changed, "manifest", "commit", order)) {
				t.Fatal("changed input matched the original")
			}
		})
	}
	if !hmac.Equal(original, digest(target(), "manifest", "commit", order)) {
		t.Fatal("identical inputs must match")
	}
	if hmac.Equal(original, digest(target(), "manifest", "commit", []int64{20, 10})) ||
		hmac.Equal(original, digest(target(), "other", "commit", order)) ||
		hmac.Equal(original, digest(target(), "manifest", "other", order)) {
		t.Fatal("changed manifest, commit or target order matched the original")
	}
}

func TestBatchInputsMatchSavedEnvironment(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := localstate.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project, err := store.ImportProject(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	host, err := store.AddHost(ctx, localstate.Host{Name: "Target", Fingerprint: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{host.ID}
	if err := store.SaveProjectTargets(ctx, project.ID, ids); err != nil {
		t.Fatal(err)
	}
	source := []byte(`version: 2
name: Test
tag: "{timestamp}"
builds:
  - service: web
    dockerfile: Dockerfile
    image: example/web
    platform: auto
deploy:
  compose:
    files:
      - compose.yaml
`)
	for name, data := range map[string][]byte{
		"devingpanel.yaml": source,
		"Dockerfile":       []byte("FROM scratch\n"),
		"compose.yaml":     []byte("services:\n  web:\n    image: ${DEVINGPANEL_IMAGE_WEB}\n"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest, _, err := projectconfig.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := manifest.ComposeSources(dir)
	if err != nil {
		t.Fatal(err)
	}
	variable := localstate.EnvironmentVariable{HostID: host.ID, Name: "REGION", Value: "original"}
	if err := store.SaveEnvironmentVariable(ctx, project.ID, variable); err != nil {
		t.Fatal(err)
	}
	tasks := []localstate.ReleaseTask{{HostID: host.ID, ProjectID: project.ID, Tag: "test", Result: "pending"}}
	if err := store.CreateBatchTasks(ctx, "inputs-qa", 1, tasks); err != nil {
		t.Fatal(err)
	}
	target := batchTarget{Host: host, Check: releaseCheck{sources: sources, environment: map[string]string{"REGION": variable.Value}}}
	key := make([]byte, 32)
	digest, err := batchInputDigest(key, project, tasks[0], source, "", ids, target)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBatchInputs(ctx, tasks[0].ID, digest, ""); err != nil {
		t.Fatal(err)
	}
	if !batchInputsMatch(ctx, store, key, project, tasks[0], target) {
		t.Fatal("original inputs did not verify")
	}
	variable.Value = "changed"
	if err := store.SaveEnvironmentVariable(ctx, project.ID, variable); err != nil {
		t.Fatal(err)
	}
	if batchInputsMatch(ctx, store, key, project, tasks[0], target) {
		t.Fatal("changed environment still matched")
	}
}

func TestBatchBuildsOncePerPlatformInTargetOrder(t *testing.T) {
	tasks := []localstate.ReleaseTask{
		{Platform: "linux/amd64"},
		{Platform: "linux/arm64"},
		{Platform: "linux/amd64"},
		{Platform: "linux/arm64"},
	}
	if owners := firstTargetPerPlatform(tasks); !slices.Equal(owners, []int{0, 1}) {
		t.Fatalf("build owners = %v", owners)
	}
}

func TestBatchWaitsForCurrentWaveAndStopsOnFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan int, 3)
	failed := make(chan struct{})
	finishPeer := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runBatchWaves(ctx, 3, 2, func(_, _ int) bool { return true }, func(index int) bool {
			started <- index
			if index == 0 {
				close(failed)
				return false
			}
			select {
			case <-finishPeer:
				return true
			case <-ctx.Done():
				return false
			}
		})
	}()
	for range 2 {
		select {
		case index := <-started:
			if index > 1 {
				t.Fatalf("started a later wave: %d", index)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("the first two targets did not run concurrently")
		}
	}
	<-failed
	select {
	case <-done:
		t.Fatal("batch finished before the first wave's peer returned")
	default:
	}
	close(finishPeer)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("batch did not finish")
	}
	if len(started) != 0 {
		t.Fatal("a failed wave started a later target")
	}
}

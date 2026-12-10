package localstate

import (
	"slices"
	"testing"
	"time"

	"github.com/huagelong/devingPanel/internal/hostcheck"
)

func TestRegistryAuthCleanupRequiresExpiredInactiveTaskAndTrustedHost(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config := RegistrySettings{Address: "registry.example.test", Username: "demo", CredentialRef: "reference", Enabled: true}
	if err := store.SaveRegistrySettings(ctx, config, RegistrySettings{}); err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{RegistryRef: config.CredentialRef, Result: "running", Phase: "registry-pull"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	host := Host{Endpoint: hostcheck.Endpoint{Address: "192.0.2.41", Port: 22, User: "qa"}, Fingerprint: "verified-host"}
	older := "/tmp/devingpanel-registry-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	recent := "/tmp/devingpanel-registry-bbbbbbbbbbbbbbbbbbbbbbbbbb"
	for path, age := range map[string]time.Duration{older: 25 * time.Hour, recent: time.Hour} {
		if err := store.TrackRegistryAuth(ctx, task.ID, host, path, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	assertPaths := func(target Host, expected ...string) {
		t.Helper()
		paths, err := store.ExpiredRegistryAuth(ctx, target, now)
		if err != nil || !slices.Equal(paths, expected) {
			t.Fatalf("cleanup candidates = %v, want %v, error %v", paths, expected, err)
		}
	}
	assertPaths(host)
	task.Result = "unknown"
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	assertPaths(host)
	if err := store.CloseRegistryReview(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	assertPaths(host, older)
	for _, change := range []func(*Host){
		func(value *Host) { value.Fingerprint = "changed-host" },
		func(value *Host) { value.User = "another-user" },
		func(value *Host) { value.Port++ },
		func(value *Host) { value.Address = "192.0.2.42" },
	} {
		other := host
		change(&other)
		assertPaths(other)
	}
	if err := store.ForgetRegistryAuth(ctx, older); err != nil {
		t.Fatal(err)
	}
	assertPaths(host)
}

func TestRegistryConfigurationLockedUntilVerification(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config := RegistrySettings{Address: "registry.example.test", Username: "fixture", CredentialRef: "demo-ref", Enabled: true}
	if err := store.SaveRegistrySettings(ctx, config, RegistrySettings{}); err != nil {
		t.Fatal(err)
	}
	tasks := []ReleaseTask{{Result: "pending", Platform: "amd64", RegistryRef: config.CredentialRef}}
	if err := store.CreateBatchTasks(ctx, "registry-test-batch", 1, tasks); err != nil {
		t.Fatal(err)
	}
	task := tasks[0]
	if err := store.StartBatchTarget(ctx, task.ID, "building"); err != nil {
		t.Fatal(err)
	}
	task.Result, task.Phase = "running", "registry-push"
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	if err := store.StageBatchArtifact(ctx, task.ID, BatchArchive{Path: "archive.tar", Digest: "example-digest"}); err != nil {
		t.Fatal(err)
	}
	if err := store.StartBatchTarget(ctx, task.ID, "connecting"); err != nil {
		t.Fatal(err)
	}
	task.Result, task.Phase = "unknown", "registry-push"
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRegistrySettings(ctx, RegistrySettings{}, config); err == nil {
		t.Fatal("configuration changed during a registry release")
	}
	if err := store.CloseRegistryReview(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRegistrySettings(ctx, RegistrySettings{}, config); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateReleaseTask(ctx, ReleaseTask{RegistryRef: config.CredentialRef, Result: "running"}); err == nil {
		t.Fatal("an old review could create a task after the configuration was removed")
	}
	records, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(records) != 1 || records[0].RegistryRef != config.CredentialRef || records[0].Phase != "registry-reviewed" {
		t.Fatalf("wrong registry history: %v", err)
	}
}

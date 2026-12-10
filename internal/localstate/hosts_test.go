package localstate

import (
	"testing"

	"github.com/huagelong/devingPanel/internal/hostcheck"
)

func TestUpdateHostQueuesOnlyReplacedCredential(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	host, err := store.AddHost(ctx, Host{
		Name: "QA", Endpoint: hostcheck.Endpoint{Address: "example.invalid", Port: 22, User: "qa"},
		Auth: "key", CredentialRef: "old-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	updated := host
	updated.CredentialRef = "new-key"
	if err := store.UpdateHost(ctx, host, updated); err != nil {
		t.Fatal(err)
	}
	stale := host
	stale.CredentialRef = "unrelated-key"
	if err := store.UpdateHost(ctx, stale, host); err == nil {
		t.Fatal("stale host update succeeded")
	}
	refs, err := store.HostCredentialsToRemove(ctx)
	if err != nil || len(refs) != 1 || refs[0] != "old-key" {
		t.Fatalf("expected only the replaced credential in the queue, got %v, %v", refs, err)
	}
}

func TestDeleteHostPreservesHistoryAndQueuesCredentials(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	host, err := store.AddHost(ctx, Host{
		Name: "QA", Endpoint: hostcheck.Endpoint{Address: "example.invalid", Port: 22, User: "qa"},
		Auth: "password", CredentialRef: "host-qa",
	})
	must(err)
	project, err := store.ImportProject(ctx, t.TempDir())
	must(err)
	must(store.SaveProjectTargets(ctx, project.ID, []int64{host.ID}))
	must(store.SaveEnvironmentVariable(ctx, project.ID, EnvironmentVariable{HostID: host.ID, Name: "QA", CredentialRef: "env-qa"}))
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: project.ID, Host: host.Name, Result: "running"})
	must(err)
	must(store.SetReleaseRemote(ctx, task.ID, host, "qa", "/release/qa"))
	if err := store.DeleteHost(ctx, host.ID); err == nil {
		t.Fatal("deleted a host with a running release")
	}
	if count, err := store.HostProjectCount(ctx, host.ID); err != nil || count != 1 {
		t.Fatalf("active release changed project bindings: %d, %v", count, err)
	}
	task.Result = "unknown"
	must(store.UpdateReleaseTask(ctx, &task))
	must(store.DeleteHost(ctx, host.ID))
	if ids, err := store.ProjectTargets(ctx, project.ID); err != nil || len(ids) != 0 {
		t.Fatalf("host binding still present: %v, %v", ids, err)
	}
	if vars, err := store.ProjectEnvironment(ctx, project.ID); err != nil || len(vars) != 0 {
		t.Fatalf("host overrides still present: %v, %v", vars, err)
	}
	if history, err := store.ReadReleaseTasks(ctx); err != nil || len(history) != 1 || history[0].HostID != host.ID || history[0].Host != "QA" {
		t.Fatalf("release history lost the host snapshot: %v, %v", history, err)
	}
	if refs, err := store.HostCredentialsToRemove(ctx); err != nil || len(refs) != 2 {
		t.Fatalf("expected both credentials to be queued: %v, %v", refs, err)
	}
}

func TestDeleteHostProtectsFinishedTargetInActiveBatch(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.AddHost(ctx, Host{Name: "First", Endpoint: hostcheck.Endpoint{Address: "first.invalid"}})
	must(err)
	second, err := store.AddHost(ctx, Host{Name: "Second", Endpoint: hostcheck.Endpoint{Address: "second.invalid"}})
	must(err)
	project, err := store.ImportProject(ctx, t.TempDir())
	must(err)
	must(store.SaveProjectTargets(ctx, project.ID, []int64{first.ID, second.ID}))
	tasks := []ReleaseTask{
		{ProjectID: project.ID, HostID: first.ID, Host: first.Name, Result: "failed"},
		{ProjectID: project.ID, HostID: second.ID, Host: second.Name, Result: "pending"},
	}
	must(store.CreateBatchTasks(ctx, "active", 1, tasks))
	if err := store.DeleteHost(ctx, first.ID); err == nil {
		t.Fatal("deleted a host while another target in its batch was queued")
	}
	if count, err := store.HostProjectCount(ctx, first.ID); err != nil || count != 1 {
		t.Fatalf("blocked deletion changed project bindings: %d, %v", count, err)
	}
	must(store.StopBatch(ctx, "active"))
	must(store.DeleteHost(ctx, first.ID))
	history, err := store.ReadReleaseDetails(ctx, tasks[0].ID)
	if err != nil || len(history) != 2 || history[0].HostID != first.ID || history[0].Host != first.Name {
		t.Fatalf("batch history lost the original host after deletion: %+v, %v", history, err)
	}
}

func TestSingleHostBuildKeepsTargetIdentity(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	host, err := store.AddHost(ctx, Host{
		Name: "QA", Endpoint: hostcheck.Endpoint{Address: "example.invalid", Port: 22, User: "qa"},
	})
	must(err)
	legacy, err := store.CreateReleaseTask(ctx, ReleaseTask{Result: "healthy"})
	must(err)
	must(store.SetReleaseRemote(ctx, legacy.ID, host, "qa", "/release/legacy"))
	build, err := store.CreateReleaseTask(ctx, ReleaseTask{HostID: host.ID, Host: host.Name, Phase: "building", Result: "running"})
	must(err)
	if err := store.DeleteHost(ctx, host.ID); err == nil {
		t.Fatal("deleted a host before its running release reached the remote phase")
	}
	if err := store.SetReleaseRemote(ctx, build.ID, Host{ID: host.ID + 1}, "qa", "/release/wrong"); err == nil {
		t.Fatal("accepted remote evidence for a different host")
	}
	build.Result = "failed"
	must(store.UpdateReleaseTask(ctx, &build))
	must(store.DeleteHost(ctx, host.ID))
	history, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(history) != 2 || history[0].HostID != host.ID || history[1].HostID != host.ID {
		t.Fatalf("lost the selected host or the legacy remote host: %+v, %v", history, err)
	}
	// Reopen a database with the pre-upgrade release table.
	_, err = store.db.Execute(ctx, "ALTER TABLE release_tasks DROP COLUMN host_id")
	must(err)
	must(store.Close())
	upgraded, err := Open(ctx, dir)
	must(err)
	defer upgraded.Close()
	details, err := upgraded.ReadReleaseDetails(ctx, legacy.ID)
	if err != nil || len(details) != 1 || details[0].HostID != host.ID {
		t.Fatalf("upgrade lost the legacy remote host: %+v, %v", details, err)
	}
}

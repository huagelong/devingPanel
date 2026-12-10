package localstate

import (
	"errors"
	"slices"
	"testing"
)

func TestDeleteProjectKeepsHistoryAndQueuesCredentials(t *testing.T) {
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
	project, err := store.ImportProject(ctx, "project")
	must(err)
	host, err := store.AddHost(ctx, Host{Name: "test host"})
	must(err)
	must(store.SaveProjectTargets(ctx, project.ID, []int64{host.ID}))
	must(store.SaveEnvironmentVariable(ctx, project.ID, EnvironmentVariable{Name: "API_KEY", CredentialRef: "test-credential"}))
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: project.ID, Tag: "old", Result: "unknown"})
	must(err)
	if err := store.DeleteProject(ctx, project.ID); !errors.Is(err, ErrProjectDeletionBlocked) {
		t.Fatalf("delete with unknown release = %v", err)
	}
	targets, err := store.ProjectTargets(ctx, project.ID)
	if err != nil || !slices.Equal(targets, []int64{host.ID}) {
		t.Fatalf("targets after blocked deletion = %v, %v", targets, err)
	}
	must(store.ResolveReleaseTask(ctx, &task, "verified", "healthy"))
	must(store.DeleteProject(ctx, project.ID))
	targets, err = store.ProjectTargets(ctx, project.ID)
	if err != nil || len(targets) != 0 {
		t.Fatalf("targets after deletion = %v, %v", targets, err)
	}
	variables, err := store.ProjectEnvironment(ctx, project.ID)
	if err != nil || len(variables) != 0 {
		t.Fatalf("variables after deletion = %v, %v", variables, err)
	}
	refs, err := store.HostCredentialsToRemove(ctx)
	if err != nil || !slices.Equal(refs, []string{"test-credential"}) {
		t.Fatalf("cleanup queue = %v, %v", refs, err)
	}
	history, err := store.ReadReleaseDetails(ctx, task.ID)
	if err != nil || len(history) != 1 || history[0].ProjectID != project.ID {
		t.Fatalf("release history = %v, %v", history, err)
	}
	recreated, err := store.ImportProject(ctx, project.Directory)
	must(err)
	if recreated.ID == project.ID {
		t.Fatal("recreated project reused the deleted project's ID")
	}
}

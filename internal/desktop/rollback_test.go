package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestPrepareRollbackChecksArchiveAndPendingTarget(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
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

	host := localstate.Host{ID: 1, Fingerprint: "qa-fingerprint"}
	archive := filepath.Join(t.TempDir(), "release.tar")
	must(os.WriteFile(archive, []byte("saved"), 0600))
	source, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{
		ProjectID: 1, HostID: host.ID, Archive: archive, Result: "healthy",
	})
	must(err)
	must(store.SetReleaseRemote(ctx, source.ID, host, "qa", "/release/original"))
	must(store.SaveReleaseEvidence(ctx, source.ID, "qa-docker", nil))
	materials, err := releaseMaterials(archive, "", "", []projectconfig.ComposeSource{
		{Path: "compose.yaml", Data: []byte("services: {}")},
	})
	must(err)
	must(store.SaveReleaseMaterials(ctx, source.ID, materials))

	check := func(want string) {
		t.Helper()
		if _, issue := prepareRollback(ctx, store, source, []localstate.Host{host}); issue != want {
			t.Fatalf("rollback precheck = %q, want %q", issue, want)
		}
	}
	check("")
	pending, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{ProjectID: source.ProjectID, HostID: host.ID, Result: "unknown"})
	must(err)
	must(store.SetReleaseRemote(ctx, pending.ID, host, "qa", "/release/pending"))
	check("rollback-pending")
	must(store.ResolveReleaseTask(ctx, &pending, "verified", "healthy"))
	check("")

	must(os.WriteFile(archive, []byte("other"), 0600))
	check("rollback-materials")
	must(os.Remove(archive))
	check("rollback-materials")
}

func TestDeletedImageTagDisablesRollbackButKeepsHistoryAndCleanup(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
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
	host := localstate.Host{ID: 1, Fingerprint: "qa-fingerprint"}
	archive := filepath.Join(t.TempDir(), "release-test.tar")
	must(os.WriteFile(archive, []byte("saved"), 0600))
	source, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{
		ProjectID: 1, HostID: host.ID, Images: []string{"docker.io/library/web:old"}, Result: "running",
	})
	must(err)
	source.Archive, source.Result = archive, "healthy"
	must(store.UpdateReleaseTask(ctx, &source))
	must(store.SetReleaseRemote(ctx, source.ID, host, "qa", "/release/original"))
	must(store.SaveReleaseEvidence(ctx, source.ID, "qa-docker", map[string]string{"web": "original"}))
	materials, err := releaseMaterials(archive, "", "", []projectconfig.ComposeSource{{Path: "compose.yaml"}})
	must(err)
	must(store.SaveReleaseMaterials(ctx, source.ID, materials))
	aliases := imageTagAliases("web:old")
	must(store.RecordRemovedImageTag(ctx, "other-docker", aliases))
	if _, issue := prepareRollback(ctx, store, source, []localstate.Host{host}); issue != "" {
		t.Fatalf("removal on another engine affected rollback: %s", issue)
	}
	must(store.RecordRemovedImageTag(ctx, "qa-docker", aliases))
	must(store.RecordRemovedImageTag(ctx, "qa-docker", aliases))
	if _, issue := prepareRollback(ctx, store, source, []localstate.Host{host}); issue != "rollback-materials" {
		t.Fatalf("stale rollback request accepted: %q", issue)
	}
	history, err := store.ReadReleaseTasks(ctx)
	must(err)
	if len(history) != 1 || history[0].Cleanup != "untagged" || history[0].HasMaterials || history[0].Archive != archive || history[0].Result != "healthy" {
		t.Fatalf("wrong history after removing a tag: %+v", history)
	}
	versions, err := store.RetentionVersions(ctx)
	must(err)
	if len(versions) != 1 || !versions[0].CleanupEligible(3) {
		t.Fatalf("remaining files no longer eligible for cleanup: %v", versions)
	}
	if _, issue := prepareReleasePlan(ctx, store, versions[0].ReleaseTask, []localstate.Host{host}, true); issue != "" {
		t.Fatalf("cleanup cannot verify saved materials: %s", issue)
	}
	must(store.BeginCleanup(ctx, source.ID))
	must(store.FinishCleanup(ctx, source.ID))
	history, err = store.ReadReleaseTasks(ctx)
	must(err)
	if len(history) != 1 || history[0].Cleanup != "cleaned" || history[0].Archive != "" {
		t.Fatalf("cleanup did not finish: %v", history)
	}
}

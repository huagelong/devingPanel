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

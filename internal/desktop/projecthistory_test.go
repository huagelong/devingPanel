package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestProjectHistoryKeepsPublishedSnapshotAfterRename(t *testing.T) {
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
	createProject := func(name, image string) (localstate.Project, projectconfig.Manifest, []byte) {
		t.Helper()
		dir := t.TempDir()
		must(os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0600))
		const compose = "services: {web: {image: '${DEVINGPANEL_IMAGE_WEB}'}}\n"
		must(os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(compose), 0600))
		manifest := projectconfig.Manifest{
			Version: 2, Name: name, Tag: "{timestamp}",
			Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: image, Platform: "auto"}},
			Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
		}
		source, err := projectconfig.Save(dir, nil, manifest)
		must(err)
		project, err := store.ImportProject(ctx, dir)
		must(err)
		return project, manifest, source
	}
	project, manifest, baseline := createProject("Original name", "example/web")
	target, err := store.AddHost(ctx, localstate.Host{
		Name: "Original target", Endpoint: hostcheck.Endpoint{Address: "original.invalid", Port: 22},
	})
	must(err)
	must(store.SaveProjectTargets(ctx, project.ID, []int64{target.ID}))
	oldImages := []string{"example/web:v1"}
	released, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{
		ProjectID: project.ID, Project: manifest.Name, HostID: target.ID, Host: target.Name + " · " + target.NetworkAddress(),
		Tag: "v1", Images: oldImages, Phase: "verifying", Result: "running",
		OmittedHosts: []string{"Original omitted host"},
	})
	must(err)
	released.Result = "started"
	must(store.UpdateReleaseTask(ctx, &released))

	updatedTarget := target
	updatedTarget.Name, updatedTarget.Address, updatedTarget.Port = "Moved target", "moved.invalid", 2222
	must(store.UpdateHost(ctx, target, updatedTarget))
	manifest.Name, manifest.Builds[0].Image = "Renamed", "example/replacement"
	_, err = projectconfig.Save(project.Directory, baseline, manifest)
	must(err)
	reopened, err := store.ImportProject(ctx, project.Directory)
	must(err)
	if reopened.ID != project.ID {
		t.Fatalf("renaming changed project ID from %d to %d", project.ID, reopened.ID)
	}
	must(store.SaveProjectTargets(ctx, reopened.ID, nil))
	other, _, _ := createProject(manifest.Name, "example/replacement")
	if other.ID == project.ID {
		t.Fatal("a distinct project with the same name reused the original project ID")
	}
	if tasks, total, err := store.ReadProjectReleasePage(ctx, other.ID, 0, 10); err != nil || total != 0 || len(tasks) != 0 {
		t.Fatalf("same-name project inherited history: %+v, %v", tasks, err)
	}
	tasks, total, err := store.ReadProjectReleasePage(ctx, reopened.ID, 0, 10)
	if err != nil || total != 1 || len(tasks) != 1 {
		t.Fatalf("renamed project lost its history: %+v, %v", tasks, err)
	}
	got := tasks[0]
	if got.ID != released.ID || got.Project != "Original name" || got.HostID != target.ID || got.Host != "Original target · original.invalid:22" ||
		got.Tag != "v1" || got.Result != "started" || !slices.Equal(got.Images, oldImages) ||
		!slices.Equal(got.OmittedHosts, []string{"Original omitted host"}) {
		t.Fatalf("history changed the original release: %+v", got)
	}
	events, err := store.ReadReleaseEvents(ctx, got.ID)
	if err != nil || len(events) != 2 || events[0].Result != "running" || events[1].Result != "started" {
		t.Fatalf("history changed the original release events: %+v, %v", events, err)
	}
}

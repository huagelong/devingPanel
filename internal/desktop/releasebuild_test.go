package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestBuildImagesOnlyBuildsMissingTags(t *testing.T) {
	manifest := projectconfig.Manifest{Builds: []projectconfig.Build{
		{Dockerfile: "Dockerfile.web"}, {Dockerfile: "Dockerfile.worker"},
	}}
	task := localstate.ReleaseTask{Platform: "linux/amd64", Images: []string{"example/web:qa", "example/worker:qa"}}
	for _, test := range []struct {
		name   string
		reused map[string]string
		builds []string
	}{
		{name: "all existing", reused: map[string]string{task.Images[0]: "first", task.Images[1]: "second"}},
		{name: "partially existing", reused: map[string]string{task.Images[0]: "first"}, builds: task.Images[1:]},
		{name: "new release", builds: task.Images},
	} {
		t.Run(test.name, func(t *testing.T) {
			var built []string
			run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
				switch {
				case args[0] == "buildx":
					built = append(built, args[slices.Index(args, "--tag")+1])
				case args[1] == "inspect":
					return []byte(task.Platform), nil
				}
				return nil, nil
			}
			if err := buildImages(t.Context(), t.TempDir(), manifest, task, test.reused, run); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(built, test.builds) {
				t.Fatalf("built %v, want %v", built, test.builds)
			}
		})
	}
}

func TestArchiveKeepsPreflightImageIdentity(t *testing.T) {
	pinned := map[string]string{"example/web:qa": "sha256:original"}
	ids := map[string][]string{"example/web:qa": {"sha256:manifest", "sha256:original"}}
	if !archiveMatchesReuse(ids, pinned) {
		t.Fatal("archive must accept the preflight image ID")
	}
	ids["example/web:qa"] = []string{"sha256:replacement"}
	if archiveMatchesReuse(ids, pinned) {
		t.Fatal("archive must reject replaced image")
	}
}

func TestReleaseRejectsInvalidatedProjectConfiguration(t *testing.T) {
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

	dir := t.TempDir()
	write := func(name, contents string) {
		t.Helper()
		must(os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600))
	}
	write("Dockerfile", "FROM scratch\n")
	const compose = "services: {web: {image: '${DEVINGPANEL_IMAGE_WEB}'}}\n"
	write("compose.yaml", compose)
	manifest := projectconfig.Manifest{
		Version: 2, Name: "QA", Tag: "{timestamp}",
		Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "example/web", Platform: "auto"}},
		Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
	}
	baseline, err := projectconfig.Save(dir, nil, manifest)
	must(err)
	project, err := store.ImportProject(ctx, dir)
	must(err)
	host, err := store.AddHost(ctx, localstate.Host{Name: "QA"})
	must(err)
	must(store.SaveProjectTargets(ctx, project.ID, []int64{host.ID}))
	review := releaseReview{source: baseline, host: host, tag: "qa"}

	checkBlocked := func() {
		t.Helper()
		if _, issue := refreshBuildInputs(ctx, store, project, &review); issue != "manifest-changed" {
			t.Fatalf("release recheck = %q, want manifest-changed", issue)
		}
	}
	manifest.Name = "Changed after preflight"
	_, err = projectconfig.Save(dir, baseline, manifest)
	must(err)
	checkBlocked()
	write(projectconfig.Filename, "version: [broken\n")
	checkBlocked()
	must(os.Remove(filepath.Join(dir, projectconfig.Filename)))
	checkBlocked()
	write(projectconfig.Filename, string(baseline))
	write("compose.yaml", "services: {web: {image: example/web:other}}\n")
	checkBlocked()
}

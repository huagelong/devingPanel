package desktop

import (
	"archive/tar"
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestDanglingImagePreview(t *testing.T) {
	free := "sha256:" + strings.Repeat("a", 64)
	used := "sha256:" + strings.Repeat("b", 64)
	retained := "sha256:" + strings.Repeat("c", 64)
	tagged := "sha256:" + strings.Repeat("d", 64)
	inventory := containerInventory{
		images:   []dockerImage{{ID: tagged, Repository: "web", Tag: "old"}, {ID: used, Repository: "<none>", Tag: "<none>"}},
		instance: "engine-1", usedImages: map[string]bool{used: true}, imageProtection: map[string]bool{retained: true},
	}
	ok := inventory.addDanglingImages(func(args ...string) ([]byte, error) {
		if !slices.Contains(args, "dangling=true") || !slices.Contains(args, "--no-trunc") {
			t.Fatalf("invalid image query: %v", args)
		}
		var rows []string
		for _, id := range []string{free, free, retained, used, tagged} {
			rows = append(rows, `{"ID":"`+id+`","Repository":"<none>","Tag":"<none>"}`)
		}
		return []byte(strings.Join(rows, "\n")), nil
	})
	if !ok || len(inventory.images) != 4 {
		t.Fatalf("unexpected merged image rows: %v", inventory.images)
	}
	if ids, ok := inventory.danglingImageIDs(); !ok || !slices.Equal(ids, []string{free}) {
		t.Fatalf("unexpected cleanup preview: %v", ids)
	}
	for _, change := range []func(*containerInventory){
		func(i *containerInventory) { i.instance = "" },
		func(i *containerInventory) { i.usedImages = nil },
		func(i *containerInventory) { i.imageProtection = nil },
		func(i *containerInventory) { i.cleanupUnavailable = true },
		func(i *containerInventory) {
			i.images = []dockerImage{{ID: "short", Repository: "<none>", Tag: "<none>"}}
		},
	} {
		invalid := inventory
		change(&invalid)
		if ids, ok := invalid.danglingImageIDs(); ok || len(ids) > 0 {
			t.Fatalf("unsafe preview: %v", ids)
		}
	}
}

func TestRemoveDanglingImagesRechecksReferences(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	newID := "sha256:" + strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, fail                            string
		protected, used, tagged, digest, gone bool
		want                                  imageCleanupResult
	}{
		{name: "only the confirmed image", want: imageCleanupResult{removed: 1}},
		{name: "new release reference", protected: true, want: imageCleanupResult{skipped: 1}},
		{name: "stopped container", used: true, want: imageCleanupResult{skipped: 1}},
		{name: "new tag", tagged: true, want: imageCleanupResult{skipped: 1}},
		{name: "repository digest", digest: true, want: imageCleanupResult{skipped: 1}},
		{name: "already gone", gone: true, want: imageCleanupResult{skipped: 1}},
		{name: "cannot read history", fail: "history"},
		{name: "cannot read containers", fail: "container ls"},
		{name: "cannot inspect image", fail: "image inspect"},
		{name: "cannot list images", fail: "image ls"},
		{name: "cannot confirm deletion", fail: "image rm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failure := errors.New("unavailable")
			refs := func() (map[string]bool, error) {
				if tc.fail == "history" {
					return nil, failure
				}
				return map[string]bool{strings.TrimPrefix(id, "sha256:"): tc.protected}, nil
			}
			run := func(args ...string) ([]byte, error) {
				command := strings.Join(args[1:3], " ")
				if command == tc.fail {
					return nil, failure
				}
				switch command {
				case "image ls":
					if tc.gone {
						return []byte(newID), nil
					}
					return []byte(newID + "\n" + id), nil
				case "container ls":
					if !slices.Contains(args, "--all") || !slices.Contains(args, "ancestor="+id) {
						t.Fatal(args)
					}
					if tc.used {
						return []byte("stopped"), nil
					}
				case "image inspect":
					if tc.tagged {
						return []byte(id + " 1 0"), nil
					}
					if tc.digest {
						return []byte(id + " 0 1"), nil
					}
					return []byte(id + " 0 0"), nil
				case "image rm":
					if tc.want.removed != 1 || !slices.Equal(args, []string{"docker", "image", "rm", "--no-prune", "--", id}) {
						t.Fatalf("unexpected deletion: %v", args)
					}
				default:
					t.Fatalf("unexpected command: %v", args)
				}
				return nil, nil
			}
			if got := removeDanglingImages([]string{id}, refs, run); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRemoveImageTagsRechecksEachTag(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	other := "sha256:" + strings.Repeat("b", 64)
	var images []dockerImage
	for _, tag := range []string{"old", "retained", "moved", "used", "other", "failed", "after"} {
		images = append(images, dockerImage{ID: id, Repository: "web", Tag: tag})
	}
	images[3].ID = other
	var removed []string
	refs := func() (map[string]bool, error) {
		return map[string]bool{"web:retained": len(removed) > 0}, nil
	}
	run := func(args ...string) ([]byte, error) {
		ref := args[len(args)-1]
		switch strings.Join(args[1:3], " ") {
		case "container ls":
			if !slices.Contains(args, "--all") {
				t.Fatal("must check stopped containers")
			}
			if ref == "ancestor="+other {
				return []byte("stopped"), nil
			}
		case "container inspect":
			return []byte(`{"Image":"` + other + `","Ref":"web:live"}`), nil
		case "image inspect":
			if strings.Contains(args[4], "RepoTags") {
				return []byte(`["web:used"]`), nil
			}
			if ref == "web:moved" {
				return []byte(other), nil
			}
			return []byte(id), nil
		case "image rm":
			if !slices.Equal(args, []string{"docker", "image", "rm", "--no-prune", "--", ref}) {
				t.Fatalf("unexpected command: %v", args)
			}
			if ref == "web:failed" {
				return nil, errors.New("connection closed")
			}
			removed = append(removed, ref)
		default:
			t.Fatal(args)
		}
		return nil, nil
	}
	var recorded []string
	record := func(tag string) error {
		recorded = append(recorded, tag)
		return nil
	}
	result := removeImageTags(images, refs, run, record)
	if !slices.Equal(recorded, removed) {
		t.Fatalf("recorded %v but only removed %v", recorded, removed)
	}
	if result.removed != 2 || result.skipped != 3 || !slices.Equal(removed, []string{"web:old", "web:other"}) {
		t.Fatalf("unexpected deletion: %v, %+v", removed, result)
	}
	for _, protected := range []map[string]bool{nil, {id: true}} {
		refs := func() (map[string]bool, error) { return protected, nil }
		if result := removeImageTags(images[:1], refs, run, record); result.removed != 0 || len(removed) != 2 {
			t.Fatalf("deleted tag despite missing history or protected image ID: %v", removed)
		}
	}
}

func TestRemoveImageTagAllowsSiblingWhenAnotherTagReferenced(t *testing.T) {
	id := "sha256:" + strings.Repeat("c", 64)
	refs := func() (map[string]bool, error) { return map[string]bool{}, nil }
	for _, tc := range []struct {
		name, target, containerRef string
		want                       string
	}{
		{name: "sibling tag removed when container references another tag", target: "old", containerRef: "web:live", want: "success"},
		{name: "container referenced tag stays protected", target: "live", containerRef: "web:live", want: "protected"},
		{name: "raw image ID container keeps tag protected", target: "old", containerRef: id, want: "protected"},
		{name: "short image ID container keeps tag protected", target: "old", containerRef: strings.TrimPrefix(id, "sha256:")[:12], want: "protected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var removed []string
			run := func(args ...string) ([]byte, error) {
				switch strings.Join(args[1:3], " ") {
				case "container ls":
					return []byte("c1\n"), nil
				case "container inspect":
					return []byte(`{"Image":"` + id + `","Ref":"` + tc.containerRef + `"}`), nil
				case "image inspect":
					if strings.Contains(args[4], "RepoTags") {
						return []byte(`["web:live","web:old"]`), nil
					}
					return []byte(id), nil
				case "image rm":
					removed = append(removed, args[len(args)-1])
					return nil, nil
				default:
					t.Fatalf("unexpected command: %v", args)
					return nil, nil
				}
			}
			got := deleteImageTag(dockerImage{ID: id, Repository: "web", Tag: tc.target}, refs, run)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if (tc.want == "success") != (len(removed) == 1) {
				t.Fatalf("unexpected removed tags: %v", removed)
			}
		})
	}
}

func TestContainerImageTagRef(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		ref    string
		want   string
		wantOK bool
	}{
		{"web:v1", "docker.io/library/web:v1", true},
		{"web", "docker.io/library/web:latest", true},
		{"aa", "docker.io/library/aa:latest", true},
		{"ghcr.io/org/app:v2", "ghcr.io/org/app:v2", true},
		{"web@sha256:" + strings.Repeat("b", 64), "", false},
		{id, "", false},
		{strings.Repeat("a", 12), "", false},
		{"", "", false},
	} {
		got, ok := containerImageTagRef(id, tc.ref)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("containerImageTagRef(%q) = (%q, %v), want (%q, %v)", tc.ref, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestCleanupUnreferencedReleaseTags(t *testing.T) {
	id := "sha256:" + strings.Repeat("d", 64)
	var removed []string
	var inspected []string
	refs := func() (map[string]bool, error) {
		return map[string]bool{"docker.io/library/web:protected": true}, nil
	}
	exclude := map[string]bool{"docker.io/library/web:current": true}
	run := func(args ...string) ([]byte, error) {
		switch strings.Join(args[1:3], " ") {
		case "image ls":
			return []byte(strings.Join([]string{
				"web:active\t" + id,
				"web:failed\t" + id,
				"web:current\t" + id,
				"web:protected\t" + id,
			}, "\n")), nil
		case "image inspect":
			inspected = append(inspected, args[len(args)-1])
			if strings.Contains(args[4], "RepoTags") {
				return []byte(`["web:active","web:failed"]`), nil
			}
			return []byte(id), nil
		case "container ls":
			return []byte("c1\n"), nil
		case "container inspect":
			return []byte(`{"Image":"` + id + `","Ref":"web:active"}`), nil
		case "image rm":
			removed = append(removed, args[len(args)-1])
			return nil, nil
		default:
			t.Fatalf("unexpected command: %v", args)
			return nil, nil
		}
	}
	cleanupUnreferencedReleaseTags([]string{"web:already-gone", "web:failed", "web:failed", "web:current", "web:protected", "web:active", "invalid"}, exclude, refs, run)
	if !slices.Equal(removed, []string{"web:failed"}) {
		t.Fatalf("got removed %v, want [web:failed]", removed)
	}
	if slices.Contains(inspected, "web:already-gone") {
		t.Fatalf("must not inspect absent tags: %v", inspected)
	}
}

func disposableDockerImage(t *testing.T) string {
	t.Helper()
	if os.Getenv("PANEL_TEST_IMAGE_CLEANUP") != "1" {
		t.Skip("requires a local Docker engine")
	}
	var archive bytes.Buffer
	w := tar.NewWriter(&archive)
	if err := w.WriteHeader(&tar.Header{Name: rand.Text(), Mode: 0600}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "docker", "image", "import", "-")
	cmd.Stdin = &archive
	out, err := cmd.Output()
	id := strings.TrimSpace(string(out))
	if err != nil || !validImageID(id) {
		t.Fatalf("cannot create disposable image: %v", err)
	}
	t.Cleanup(func() { exec.Command("docker", "image", "rm", "--no-prune", "--", id).Run() })
	return id
}

func TestBatchImageTagsDocker(t *testing.T) {
	id := disposableDockerImage(t)
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	repo := "devingpanel-test/cleanup-" + strings.ToLower(rand.Text())
	var images []dockerImage
	for _, tag := range []string{"first", "second", "third", "keep-1", "keep-2", "keep-3"} {
		image := dockerImage{ID: id, Repository: repo, Tag: tag}
		ref := image.reference()
		if err := exec.CommandContext(t.Context(), "docker", "image", "tag", id, ref).Run(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { exec.Command("docker", "image", "rm", "--no-prune", "--", ref).Run() })
		task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{
			ProjectID: 1, HostID: 1, Tag: tag, Images: []string{"docker.io/" + ref}, Result: "healthy",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetReleaseRemote(ctx, task.ID, localstate.Host{ID: 1}, "qa", "/release/"+tag); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseEvidence(ctx, task.ID, "test-engine", map[string]string{"web": id}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseMaterials(ctx, task.ID, localstate.ReleaseMaterials{ArchiveDigest: "test"}); err != nil {
			t.Fatal(err)
		}
		images = append(images, image)
	}
	run := func(args ...string) ([]byte, error) {
		if args[2] == "rm" && !strings.HasPrefix(args[len(args)-1], repo+":") {
			t.Fatal("unexpected cleanup target")
		}
		return exec.CommandContext(t.Context(), args[0], args[1:]...).Output()
	}
	refs := func() (map[string]bool, error) {
		return store.ProtectedImageReferences(ctx, "test-engine", 0)
	}
	versions, err := store.RetentionVersions(ctx)
	if err != nil || len(versions) != 6 || !versions[3].CleanupEligible(3) || versions[2].CleanupEligible(3) {
		t.Fatalf("wrong release selection: %v, %v", versions, err)
	}
	if err := store.BeginCleanup(ctx, versions[3].ID); err != nil {
		t.Fatal(err)
	}
	if !removeReleaseTags(ctx, store, "test-engine", versions[3].ID, images[2:3], run) {
		t.Fatal("release cleanup could not remove expired tag")
	}
	if err := store.FinishCleanup(ctx, versions[3].ID); err != nil {
		t.Fatal(err)
	}
	record := func(ref string) error { return store.RecordRemovedImageTag(ctx, "test-engine", imageTagAliases(ref)) }
	if got := removeImageTags([]dockerImage{images[0], images[1], images[3]}, refs, run, record); got.removed != 2 || got.skipped != 1 {
		t.Fatalf("batch tag deletion failed: %+v", got)
	}
	for _, image := range images[3:] {
		out, err := run("docker", "image", "inspect", "--format", "{{.Id}} {{len .RepoTags}}", "--", image.reference())
		if err != nil || strings.TrimSpace(string(out)) != id+" 3" {
			t.Fatalf("only the latest three tags should remain: %s, %v", out, err)
		}
	}
	history, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(history) != 6 || history[3].Cleanup != "cleaned" || history[4].Cleanup != "untagged" || history[5].Cleanup != "untagged" {
		t.Fatalf("wrong release cleanup history: %v, %v", history, err)
	}
}

func TestDanglingImageDocker(t *testing.T) {
	id := disposableDockerImage(t)
	run := func(args ...string) ([]byte, error) {
		if args[2] == "rm" && !slices.Equal(args, []string{"docker", "image", "rm", "--no-prune", "--", id}) {
			t.Fatal("unexpected cleanup target")
		}
		return exec.CommandContext(t.Context(), args[0], args[1:]...).Output()
	}
	var inventory containerInventory
	if !inventory.addDanglingImages(run) || !slices.ContainsFunc(inventory.images, func(image dockerImage) bool { return image.ID == id }) {
		t.Fatal("temporary image missing from dangling image inventory")
	}
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{Phase: "deploying", Result: "running", Images: []string{"web:v1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetReleaseRemote(ctx, task.ID, localstate.Host{ID: 1}, "web", "/release/v1"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReleaseEvidence(ctx, task.ID, "engine-1", map[string]string{"web": id}); err != nil {
		t.Fatal(err)
	}
	refs := func() (map[string]bool, error) { return store.ProtectedImageReferences(ctx, "engine-1", 0) }
	if removeDanglingImages([]string{id}, refs, run).skipped != 1 {
		t.Fatal("release protection did not skip test image")
	}
	if err := store.BeginCleanup(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishCleanup(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if removeDanglingImages([]string{id}, refs, run).removed != 1 {
		t.Fatal("could not remove disposable image")
	}
	if _, err := run("docker", "image", "inspect", "--", id); err == nil {
		t.Fatal("image still present after cleanup")
	}
}

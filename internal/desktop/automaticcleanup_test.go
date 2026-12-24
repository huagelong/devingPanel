package desktop

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestCheckCleanupDockerRequiresNoContainerReferences(t *testing.T) {
	evidence := localstate.ReleaseEvidence{DockerID: "daemon-qa", Directory: "/releases/old"}
	const tag = "example/qa:old"
	for _, test := range []struct {
		name, containers, tags, want string
		queryErr                     error
	}{
		{name: "stopped container still references the directory", containers: "abc123\n", want: "cleanup-unknown"},
		{name: "container lookup failed", queryErr: errors.New("disconnected"), want: "cleanup-unknown"},
		{name: "image tag remains", tags: "sha256:old\n", want: "cleanup-incomplete"},
		{name: "no references or tags"},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := func(args ...string) ([]byte, error) {
				switch {
				case slices.Equal(args, []string{"docker", "info", "--format", "{{.ID}}"}):
					return []byte("daemon-qa\n"), nil
				case slices.Equal(args, []string{"docker", "ps", "-aq", "--filter", "label=com.docker.compose.project.working_dir=/releases/old"}):
					return []byte(test.containers), test.queryErr
				case slices.Equal(args, []string{"docker", "image", "ls", "-q", "--filter", "reference=" + tag}):
					return []byte(test.tags), nil
				default:
					t.Fatalf("unexpected command: %v", args)
					return nil, nil
				}
			}
			if got := checkCleanupDocker(evidence, []string{tag}, run); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestRemainingCleanupTagsChecksOriginalImageAndReferences(t *testing.T) {
	evidence := localstate.ReleaseEvidence{ServiceImages: map[string]string{"web": "sha256:original"}}
	const absent, present = "example/qa:removed", "example/qa:remaining"
	for _, test := range []struct {
		name, image, containers, containerRef, issue string
		protected                                    map[string]bool
	}{
		{name: "original unreferenced image", image: "sha256:original 1"},
		{name: "tag points to a different image", image: "sha256:changed 1", issue: "cleanup-protected"},
		{name: "another tag must not block removal of this obsolete tag", image: "sha256:original 2"},
		{name: "protected alias", image: "sha256:original 2", protected: map[string]bool{"docker.io/" + present: true}, issue: "cleanup-protected"},
		{name: "retained sibling", image: "sha256:original 2", protected: map[string]bool{"sha256:original": true, "example/qa:new": true}},
		{name: "retained sibling missing", image: "sha256:original 2", protected: map[string]bool{"sha256:original": true, "example/qa:missing": true}, issue: "cleanup-protected"},
		{name: "invalid tag count", image: "sha256:original 0", issue: "cleanup-protected"},
		{name: "image is referenced by a container", image: "sha256:original 1", containers: "abc\n", containerRef: present, issue: "cleanup-protected"},
		{name: "sibling tag referenced by container allows removing obsolete tag", image: "sha256:original 2", containers: "abc\n", containerRef: "example/qa:new"},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := func(args ...string) ([]byte, error) {
				switch {
				case slices.Equal(args, []string{"docker", "image", "ls", "-q", "--filter", "reference=" + absent}):
					return nil, nil
				case slices.Equal(args, []string{"docker", "image", "ls", "-q", "--filter", "reference=" + present}):
					return []byte("image\n"), nil
				case slices.Equal(args, []string{"docker", "image", "inspect", "--format", "{{.Id}} {{len .RepoTags}}", "--", present}):
					return []byte(test.image + "\n"), nil
				case slices.Equal(args, []string{"docker", "image", "inspect", "--format", "{{json .RepoTags}}", "--", "sha256:original"}):
					return []byte(`["example/qa:remaining","example/qa:new"]`), nil
				case slices.Equal(args, []string{"docker", "container", "ls", "--all", "--quiet", "--filter", "ancestor=sha256:original"}):
					return []byte(test.containers), nil
				case len(args) >= 6 && args[1] == "container" && args[2] == "inspect":
					return []byte(`{"Image":"sha256:original","Ref":"` + test.containerRef + `"}`), nil
				default:
					t.Fatalf("unexpected command: %v", args)
					return nil, nil
				}
			}
			if test.protected == nil {
				test.protected = map[string]bool{}
			}
			got, issue := remainingCleanupTags([]string{absent, present}, evidence, test.protected, run)
			var want []dockerImage
			if test.issue == "" {
				want = []dockerImage{{ID: "sha256:original", Repository: "example/qa", Tag: "remaining"}}
			}
			if issue != test.issue || !slices.Equal(got, want) {
				t.Fatalf("got tags %v, issue %q, want %v and %q", got, issue, want, test.issue)
			}
		})
	}
}

func TestAutomaticCleanupRetriesUnreachableHostAndPreservesPendingRecord(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := localstate.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}()
	host, err := store.AddHost(ctx, localstate.Host{
		Endpoint: hostcheck.Endpoint{Address: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "qa"},
		Name:     "test SSH host", Auth: "none", Fingerprint: "test-fingerprint",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRetentionPolicy(ctx, 1, localstate.CleanupSchedule{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	tasks := make([]localstate.ReleaseTask, 3)
	for i, tag := range []string{"interrupted", "expired", "retained"} {
		archive := filepath.Join(dir, "release-"+tag+".tar")
		if err := os.WriteFile(archive, []byte(tag), 0600); err != nil {
			t.Fatal(err)
		}
		task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{
			ProjectID: 1, Project: "QA", Host: host.Name, Tag: tag, Images: []string{"example/qa:" + tag},
			Result: "running", Phase: "deploying",
		})
		if err != nil {
			t.Fatal(err)
		}
		task.Archive, task.Result = archive, "healthy"
		if err := store.UpdateReleaseTask(ctx, &task); err != nil {
			t.Fatal(err)
		}
		if err := store.SetReleaseRemote(ctx, task.ID, host, "qa", "/release/"+tag); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseEvidence(ctx, task.ID, "docker-qa", map[string]string{"web": "sha256:test"}); err != nil {
			t.Fatal(err)
		}
		digest, err := archiveDigest(archive)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseMaterials(ctx, task.ID, localstate.ReleaseMaterials{
			ArchiveDigest: digest, Files: []localstate.ReleaseFile{{Name: ".env"}, {Name: "compose.yaml"}},
		}); err != nil {
			t.Fatal(err)
		}
		tasks[i] = task
	}
	if err := store.BeginCleanup(ctx, tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	count, cleaned, pending, retry := runAutomaticCleanup(ctx, store, []localstate.Host{host})
	if count != 1 || cleaned != 0 || pending != 0 || !retry {
		t.Fatalf("retention %d, cleaned %d, newly pending %d, retry %t", count, cleaned, pending, retry)
	}
	versions, err := store.RetentionVersions(ctx)
	if err != nil || len(versions) != 3 {
		t.Fatalf("retained versions: %v, %v", versions, err)
	}
	if versions[0].Cleanup != "" || versions[1].Cleanup != "" || versions[2].Cleanup != "unknown" {
		t.Fatalf("unexpected cleanup changes: %v", versions)
	}
	for _, task := range tasks {
		if _, err := os.Stat(task.Archive); err != nil {
			t.Fatal(err)
		}
	}
}

package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestComposeUpFailure(t *testing.T) {
	ctx := t.Context()
	exit := new(ssh.ExitError)
	poolError := errors.Join(exit, errRemoteNetworkPool)
	notProbed := func() bool {
		t.Error("container lookup should not run")
		return false
	}
	if phase, result := composeUpFailure(ctx, poolError, notProbed); phase != "network-pool" || result != "failed" {
		t.Errorf("address pool exhaustion = %s/%s", phase, result)
	}
	if phase, result := composeUpFailure(ctx, io.EOF, notProbed); phase != "deploying" || result != "unknown" {
		t.Errorf("disconnected SSH = %s/%s", phase, result)
	}
	if phase, result := composeUpFailure(ctx, exit, func() bool { return true }); phase != "health-check" || result != "failed" {
		t.Errorf("unhealthy container = %s/%s", phase, result)
	}
	if phase, result := composeUpFailure(ctx, exit, func() bool { return false }); phase != "deploying" || result != "failed" {
		t.Errorf("other Compose failure = %s/%s", phase, result)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if phase, result := composeUpFailure(canceled, poolError, notProbed); phase != "deploying" || result != "unknown" {
		t.Errorf("canceled deployment = %s/%s", phase, result)
	}
}

func TestUploadReleaseConnectionLost(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "local.tar")
	const archiveSize = 256 * 1024
	if err := os.WriteFile(archive, make([]byte, archiveSize), 0600); err != nil {
		t.Fatal(err)
	}
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	if err := clientConn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	server, err := sftp.NewServer(serverConn, sftp.WithServerWorkingDirectory(root))
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve() }()
	client, err := sftp.NewClientPipe(clientConn, clientConn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	lastProgress := -1
	err = uploadRelease(client, "remote/release", localstate.ReleaseTask{Archive: archive}, "", nil, "", func(percent int) {
		lastProgress = percent
		if percent > 0 {
			_ = serverConn.Close()
		}
	})
	if lastProgress <= 0 || lastProgress >= 100 {
		t.Fatalf("expected interruption after partial upload, last progress: %d%%, error: %v", lastProgress, err)
	}
	if got := uploadOutcome(context.Background(), err); err == nil || got != "unknown" {
		t.Fatalf("interrupted upload error = %v, outcome = %q", err, got)
	}
	info, err := os.Stat(filepath.Join(root, "remote", "release", "images.tar"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= 0 || info.Size() >= archiveSize {
		t.Fatalf("expected a partially uploaded image, size: %d", info.Size())
	}
}

func TestUploadReleaseRejectsReplacedArchive(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "local.tar")
	if err := os.WriteFile(archive, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := archiveDigest(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	if err := clientConn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	server, err := sftp.NewServer(serverConn, sftp.WithServerWorkingDirectory(root))
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve() }()
	client, err := sftp.NewClientPipe(clientConn, clientConn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	task := localstate.ReleaseTask{Archive: archive}
	missing := localstate.ReleaseTask{Archive: filepath.Join(root, "missing.tar")}
	if err := uploadRelease(client, "remote/missing", missing, "", nil, expected, func(int) {}); !errors.Is(err, errReleaseArchiveChanged) {
		t.Fatalf("missing archive did not return an archive error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "remote", "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created a remote release directory without an archive: %v", err)
	}
	if err := uploadRelease(client, "remote/replaced", task, "TEST=1", nil, expected, func(int) {}); !errors.Is(err, errReleaseArchiveChanged) {
		t.Fatalf("expected archive mismatch, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "remote", "replaced", ".env")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("uploaded deployment environment after archive mismatch: %v", err)
	}
	actual, err := archiveDigest(archive)
	if err != nil {
		t.Fatal(err)
	}
	const environment = "TEST=1\n"
	const compose = "services: {}\n"
	sources := []projectconfig.ComposeSource{{Path: "compose/web.yaml", Data: []byte(compose)}}
	var progress []int
	if err := uploadRelease(client, "remote/verified", task, environment, sources, actual, func(percent int) {
		progress = append(progress, percent)
	}); err != nil {
		t.Fatalf("matching archive was rejected: %v", err)
	}
	if len(progress) < 2 || progress[0] != 0 || progress[len(progress)-1] != 100 || !slices.IsSorted(progress) {
		t.Fatalf("unexpected upload progress: %v", progress)
	}
	remote := filepath.Join(root, "remote", "verified")
	for name, want := range map[string]string{"images.tar": "modified", ".env": environment, "compose/web.yaml": compose} {
		data, err := os.ReadFile(filepath.Join(remote, filepath.FromSlash(name)))
		if err != nil || string(data) != want {
			t.Fatalf("uploaded %s differs from its release input: %v", name, err)
		}
	}
	// The archive can change locally after upload. Rollback must still
	// compare it against the digest of the archive that was sent.
	if err := os.WriteFile(archive, []byte("replaced"), 0600); err != nil {
		t.Fatal(err)
	}
	materials, err := releaseMaterials(archive, actual, environment, sources)
	if err != nil || materials.ArchiveDigest != actual {
		t.Fatalf("rollback lost the uploaded archive digest: %+v, %v", materials, err)
	}
}

func TestUploadOutcome(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		err  error
		want string
	}{
		{"lost acknowledgement during write", context.Background(), errors.Join(
			fmt.Errorf("write image: %w", sftp.ErrSSHFxConnectionLost), io.EOF), "unknown"},
		{"SSH channel closed during send", context.Background(), io.EOF, "unknown"},
		{"SFTP transport closed during send", context.Background(), fmt.Errorf("failed to send packet: %w", io.ErrClosedPipe), "unknown"},
		{"server confirms connection loss", context.Background(), &sftp.StatusError{Code: uint32(sftp.ErrSSHFxConnectionLost)}, "unknown"},
		{"release canceled during upload", canceled, os.ErrClosed, "unknown"},
		{"remote permission denied", context.Background(), os.ErrPermission, "failed"},
		{"server rejected write", context.Background(), &sftp.StatusError{Code: uint32(sftp.ErrSSHFxFailure)}, "failed"},
		{"archive missing locally", context.Background(), os.ErrNotExist, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := uploadOutcome(tc.ctx, tc.err); got != tc.want {
				t.Fatalf("uploadOutcome = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReleaseHasUnhealthyContainer(t *testing.T) {
	manifest := projectconfig.Manifest{Builds: []projectconfig.Build{{Service: "web"}}}
	images := []string{"example/web:new"}
	for _, test := range []struct {
		name, output string
		want         bool
	}{
		{"array", `[{"Service":"web","State":"running","Health":"unhealthy","Image":"example/web:new"}]`, true},
		{"JSON lines", `{"Service":"web","State":"running","Health":"unhealthy","Image":"example/web:new"}`, true},
		{"old release", `[{"Service":"web","State":"running","Health":"unhealthy","Image":"example/web:old"}]`, false},
		{"unrelated service", `[{"Service":"worker","State":"running","Health":"unhealthy","Image":"example/web:new"}]`, false},
		{"stopped", `[{"Service":"web","State":"exited","Health":"unhealthy","Image":"example/web:new"}]`, false},
		{"starting", `[{"Service":"web","State":"running","Health":"starting","Image":"example/web:new"}]`, false},
		{"incomplete JSON", `{"Service":"web"`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := releaseHasUnhealthyContainer([]byte(test.output), manifest, images); got != test.want {
				t.Fatalf("got %t, want %t", got, test.want)
			}
		})
	}
}

func TestVerifyContainerEvidenceRequiresMatchingUnhealthyContainer(t *testing.T) {
	evidence := localstate.ReleaseEvidence{
		ProjectKey: "panel", Directory: "/release/new",
		ServiceImages: map[string]string{"web": "sha256:new"},
	}
	for _, test := range []struct {
		health, image, directory, result string
	}{
		{"unhealthy", "sha256:new", "/release/new", "unhealthy"},
		{"unhealthy", "sha256:old", "/release/new", "unknown"},
		{"unhealthy", "sha256:new", "/release/old", "unknown"},
		{"starting", "sha256:new", "/release/new", "unknown"},
		{"healthy", "sha256:new", "/release/new", "healthy"},
	} {
		data := fmt.Appendf(nil, `[{"Image":%q,"Config":{"Labels":{"com.docker.compose.project":"panel",
			"com.docker.compose.project.working_dir":%q,"com.docker.compose.service":"web"}},
			"State":{"Status":"running","Health":{"Status":%q}}}]`, test.image, test.directory, test.health)
		if got := verifyContainerEvidence(data, evidence); got != test.result {
			t.Errorf("health %q, image %q, directory %q: got %q, want %q", test.health, test.image, test.directory, got, test.result)
		}
	}
}

package desktop

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"path"
	"testing"
	"time"

	"github.com/pkg/sftp"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestInspectCleanupTreeProtectsReplacedArchive(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(clientConn.SetDeadline(time.Now().Add(5 * time.Second)))
	server := sftp.NewRequestServer(serverConn, sftp.InMemHandler())
	go func() { _ = server.Serve() }()
	client, err := sftp.NewClientPipe(clientConn, clientConn)
	must(err)
	defer client.Close()

	evidence := localstate.ReleaseEvidence{ProjectKey: "qa", Directory: "/.devingpanel/releases/qa/old"}
	archive := path.Join(evidence.Directory, "images.tar")
	digest := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	materials := localstate.ReleaseMaterials{
		ArchiveDigest: digest("original"),
		Files:         []localstate.ReleaseFile{{Name: ".env", Digest: digest("TEST=1\n")}},
	}
	write := func(name, content string) {
		t.Helper()
		file, err := client.Create(name)
		must(err)
		_, err = file.Write([]byte(content))
		must(err)
		must(file.Close())
	}
	run := func(args ...string) ([]byte, error) {
		file, err := client.Open(args[2])
		if err != nil {
			return nil, err
		}
		defer file.Close()
		content, err := io.ReadAll(file)
		return []byte(digest(string(content)) + "  " + args[2]), err
	}
	must(client.MkdirAll(evidence.Directory))
	write(path.Join(evidence.Directory, ".env"), "TEST=1\n")
	write(archive, "replaced")
	if files, _, issue := inspectCleanupTree(client, evidence, materials, true, run); issue != "cleanup-protected" || len(files) != 0 {
		t.Fatalf("replaced archive returned files %v and issue %q", files, issue)
	}
	write(archive, "original")
	if files, _, issue := inspectCleanupTree(client, evidence, materials, true, run); issue != "" || len(files) != 2 {
		t.Fatalf("intact release returned files %v and issue %q", files, issue)
	}
	must(client.Remove(archive))
	if _, _, issue := inspectCleanupTree(client, evidence, materials, true, run); issue != "cleanup-protected" {
		t.Fatalf("incomplete initial cleanup returned issue %q", issue)
	}
	if files, _, issue := inspectCleanupTree(client, evidence, materials, false, run); issue != "" || len(files) != 1 {
		t.Fatalf("interrupted cleanup returned files %v and issue %q", files, issue)
	}
}

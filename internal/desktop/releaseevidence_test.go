package desktop

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReleaseArchiveImageIDsUsesPerTagArchiveEvidence(t *testing.T) {
	const config = `{"architecture":"amd64"}`
	firstDigest := "sha256:" + strings.Repeat("a", 64)
	secondDigest := "sha256:" + strings.Repeat("b", 64)
	files := []struct{ name, data string }{
		{"config.json", config},
		{"manifest.json", `[{"Config":"config.json","RepoTags":["docker.io/library/first:qa"]}]`},
		{"index.json", fmt.Sprintf(`{"manifests":[
			{"digest":%q,"annotations":{"io.containerd.image.name":"docker.io/library/first:qa"}},
			{"digest":%q,"annotations":{"io.containerd.image.name":"docker.io/example/second:qa"}}
		]}`, firstDigest, secondDigest)},
	}
	filename := filepath.Join(t.TempDir(), "release.tar")
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := tar.NewWriter(file)
	for _, entry := range files {
		if err := writer.WriteHeader(&tar.Header{Name: entry.name, Mode: 0600, Size: int64(len(entry.data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(writer, entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	ids, err := releaseArchiveImageIDs(filename, []string{"first:qa", "example/second:qa"})
	if err != nil {
		t.Fatal(err)
	}
	configDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(config)))
	if !slices.Equal(ids["first:qa"], []string{firstDigest, configDigest}) ||
		!slices.Equal(ids["example/second:qa"], []string{secondDigest}) {
		t.Fatalf("incorrect image identities: %v", ids)
	}
	if _, err := releaseArchiveImageIDs(filename, []string{"missing:qa"}); err == nil {
		t.Fatal("accepted a tag absent from the archive")
	}
}

package projectconfig

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReleaseTagReadsGitHeadFromProjectAndWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git CLI is needed to create the worktree fixture")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	worktree := filepath.Join(root, "linked")
	git := func(dir string, args ...string) string {
		t.Helper()
		command := exec.Command("git", args...)
		command.Dir = dir
		data, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, data)
		}
		return strings.TrimSpace(string(data))
	}
	git(root, "init", repo)
	manifest := Manifest{Tag: "release-{git-sha}-{timestamp}"}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, directory := range []string{root, repo} {
		if _, _, err := manifest.ReleaseTag(directory, now); !errors.Is(err, ErrGitHead) {
			t.Fatalf("expected an unreadable HEAD, got %v", err)
		}
	}
	git(repo, "-c", "user.name=Tag Test", "-c", "user.email=tag@example.invalid", "commit", "--allow-empty", "-m", "fixture")
	commit := git(repo, "rev-parse", "HEAD")
	git(repo, "worktree", "add", "--detach", worktree, commit)
	for _, directory := range []string{repo, worktree} {
		nested := filepath.Join(directory, "project")
		if err := os.Mkdir(nested, 0700); err != nil {
			t.Fatal(err)
		}
		tag, actual, err := manifest.ReleaseTag(nested, now)
		if err != nil || actual != commit || tag != "release-"+commit+"-20261208-120000" {
			t.Fatalf("got %q and %q: %v", tag, actual, err)
		}
	}
}

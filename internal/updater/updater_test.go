package updater

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"0.2.0", "0.2.0", 0},
		{"v0.2.0", "0.2.0", 0},
		{"0.3.0", "0.2.9", 1},
		{"0.2.10", "0.2.9", 1},
		{"0.2.0", "0.3.0", -1},
		{"1.0.0-beta.1", "1.0.0", -1},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0+build.1", "1.0.0+build.2", 0},
		{"0.2.0.1", "0.2.0", 1},
	}
	for _, tc := range tests {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestResolveDownloadURLMappingAndAllowlist(t *testing.T) {
	src := NewDualSource(SourceMirror)
	src.Platform = "windows-amd64"

	ghAsset := "https://github.com/huagelong/devingPanel/releases/download/v0.3.0/devingpanel-0.3.0-windows-amd64.tar.gz"
	mirrorAsset := "https://devingpanel-downloads.devinghub.com/releases/v0.3.0/devingpanel-0.3.0-windows-amd64.tar.gz"

	got, err := src.ResolveDownloadURL(ghAsset, SourceMirror)
	if err != nil || got != mirrorAsset {
		t.Fatalf("GitHub -> Mirror: got %q err %v, want %q", got, err, mirrorAsset)
	}
	got, err = src.ResolveDownloadURL(mirrorAsset, SourceGitHub)
	if err != nil || got != ghAsset {
		t.Fatalf("Mirror -> GitHub: got %q err %v, want %q", got, err, ghAsset)
	}

	rejected := []string{
		"https://evil.example.com/huagelong/devingPanel/releases/download/v0.3.0/app.tar.gz",
		"https://github.com/other/repo/releases/download/v0.3.0/app.tar.gz",
		"http://github.com/huagelong/devingPanel/releases/download/v0.3.0/app.tar.gz",
		"https://github.com/huagelong/devingPanel/releases/download/v0.3.0/app.tar.gz?token=1",
		"https://github.com/huagelong/devingPanel/releases/download/v0.3.0/app.tar.gz#frag",
		"https://user:pass@github.com/huagelong/devingPanel/releases/download/v0.3.0/app.tar.gz",
		"https://devingpanel-downloads.devinghub.com/releases/../secret/app.tar.gz",
		"https://devingpanel-downloads.devinghub.com/releases/v0.3.0/sub%2Fapp.tar.gz",
		"https://devingpanel-downloads.devinghub.com/latest/update-windows-amd64.json",
	}
	for _, raw := range rejected {
		if got, err := src.ResolveDownloadURL(raw, SourceMirror); err == nil {
			t.Errorf("expected error for %q, got %q", raw, got)
		}
	}
}

func TestDualSourceSwitchAndReadOnlyFallback(t *testing.T) {
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/update-windows-amd64.json":
			w.WriteHeader(http.StatusBadGateway)
		case "/releases/v0.3.0/app.tar.gz":
			_, _ = w.Write([]byte("mirror-payload"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirror.Close()

	var ghHits []string
	var gh *httptest.Server
	gh = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ghHits = append(ghHits, r.URL.Path)
		switch r.URL.Path {
		case "/huagelong/devingPanel/releases/latest/download/update-windows-amd64.json":
			_, _ = w.Write([]byte(`{"version":"0.3.0","notes":"## New\n- Fast","date":"2026-12-24T00:00:00Z","url":"` + gh.URL + `/huagelong/devingPanel/releases/download/v0.3.0/app.tar.gz","signature":"sig"}`))
		case "/huagelong/devingPanel/releases/download/v0.3.0/app.tar.gz":
			_, _ = w.Write([]byte("github-payload"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()

	src := NewDualSource(SourceMirror)
	src.GitHubOrigin = gh.URL
	src.MirrorOrigin = mirror.URL
	src.Platform = "windows-amd64"

	ctx := context.Background()
	if _, err := checkManifestReadOnly(ctx, src, "0.2.0"); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected 502 from mirror, got %v", err)
	}

	src.SetSource(SourceGitHub)
	info, err := checkManifestReadOnly(ctx, src, "0.2.0")
	if err != nil || info == nil {
		t.Fatalf("expected update info from GitHub, got %+v, %v", info, err)
	}
	if info.Version != "0.3.0" || info.CanSelfUpdate || !strings.Contains(info.Notes, "Fast") {
		t.Fatalf("unexpected info: %+v", info)
	}

	// Switching source after check redirects asset downloads immediately.
	src.SetSource(SourceMirror)
	body, err := src.Open(ctx, gh.URL+"/huagelong/devingPanel/releases/download/v0.3.0/app.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(body)
	_ = body.Close()
	if string(data) != "mirror-payload" {
		t.Fatalf("expected mirror payload, got %q", string(data))
	}

	src.SetSource(SourceGitHub)
	body, err = src.Open(ctx, mirror.URL+"/releases/v0.3.0/app.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	data, _ = io.ReadAll(body)
	_ = body.Close()
	if string(data) != "github-payload" {
		t.Fatalf("expected github payload, got %q", string(data))
	}

	// Up to date returns nil.
	if up, err := checkManifestReadOnly(ctx, src, "0.3.0"); err != nil || up != nil {
		t.Fatalf("expected nil when up to date, got %+v, %v", up, err)
	}
}

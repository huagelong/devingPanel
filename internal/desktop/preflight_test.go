package desktop

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

var validComposeProject = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func TestComposeProjectKeyAndNormalization(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"plain ascii", "devinggo", "devinggo"},
		{"mixed case spaces dots", "  My App 2.0  ", "my-app-2-0"},
		{"underscores and dashes kept", "Shop_API-1", "shop_api-1"},
		{"leading trailing punctuation", "---Demo_App___", "demo_app"},
		{"collapsed separators", "foo / bar : baz", "foo-bar-baz"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeComposeProjectName(tc.raw); got != tc.want {
				t.Fatalf("normalizeComposeProjectName(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}

	nonASCII := normalizeComposeProjectName("我的项目")
	if !regexp.MustCompile(`^dp-[0-9a-f]{12}$`).MatchString(nonASCII) {
		t.Fatalf("unexpected non-ASCII normalized name: %q", nonASCII)
	}
	if nonASCII != normalizeComposeProjectName("我的项目") {
		t.Fatal("non-ASCII normalization must be deterministic")
	}

	longA := normalizeComposeProjectName(strings.Repeat("a", 70) + "-one")
	longB := normalizeComposeProjectName(strings.Repeat("a", 70) + "-two")
	if !validComposeProject.MatchString(longA) || !validComposeProject.MatchString(longB) || longA == longB {
		t.Fatalf("unexpected long normalized names: %q, %q", longA, longB)
	}

	manifest := projectconfig.Manifest{Name: "My Project"}
	noTopName := []projectconfig.ComposeSource{{Path: "compose.yaml", Data: []byte("services:\n  web:\n    image: nginx\n")}}
	if got := composeProjectKey(manifest, noTopName); got != "my-project" {
		t.Fatalf("expected fallback to manifest name, got %q", got)
	}

	overrideName := []projectconfig.ComposeSource{
		{Path: "compose.yaml", Data: []byte("name: FirstApp\nservices:\n  web:\n    image: nginx\n")},
		{Path: "compose.override.yaml", Data: []byte("name: Second App\n")},
	}
	if got := composeProjectKey(manifest, overrideName); got != "second-app" {
		t.Fatalf("expected later Compose file name to win, got %q", got)
	}
}

func TestResolveInspectedComposeProject(t *testing.T) {
	manifest := projectconfig.Manifest{Name: "devinggo"}
	tempDir := `/tmp/devingpanel-preflight-12345`

	if got := resolveInspectedComposeProject(manifest, true, "custom-app", tempDir); got != "custom-app" {
		t.Fatalf("expected resolved top-level name, got %q", got)
	}
	if got := resolveInspectedComposeProject(manifest, true, "devingpanel-preflight-12345", tempDir); got != "devinggo" {
		t.Fatalf("expected fallback to manifest name when Compose evaluated to temp dir, got %q", got)
	}
	if got := resolveInspectedComposeProject(manifest, false, "devingpanel-preflight", tempDir); got != "devinggo" {
		t.Fatalf("expected manifest name when Compose omits top-level name, got %q", got)
	}
}

func TestComposeModelDetails(t *testing.T) {
	model := []byte(`{
		"name": "  DevingGo  ",
		"services": {
			"web": {"container_name": "/devinggo-web"},
			"api": {"container_name": "devinggo-app"},
			"dup": {"container_name": "devinggo-app"},
			"auto": {},
			"bad": {"container_name": "not valid"}
		}
	}`)
	name, containers := composeModelDetails(model)
	if name != "DevingGo" {
		t.Fatalf("got name %q, want DevingGo", name)
	}
	want := []string{"devinggo-app", "devinggo-web"}
	if !slices.Equal(containers, want) {
		t.Fatalf("got containers %v, want %v", containers, want)
	}
}

func TestFindContainerNameConflicts(t *testing.T) {
	output := []byte(strings.Join([]string{
		"devinggo-app\tdevinggo",
		"devinggo-worker\tdp-old-1",
		"/devinggo-cron\t",
		"unrelated-app\tother",
		"devinggo-worker\tdp-old-1",
		"alias-a,devinggo-db\tlegacy",
		"",
	}, "\n"))
	got := findContainerNameConflicts(output, "devinggo", []string{"devinggo-app", "devinggo-worker", "devinggo-cron", "devinggo-db"})
	want := []string{"devinggo-cron", "devinggo-db (legacy)", "devinggo-worker (dp-old-1)"}
	if !slices.Equal(got, want) {
		t.Fatalf("got conflicts %v, want %v", got, want)
	}

	if none := findContainerNameConflicts([]byte("devinggo-app\tdevinggo\n"), "devinggo", []string{"devinggo-app"}); len(none) != 0 {
		t.Fatalf("same project container must not conflict, got %v", none)
	}
}

func TestPreflightPanelShowsContainerNameConflict(t *testing.T) {
	app := New(t.Context())
	app.release.batchHosts.Set([]localstate.Host{{ID: 1, Name: "web-1", Address: "192.0.2.10", User: "root", Port: 22}})
	app.release.preflight.Set(&preflightProgress{
		stage: "tags",
		index: -1,
		checks: []preflightCheck{{
			phase:   "container-name",
			problem: "devinggo-app (dp-old-1)",
		}},
	})
	tester := ui.NewTester(app.preflightPanel, 800, 300)
	defer tester.Close()
	text := strings.Join(tester.Texts(), "\n")
	if !strings.Contains(text, "devinggo-app (dp-old-1)") || !strings.Contains(text, "同名容器") {
		t.Fatalf("missing Chinese conflict details: %s", text)
	}

	app.english.Set(true)
	tester.Frame()
	text = strings.Join(tester.Texts(), "\n")
	if !strings.Contains(text, "devinggo-app (dp-old-1)") || !strings.Contains(text, "container name") {
		t.Fatalf("missing English conflict details: %s", text)
	}
}

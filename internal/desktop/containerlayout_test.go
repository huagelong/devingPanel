package desktop

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestFilterContainers(t *testing.T) {
	web := dockerContainer{ID: "1", Names: "web", Image: "example/app:v1", Ports: "8080/tcp"}
	db := dockerContainer{ID: "2", Names: "data", Image: "postgres:17"}
	containers := []dockerContainer{web, db}
	for _, test := range []struct {
		query string
		want  []dockerContainer
	}{
		{"  ", containers},
		{" WEB ", []dockerContainer{web}},
		{"POSTGRES", []dockerContainer{db}},
		{"8080", []dockerContainer{web}},
		{"absent", nil},
	} {
		t.Run(test.query, func(t *testing.T) {
			if got := filterContainers(containers, test.query); !slices.Equal(got, test.want) {
				t.Fatalf("filter returned %v, want %v", got, test.want)
			}
		})
	}
}

func TestContainerInventoryLayout(t *testing.T) {
	for _, width := range []int{1876, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.wide.Set(width >= 1100)
			host := localstate.Host{ID: 1, Name: "test-host"}
			inventory := &containerInventory{
				containers: []dockerContainer{
					{ID: "web", Names: "web", Image: "app:v1", State: "running", Status: "Up", Ports: "8080/tcp"},
					{ID: "db", Names: "db", Image: "postgres:17", State: "exited", Status: "Exited"},
				},
				images: []dockerImage{{Repository: "postgres", Tag: "17"}},
			}
			result := ui.NewSignal(inventory)
			refreshed := false
			tester := ui.NewTester(func() {
				a.containerHeading(func() {})
				a.containerInventoryView(func() localstate.Host { return host }, result, func() { refreshed = true }, func() {
					ui.Select(ui.NewSignal(host.Name), []string{host.Name}).Label("主机")
				})
			}, float32(width), 850)
			defer tester.Close()
			cleanup, ok := tester.Find("清理所选主机磁盘")
			selectHost, found := tester.Find("主机")
			if !ok || !found || cleanup.Y >= selectHost.Y {
				t.Fatalf("cleanup and host selector order: %v %v", cleanup, selectHost)
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("containers-%d.png", width))
			if err := tester.Focus("过滤容器"); err != nil {
				t.Fatal(err)
			}
			tester.Type("8080")
			if _, ok := tester.Find("容器 · 1 项"); !ok || !tester.Focused("过滤容器") {
				t.Fatalf("filter lost focus or count: %v", tester.Texts())
			}
			if _, ok := tester.Find("db"); ok {
				t.Fatal("unmatched container remained visible")
			}
			if width < 768 {
				if err := tester.Click("更多容器信息"); err != nil {
					t.Fatal(err)
				}
				if _, ok := tester.Find("端口 · 8080/tcp"); !ok {
					t.Fatal("missing expanded ports")
				}
			}
			if err := tester.Click("web"); err != nil || a.containerLog.Get() == nil || a.containerLog.Get().container.ID != "web" {
				t.Fatalf("click did not open logs for the filtered container: %v", err)
			}
			if err := tester.Focus("过滤容器"); err != nil {
				t.Fatal(err)
			}
			tester.Type("absent")
			if err := tester.Click("清除筛选"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tester.Find("容器 · 2 项"); !ok || !tester.Focused("过滤容器") {
				t.Fatal("clearing the filter did not restore the count and input focus")
			}
			if err := tester.Click("镜像"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tester.Find("postgres:17"); !ok || !a.containerImages.Get() {
				t.Fatal("images tab did not display the image")
			}
			result.Set(&containerInventory{status: hostcheck.SSHFailed})
			tester.Frame()
			if err := tester.Click("重试"); err != nil || !refreshed {
				t.Fatalf("retry did not reload the inventory: %v", err)
			}
		})
	}
}

func captureDesktopLayout(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("PANEL_LAYOUT_CAPTURE")
	if dir == "" {
		return
	}
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tester.Image()); err != nil {
		t.Fatal(err)
	}
}

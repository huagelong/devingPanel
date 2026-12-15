package desktop

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func inventoryFixture() []localstate.Host {
	var rows []localstate.Host
	for index := 1; index <= 120; index++ {
		rows = append(rows, localstate.Host{ID: int64(index), Name: fmt.Sprintf("api-%03d", index), Group: fmt.Sprintf("region-%d", index%4), Endpoint: hostcheck.Endpoint{Address: fmt.Sprintf("192.0.2.%d", index), Port: 22, User: "deploy"}})
	}
	return rows
}

func TestLargeInventoryNavigation(t *testing.T) {
	app := New(t.Context())
	app.docker.Set(dockerStatus{version: "test"})
	app.dataStatus.Set("ready")
	app.hosts.entries.Set(inventoryFixture())
	var entries []projectSummary
	for index := 1; index <= 48; index++ {
		entries = append(entries, projectSummary{Project: localstate.Project{ID: int64(index), Directory: fmt.Sprintf("/web/shop-%d", index)}, name: fmt.Sprintf("site-%02d", index)})
	}
	app.projects.entries.Set(entries)
	app.hostSnapshots = ui.NewSignal(&map[int64]localstate.HostSnapshot{})
	tester := ui.NewTester(func() { app.resourcePane(true) }, 260, 700)
	defer tester.Close()
	if err := tester.Click("region-1"); err != nil {
		t.Fatal(err)
	}
	query := app.resources.queries[overview]
	query.Set("REGION-1 api-117")
	tester.Frame()
	if !tester.HasText("api-117") || tester.HasText("api-001") {
		t.Error("search must reveal matches in collapsed groups")
	}
	if err := tester.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	if tester.HasText("api-117") {
		t.Fatal("clearing search lost collapsed state")
	}
	if err := tester.Click("项目 48"); err != nil {
		t.Fatal(err)
	}
	query.Set("web 48")
	tester.Frame()
	if !tester.HasText("site-48") || tester.HasText("site-01") || tester.HasText("api-048") {
		t.Fatal("unexpected project search results")
	}
}

func TestLargeReleaseSelection(t *testing.T) {
	app := New(t.Context())
	rows := inventoryFixture()
	app.prepareReleaseTargets(projectSummary{}, rows)
	tester := ui.NewTester(app.releaseTargets, 390, 800)
	defer tester.Close()
	if err := tester.Click("筛选目标主机"); err != nil {
		t.Fatal(err)
	}
	tester.Type("region-1")
	if err := tester.Click("取消匹配项"); err != nil {
		t.Fatal(err)
	}
	selected := app.release.batchHosts.Get()
	if len(selected) != 90 || selected[0].ID != 2 || selected[89].ID != 120 {
		t.Fatal("filtered selection changed hidden rows or order")
	}
	if err := tester.Click("选中匹配项"); err != nil {
		t.Fatal(err)
	}
	if len(app.release.batchHosts.Get()) != 120 || app.release.host.Get().ID != 1 {
		t.Fatal("did not restore binding order")
	}
}

func TestLargeDashboardShowsFailuresBeforeHealthyHosts(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	app.hosts.entries.Set(inventoryFixture())
	app.hostSnapshots = ui.NewSignal(&map[int64]localstate.HostSnapshot{120: {Status: "sample-failed"}})
	tester := ui.NewTester(app.dashboardHosts, 480, 1300)
	defer tester.Close()
	if !tester.HasText("api-120") || tester.HasText("api-005") || !tester.HasText("/ 120") {
		t.Fatal("expected five hosts including the last failed host and the full total")
	}
	if err := tester.Click("展开其余 115 台主机"); err != nil || !tester.HasText("api-005") {
		t.Fatalf("expand: %v", err)
	}
	if err := tester.Click("收起主机"); err != nil || tester.HasText("api-005") {
		t.Fatalf("collapse: %v", err)
	}
}

func TestLargeProjectBatchAddStagesOnlyUnboundHosts(t *testing.T) {
	app := New(t.Context())
	app.hosts.entries.Set(inventoryFixture())
	app.compact.Set(true)
	editor := makeProjectEditor(localstate.Project{ID: 1}, projectconfig.Manifest{}, nil, []int64{9, 1})
	tester := ui.NewTester(func() { app.projectTargetForm(editor) }, 390, 800)
	defer tester.Close()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("添加目标")
	click("全选")
	click("取消")
	if !slices.Equal(editor.targetDraft.Get(), []int64{9, 1}) {
		t.Fatal("cancel changed draft")
	}
	click("添加目标")
	click("筛选目标主机")
	tester.Type("region-1")
	click("选中匹配项")
	click("添加到列表 (28)")
	draft := editor.targetDraft.Get()
	if len(draft) != 30 || !slices.Equal(draft[:4], []int64{9, 1, 5, 13}) || draft[29] != 117 || len(editor.targets.Get()) != 2 {
		t.Fatalf("unexpected draft: %v", draft)
	}
	click("筛选列表中的主机")
	tester.Type("api-117")
	click("移除")
	if len(editor.targetDraft.Get()) != 29 || slices.Contains(editor.targetDraft.Get(), 117) || !tester.HasText("没有匹配的主机") {
		t.Fatal("filtered removal affected wrong host")
	}
}

func TestLargeHostSwitchByAddress(t *testing.T) {
	app := New(t.Context())
	rows := inventoryFixture()
	app.containerHost.Set(1)
	app.containerFeedback.Set("previous")
	tester := ui.NewTester(func() { app.containerHostSelect(rows) }, 390, 640)
	defer tester.Close()
	if err := tester.Click("切换主机"); err != nil {
		t.Fatal(err)
	}
	tester.Type("192.0.2.117")
	tester.Key(0, ui.KeyEnter)
	if app.containerHost.Get() != 117 || app.containerFeedback.Get() != "" {
		t.Fatalf("selected %d", app.containerHost.Get())
	}
}

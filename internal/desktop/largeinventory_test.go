package desktop

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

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
	if err := tester.Click("搜索项目名、路径或配置"); err != nil {
		t.Fatal(err)
	}
	tester.Type("web 48")
	tester.Frame()
	if !tester.HasText("site-48") || tester.HasText("site-01") || tester.HasText("api-048") {
		t.Fatal("unexpected project search results")
	}
	if err := tester.Click("主机 120"); err != nil || !tester.HasText("api-002") {
		t.Fatalf("project filter leaked into hosts: %v", err)
	}
}

func TestInventoryOfflineSettingsNavigation(t *testing.T) {
	app := New(t.Context())
	app.docker.Set(dockerStatus{failure: "unavailable"})
	app.navigate(settings)
	tester := ui.NewTester(app.View, 1200, 800)
	defer tester.Close()
	if err := tester.Click("安全"); err != nil || !tester.HasText("本机锁屏") {
		t.Fatalf("offline navigation: %v", err)
	}
}

func TestFilteredImagesSelectOnlyVisibleUnusedTags(t *testing.T) {
	app := New(t.Context())
	inventory := &containerInventory{
		images: []dockerImage{
			{ID: "sha256:111", Repository: "shop", Tag: "old"},
			{ID: "sha256:222", Repository: "shop", Tag: "new"},
			{ID: "sha256:333", Repository: "other", Tag: "old"},
		},
		imageProtection: map[string]bool{}, usedImages: map[string]bool{"sha256:222": true},
	}
	query := ui.NewSignal("")
	filter := ui.NewSignal(0)
	tester := ui.NewTester(func() {
		app.filteredImageList(inventory, inventoryFixture()[0], query, filter)
	}, 900, 690)
	defer tester.Close()
	if err := tester.Click("未使用 2"); err != nil || tester.HasText("shop:new") || !tester.HasText("shop:old") {
		t.Fatalf("unused tags: %v", err)
	}
	if err := tester.Click("搜索镜像名、标签或 ID"); err != nil {
		t.Fatal(err)
	}
	tester.Type("shop old")
	if err := tester.Click("全选未使用镜像"); err != nil || !tester.HasText("批量删除（1）") || tester.HasText("other:old") {
		t.Fatalf("selection includes hidden tags: %v", err)
	}
	query.Set("222")
	tester.Frame()
	if !tester.HasText("没有匹配的镜像") {
		t.Fatal("ID search ignored selected tab")
	}
	if err := tester.Click("全部 3"); err != nil || !tester.HasText("shop:new") || tester.HasText("全选未使用镜像") {
		t.Fatalf("protected tag selection: %v", err)
	}
}

func TestLargePreflightFindsFailureOnLastPage(t *testing.T) {
	app := New(t.Context())
	app.prepareReleaseTargets(projectSummary{}, inventoryFixture())
	checks := make([]preflightCheck, 120)
	checks[0].active = true
	checks[119] = preflightCheck{phase: "remote", status: hostcheck.NetworkUnavailable}
	app.release.preflight.Set(&preflightProgress{stage: "environment", index: -1, checks: checks})
	tester := ui.NewTester(app.preflightPanel, 390, 850)
	defer tester.Close()
	if !tester.HasText("1 / 10") || !tester.HasText("通过 0 · 失败 1 · 检查中 1 · 等待 118") {
		t.Fatal("missing preflight counts")
	}
	if err := tester.Click("下一页"); err != nil || !tester.HasText("2 / 10") {
		t.Fatalf("page change: %v", err)
	}
	if err := tester.Click("只看失败"); err != nil || !tester.HasText("api-120 · deploy@192.0.2.120:22") || tester.HasText("等待检查") {
		t.Fatalf("last failure not isolated: %v", err)
	}
}

func TestInventoryAccountLabels(t *testing.T) {
	app := New(t.Context())
	rows := inventoryFixture()[:2]
	rows[1].Name, rows[1].Address, rows[1].User = rows[0].Name, rows[0].Address, "root"
	app.prepareReleaseTargets(projectSummary{}, rows)
	tester := ui.NewTester(app.releaseTargets, 480, 680)
	defer tester.Close()
	if err := tester.Click("api-001 · root@192.0.2.1:22"); err != nil || len(app.release.batchHosts.Get()) != 1 || app.release.host.Get().ID != 1 {
		t.Fatalf("ambiguous account: %v", err)
	}
}

func TestBindingChangeRequiresNewReviewInSavedOrder(t *testing.T) {
	app := New(t.Context())
	hosts := inventoryFixture()[:5]
	app.hosts.entries.Set(hosts)
	app.prepareReleaseTargets(projectSummary{Project: localstate.Project{ID: 9}}, hosts[:4])
	app.setReleaseBatchTargets([]localstate.Host{hosts[0], hosts[2], hosts[3]})
	app.release.step.Set(releaseConfirmStep)
	app.release.review.Set(&releaseReview{})
	app.refreshReleaseBindings(9, []int64{3, 5, 2, 1})
	if !app.release.adjustingTargets.Get() || app.release.review.Get() != nil || !slices.Equal(app.release.batchHosts.Get(), []localstate.Host{hosts[2], hosts[0]}) {
		t.Fatal("old review, unselected or removed hosts survived binding change")
	}
}

func TestSlowHostDoesNotBlockNextSample(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rows := inventoryFixture()[:2]
		rows[0].Fingerprint = "test"
		rows[1].Fingerprint = "test"
		blocked, quick := 0, 0
		go scheduleHostSamples(ctx, func(context.Context) ([]localstate.Host, error) { return rows, nil }, 10, make(chan int), nil, func(host localstate.Host, run string, sequence int64) error {
			if host.ID == 1 {
				blocked++
				<-ctx.Done()
			} else {
				quick++
			}
			return nil
		})
		synctest.Wait()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if blocked != 1 || quick != 2 {
			t.Fatalf("slow=%d quick=%d", blocked, quick)
		}
	})
}

func TestProjectCacheSkipsFreshFilesAndIsolatesFailures(t *testing.T) {
	entries := []projectSummary{{name: "cached", valid: true, checkedAt: time.Now()}, {Project: localstate.Project{Directory: "broken"}}, {Project: localstate.Project{Directory: "good"}}}
	checkProjectFiles(t.Context(), entries, func(entry projectSummary) (string, bool) { return entry.Directory, entry.Directory == "good" })
	if entries[0].name != "cached" || entries[1].valid || !entries[2].valid {
		t.Fatal(entries)
	}
}

func TestProjectTimeoutDoesNotInvalidateReadyProjects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		unblock := make(chan struct{})
		defer close(unblock)
		entries := []projectSummary{{Project: localstate.Project{Directory: "slow"}}, {Project: localstate.Project{Directory: "fast"}}}
		checkProjectFiles(ctx, entries, func(entry projectSummary) (string, bool) {
			if entry.Directory == "slow" {
				<-unblock
			}
			return entry.Directory, true
		})
		if !entries[0].timedOut || entries[0].valid || !entries[1].valid || entries[1].timedOut {
			t.Fatal(entries)
		}
		checkProjectFiles(t.Context(), entries, func(entry projectSummary) (string, bool) { return "retried", true })
		if !entries[0].timedOut || entries[1].name != "fast" {
			t.Fatal("immediate retry after timeout")
		}
	})
}

func TestCancelPreflightStopsQueuedHosts(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := 0
	runPreflightStage(ctx, make([]batchTarget, 120), "environment", func(request context.Context, target batchTarget) releaseCheck {
		<-request.Done()
		return releaseCheck{}
	}, func(index int, active bool) {
		if active {
			started++
			if started == 4 {
				cancel()
			}
		}
	})
	if started != 4 {
		t.Fatalf("scheduled %d checks", started)
	}
}

func TestDisplayEditsPreserveReviewedConnection(t *testing.T) {
	app := New(t.Context())
	rows := inventoryFixture()[:3]
	rows[0].JumpIDs = "3"
	app.hosts.entries.Set(rows)
	app.prepareReleaseTargets(projectSummary{}, rows[:2])
	app.release.step.Set(releaseConfirmStep)
	check := releaseCheck{jumpHosts: rows[2:]}
	app.release.review.Set(&releaseReview{host: rows[0], check: check, batch: []batchTarget{{Host: rows[0], Check: check}, {Host: rows[1]}}})
	app.resources.closed["region-1"] = ui.NewSignal(true)
	app.updateHostGroup("region-1", "production")
	if !app.resources.closed["production"].Get() || app.release.review.Get().host.Group != "production" {
		t.Fatal("group state did not follow rename")
	}
	jump := rows[2]
	jump.Name = "gateway"
	app.updateHostEntry(jump)
	review := app.release.review.Get()
	if review == nil || review.check.jumpHosts[0].Name != jump.Name || review.batch[0].Check.jumpHosts[0].Name != jump.Name || rows[2].Name == jump.Name {
		t.Fatal("jump host rename did not refresh the review independently of the original snapshot")
	}
	changed := app.hosts.entries.Get()[0]
	changed.Address = "192.0.2.99"
	app.updateHostEntry(changed)
	if app.release.review.Get() != nil || app.release.message.Get() != "host-changed" || app.release.host.Get() != changed || app.release.batchHosts.Get()[0] != changed {
		t.Fatal("address change did not refresh the target and require a new preflight")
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
	app.notify("previous", true)
	tester := ui.NewTester(func() { app.containerHostSelect(rows) }, 390, 640)
	defer tester.Close()
	if err := tester.Click("切换主机"); err != nil {
		t.Fatal(err)
	}
	tester.Type("192.0.2.117")
	tester.Key(0, ui.KeyEnter)
	if app.containerHost.Get() != 117 || app.feedback.Get() != nil {
		t.Fatalf("selected %d", app.containerHost.Get())
	}
}

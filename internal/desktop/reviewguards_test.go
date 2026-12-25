package desktop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestDashboardDismissesCurrentReminders(t *testing.T) {
	for _, width := range []float32{390, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.wide.Set(width >= 1100)
			hosts := []localstate.Host{{ID: 1, Name: "vps1"}, {ID: 2, Name: "vps2"}}
			checks := map[int64]hostObservation{}
			for _, host := range hosts {
				checks[host.ID] = hostObservation{host: host, result: hostcheck.Result{Status: hostcheck.NetworkUnavailable}}
			}
			app.hosts.entries.Set(hosts)
			app.hosts.checks.Set(checks)
			history := ui.NewSignal(&dashboardHistory{})
			view := func() { app.dashboardAttention(history) }
			panel := ui.NewTester(view, width, 360)
			defer panel.Close()
			button, found := panel.Find("关闭提醒")
			if !found || !panel.HasText("需要处理 · 2 项") || button.X < width-70 || button.X+button.W > width || button.Y < 0 || button.Y > 20 {
				t.Fatalf("missing or misplaced dismiss action: %v %v", button, panel.Texts())
			}
			captureDesktopLayout(t, panel, fmt.Sprintf("dashboard-dismiss-%.0f.png", width))
			if err := panel.Click("关闭提醒"); err != nil || panel.HasText("vps1") || panel.HasText("vps2") || app.hosts.detailID.Get() != 0 {
				t.Fatalf("dismiss failed or opened a host: %v %v", err, panel.Texts())
			}
			history.Set(&dashboardHistory{})
			panel.Frame()
			if _, visible := panel.Find("关闭提醒"); visible {
				t.Fatal("background refresh restored dismissed reminders")
			}
			history.Set(&dashboardHistory{latest: []localstate.ReleaseTask{{ID: 3, Project: "shop", Result: "failed"}}})
			panel.Frame()
			if !panel.HasText("发布失败 · shop") || panel.HasText("vps1") || panel.Click("关闭提醒") != nil || panel.HasText("发布失败 · shop") {
				t.Fatalf("new release reminder should be independently dismissible: %v", panel.Texts())
			}
			reopened := ui.NewTester(view, width, 360)
			defer reopened.Close()
			if _, visible := reopened.Find("关闭提醒"); visible {
				t.Fatalf("dismissed reminders returned after reopening overview: %v", reopened.Texts())
			}
		})
	}
}

func TestDashboardDismissalSurvivesRestart(t *testing.T) {
	ctx, directory := t.Context(), t.TempDir()
	host := localstate.Host{ID: 1, Name: "vps1"}
	open := func() *App {
		t.Helper()
		store, err := localstate.Open(ctx, directory)
		if err != nil {
			t.Fatal(err)
		}
		app := New(ctx)
		app.store = store
		app.restoreWorkspace(store.Workspace(ctx))
		app.hosts.entries.Set([]localstate.Host{host})
		app.hosts.checks.Set(map[int64]hostObservation{host.ID: {host: host, result: hostcheck.Result{Status: hostcheck.NetworkUnavailable}}})
		return app
	}
	task := localstate.ReleaseTask{ID: 3, Project: "shop", Result: "failed"}
	history := ui.NewSignal(&dashboardHistory{latest: []localstate.ReleaseTask{task}})
	app := open()
	panel := ui.NewTester(func() { app.dashboardAttention(history) }, 1200, 360)
	if err := panel.Click("关闭提醒"); err != nil {
		t.Fatal(err)
	}
	if saved := app.store.Workspace(ctx); len(saved.DismissedReminders) != 2 {
		t.Fatal("expected both dismissals to be saved before exiting")
	}
	panel.Close()
	app.Close()
	restarted := open()
	defer restarted.Close()
	reopened := ui.NewTester(func() { restarted.dashboardAttention(history) }, 1200, 360)
	defer reopened.Close()
	if _, visible := reopened.Find("关闭提醒"); visible {
		t.Fatalf("dismissed reminders returned after restart: %v", reopened.Texts())
	}
	task.ID++
	history.Set(&dashboardHistory{latest: []localstate.ReleaseTask{task}})
	reopened.Frame()
	if !reopened.HasText("发布失败 · shop") || reopened.HasText("vps1") {
		t.Fatalf("expected only the new release: %v", reopened.Texts())
	}
	restarted.hosts.checks.Set(map[int64]hostObservation{host.ID: {host: host, result: hostcheck.Result{Status: hostcheck.DockerMissing}}})
	reopened.Frame()
	if !reopened.HasText("需要处理 · 2 项") || !reopened.HasText("vps1") {
		t.Fatalf("new host issue was hidden: %v", reopened.Texts())
	}
}

func TestDashboardDismissalSaveFailure(t *testing.T) {
	for _, width := range []float32{390, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			store, err := localstate.Open(t.Context(), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			app.store = store
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			history := ui.NewSignal(&dashboardHistory{latestErr: errors.New("read failed")})
			panel := ui.NewTester(func() {
				app.operationFeedback()
				app.dashboardAttention(history)
			}, width, 480)
			defer panel.Close()
			if err := panel.Click("关闭提醒"); err != nil {
				t.Fatal(err)
			}
			panel.Advance(300 * time.Millisecond)
			message, found := panel.Find("已隐藏提醒，但保存失败。重启后可能再次显示。")
			if !found || message.X < 0 || message.X+message.W > width || message.Y+message.H/2 < 238 || message.Y+message.H/2 > 242 {
				t.Fatalf("missing or clipped save failure: %v %v", message, panel.Texts())
			}
			captureDesktopLayout(t, panel, fmt.Sprintf("dashboard-save-failure-%.0f.png", width))
			if err := panel.Click("关闭提示"); err != nil || app.feedback.Get() != nil || panel.HasText("关闭提醒") {
				t.Fatalf("dismissal failed: %v %v", err, panel.Texts())
			}
		})
	}
}

func TestDashboardShowsReleaseFailureAndOpensDetails(t *testing.T) {
	for _, width := range []float32{390, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.wide.Set(width >= 1100)
			task := localstate.ReleaseTask{ID: 72, Project: "devinggo", Result: "failed", Phase: "deploying",
				ComposeFailure: `{"Reason":"status-unavailable","CommandError":"Error response from daemon: client version 1.53 is too new. Maximum supported API version is 1.41"}`}
			history := ui.NewSignal(&dashboardHistory{latest: []localstate.ReleaseTask{task}})
			panel := ui.NewTester(func() { app.dashboardAttention(history) }, width, 400)
			defer panel.Close()
			text := strings.Join(panel.Texts(), "\n")
			for _, want := range []string{"发布失败", "devinggo", "Docker 版本不兼容", "1.53", "1.41", "查看"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %s in %s", want, text)
				}
			}
			if strings.Contains(text, "待确认") || strings.Contains(text, "docker compose up") || strings.Contains(text, "Error response") {
				t.Fatal(text)
			}
			view, ok := panel.Find("查看")
			if !ok || view.X+view.W > width {
				t.Fatalf("view action outside window: %v", view)
			}
			panel.ClickAt(ui.Point{X: view.X + view.W/2, Y: view.Y + view.H/2})
			if app.page.Get() != deploy || !app.release.history.Get() || app.release.historyDetails.Get() != task.ID {
				t.Fatal("View must open the failed release")
			}
		})
	}
}

func TestDashboardFailureReasonUsesSavedEvidence(t *testing.T) {
	app := New(t.Context())
	for _, test := range []struct{ report, want string }{
		{`{"Reason":"port","Port":8080}`, "端口 8080 已被占用"},
		{`{"Reason":"status-unavailable","CommandError":"Error response from daemon: plugin unavailable"}`, "plugin unavailable"},
		{`{"Containers":[{"Service":"api","Exit":42}]}`, "服务 api 已退出，退出码 42"},
		{"", "容器未能正常启动"},
	} {
		task := localstate.ReleaseTask{Result: "failed", Phase: "deploying", ComposeFailure: test.report}
		if got := app.dashboardFailureReason(task); !strings.Contains(got, test.want) {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
}

func TestReviewPageInteractions(t *testing.T) {
	for _, width := range []float32{390, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.wide.Set(width >= 1100)
			var hosts []localstate.Host
			checks := map[int64]hostObservation{}
			for index := int64(1); index <= 6; index++ {
				host := localstate.Host{ID: index, Name: fmt.Sprintf("node-%d", index)}
				hosts = append(hosts, host)
				checks[index] = hostObservation{host: host, result: hostcheck.Result{Status: hostcheck.DockerMissing}}
			}
			app.hosts.entries.Set(hosts)
			app.hosts.checks.Set(checks)
			history := ui.NewSignal(&dashboardHistory{})
			panel := ui.NewTester(func() { app.dashboardAttention(history) }, width, 800)
			defer panel.Close()
			if panel.HasText("node-6") || panel.Click("展开其余 2 项") != nil || !panel.HasText("node-6") || panel.Click("收起") != nil || panel.HasText("node-6") {
				t.Fatal(panel.Texts())
			}
			history.Set(&dashboardHistory{latest: []localstate.ReleaseTask{{ID: 1, Project: "shop", Result: "unknown"}}})
			panel.Frame()
			if !panel.HasText("shop") || panel.HasText("node-4") {
				t.Fatal("host alerts displaced the release that needs verification")
			}
			editor := makeProjectEditor(localstate.Project{ID: 7, Directory: t.TempDir(), HostGroup: "线上"}, projectconfig.Manifest{}, nil, nil)
			app.projects.editor.Set(editor)
			app.projects.envDialog.Set("线上")
			form := &editor.environment
			form.records.Set([]localstate.EnvironmentVariable{{Name: "PORT", Value: "80"}})
			tools := ui.NewTester(func() { app.projectEnvDialog() }, width, 700)
			defer tools.Close()
			tools.Frame()
			if tools.HasText("校验变量") {
				t.Fatal("validate button should stay hidden until variable editor expands")
			}
			form.expanded.Set(true)
			tools.Frame()
			form.name.Set("PORT")
			if tools.Click("校验变量") != nil || !strings.Contains(form.message.Get(), "变量名已存在") {
				t.Fatal(form.message.Get())
			}
			form.name.Set("HOST")
			form.value.Set("one\ntwo")
			if tools.Click("校验变量") != nil || !strings.Contains(form.message.Get(), "单行") {
				t.Fatal(form.message.Get())
			}
			review := &releaseReview{check: releaseCheck{phase: "ready", reused: map[string]string{"web:test": "sha256:abc"}}, reuseConfirmed: ui.NewSignal(false)}
			version := ui.NewTester(func() { app.releaseVersionFacts(review, []string{"web"}, []string{"web:test"}, review.check.reused) }, width, 800)
			defer version.Close()
			if releaseApproved(review) || !version.HasText("sha256:abc") || version.Click("确认复用上述镜像") != nil || !releaseApproved(review) {
				t.Fatal(version.Texts())
			}
		})
	}
}

func TestRegistryReviewShowsCorrectTransferMethod(t *testing.T) {
	app := New(t.Context())
	app.release.review.Set(&releaseReview{
		host: inventoryFixture()[0], check: releaseCheck{phase: "ready"},
		registry: localstate.RegistrySettings{Enabled: true, Address: "registry.example.com"},
	})
	tester := ui.NewTester(app.releaseConfirmationSummary, 390, 1000)
	defer tester.Close()
	if !tester.HasText("传输方式") || !tester.HasText("镜像仓库 · registry.example.com") || tester.HasText("SSH 直传") {
		t.Fatal(tester.Texts())
	}
}

func TestScopedReviewRejectsSameNameElsewhere(t *testing.T) {
	editor := makeProjectEditor(localstate.Project{ID: 1}, projectconfig.Manifest{Builds: []projectconfig.Build{{Service: "worker", Args: map[string]string{"PORT": "80"}}}}, nil, []int64{1, 2})
	editor.reviewKeys = localstate.BackupProject{Environment: []string{"PORT"}, BuildArgs: []string{"PORT"}, Scopes: []localstate.BackupKeyScope{{Name: "PORT", HostID: 2}, {Name: "PORT", Service: "web"}}}
	editor.environment.records.Set([]localstate.EnvironmentVariable{{Name: "PORT", HostID: 1}})
	environment, arguments := editor.missingReviewKeys()
	if !slices.Equal(environment, []string{"#2 / PORT"}) || !slices.Equal(arguments, []string{"web / PORT"}) {
		t.Fatalf("scope ignored: %v %v", environment, arguments)
	}
	editor.environment.records.Set([]localstate.EnvironmentVariable{{Name: "PORT", HostID: 2}})
	editor.manifest.Builds[0].Service = "web"
	environment, arguments = editor.missingReviewKeys()
	if len(environment)+len(arguments) != 0 {
		t.Fatal("matched scopes still blocked")
	}
}

func TestAttentionPriorityAndStaleCounts(t *testing.T) {
	worst, count := attentionTask([]localstate.ReleaseTask{{Result: "started"}, {Result: "failed"}, {ID: 3, Result: "unknown"}, {Result: "success"}})
	if worst.ID != 3 || count != 3 {
		t.Fatalf("wrong summary %+v %d", worst, count)
	}
	app := New(t.Context())
	sample := localstate.HostSnapshot{Status: "online", HostResourceSample: localstate.HostResourceSample{CollectedAt: time.Now(), RunningContainers: &count, ContainerCountCurrent: true}}
	if !app.hasCurrentContainerCount(sample) {
		t.Fatal("missing current count")
	}
	for _, status := range []string{"sample-failed", "storage-failed", "docker-denied", "network"} {
		sample.Status = status
		if app.hasCurrentContainerCount(sample) {
			t.Fatalf("stale count for %s", status)
		}
	}
}

func TestContainerContextAndHostDraft(t *testing.T) {
	app := New(t.Context())
	host := localstate.Host{ID: 1}
	app.containerLog.Set(&containerLogTarget{host: host})
	app.selectContainerHost(2)
	if app.containerLog.Get() != nil || containerActionAllowed("exited", containerStop) || containerActionAllowed("exited", containerRestart) || !containerActionAllowed("exited", containerStart) {
		t.Fatal("wrong log context or action")
	}
	editor := makeProjectEditor(localstate.Project{ID: 1}, projectconfig.Manifest{}, nil, []int64{1})
	app.projects.editor.Set(editor)
	editor.environment.scope.Set(1)
	editor.environment.name.Set("PORT")
	app.requestHostDeletion(host)
	if notice := app.feedback.Get(); notice == nil || notice.tone != "danger" || !strings.Contains(notice.text, "草稿") || editor.environment.name.Get() != "PORT" {
		t.Fatal("missing draft protection")
	}
}

func TestRegistryCheckIsReadOnlyAndReuseRequiresConsent(t *testing.T) {
	config := localstate.RegistrySettings{Address: "example.invalid"}
	images := []string{"example.invalid/site:1", "example.invalid/site:1", "example.invalid/api:1"}
	var inspected []string
	err := checkRegistryTags(config, images, func(args ...string) ([]byte, error) {
		if len(args) != 3 || args[0] != "manifest" || args[1] != "inspect" {
			t.Fatalf("unexpected command %v", args)
		}
		inspected = append(inspected, args[2])
		return []byte("no such manifest: fixture"), errors.New("missing")
	})
	if err != nil || !slices.Equal(inspected, []string{images[0], images[2]}) {
		t.Fatalf("registry checks %v %v", inspected, err)
	}
	review := &releaseReview{check: releaseCheck{phase: "ready"}, reuseConfirmed: ui.NewSignal(false), batch: []batchTarget{{Check: releaseCheck{phase: "ready", reused: map[string]string{images[0]: "existing"}}}}}
	if releaseApproved(review) {
		t.Fatal("reuse without confirmation")
	}
	review.reuseConfirmed.Set(true)
	if !releaseApproved(review) {
		t.Fatal("reuse blocked despite consent")
	}
}

func TestPreflightBoundedAndOrdered(t *testing.T) {
	batch := make([]batchTarget, 9)
	for index := range batch {
		batch[index].Host.ID = int64(index + 1)
	}
	active, peak := 0, 0
	runPreflightStage(t.Context(), batch, "environment", func(request context.Context, target batchTarget) releaseCheck {
		if _, ok := request.Deadline(); !ok {
			t.Error("missing per-host deadline")
		}
		return releaseCheck{phase: "ready", platform: target.Host.NetworkAddress(), jumpHosts: []localstate.Host{target.Host}}
	}, func(index int, started bool) {
		if started {
			active++
			peak = max(peak, active)
		} else {
			active--
		}
	})
	if peak != 4 || active != 0 {
		t.Fatalf("peak %d active %d", peak, active)
	}
	for index, target := range batch {
		if target.Check.jumpHosts[0].ID != int64(index+1) {
			t.Fatal("reordered results")
		}
	}
}

package desktop

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestReleaseEntryLayout(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := projectconfig.Manifest{
		Version: 1, Name: "myapp", Tag: "a1b2c3d",
		Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "example/web", Platform: "auto"}},
		Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
	}
	if _, err := projectconfig.Save(directory, nil, manifest); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{1876, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			a.page.Set(deploy)
			a.compact.Set(width < 768)
			a.docker.Set(dockerStatus{version: "test"})
			a.projects.entries.Set([]projectSummary{{Project: localstate.Project{ID: 1, Directory: directory}, name: manifest.Name}})
			tester := ui.NewTester(a.View, float32(width), 850)
			defer tester.Close()
			if tester.HasText("下一步") || tester.HasText("开始发布") {
				t.Fatal("preview must offer a check, not a wizard or an unchecked release")
			}
			if tester.HasText("切换项目") != (width < 1100) {
				t.Fatal("switch projects should only appear when the project list is hidden")
			}
			for _, label := range []string{"执行", "历史", manifest.Name, "部署服务", "web", "example/web", "预计版本", manifest.Tag, "开始预检"} {
				bounds, ok := tester.Find(label)
				if !ok || bounds.X < 0 || bounds.X+bounds.W > float32(width)+1 {
					t.Fatalf("%s outside viewport: %v", label, bounds)
				}
			}
			if width < 768 {
				project, _ := tester.Find(manifest.Name)
				tag, _ := tester.Find("预计版本")
				next, _ := tester.Find("开始预检")
				if project.Y+project.H > tag.Y || tag.Y+tag.H >= next.Y {
					t.Fatal("project select, tag preview and next action must stack without overlap")
				}
			}
			if capture := os.Getenv("PANEL_LAYOUT_CAPTURE"); capture != "" {
				screenshot, err := os.Create(filepath.Join(capture, fmt.Sprintf("release-%d.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(screenshot, tester.Image())
				screenshot.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestReleaseProjectClickStartsChecksOnlyInExecution(t *testing.T) {
	app := New(t.Context())
	store, err := localstate.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	app.store = store
	app.dataStatus.Set("ready")
	app.docker.Set(dockerStatus{version: "test"})
	app.projects.busy.Set(true)
	first := projectSummary{Project: localstate.Project{ID: 1, Directory: t.TempDir()}, name: "shop"}
	second := projectSummary{Project: localstate.Project{ID: 2, Directory: t.TempDir()}, name: "catalog"}
	app.projects.entries.Set([]projectSummary{first, second})
	app.release.project.Set(first)
	app.release.history.Set(true)
	tester := ui.NewTester(func() { app.projectResources(deploy, ui.NewSignal("")) }, 300, 640)
	defer tester.Close()
	if err := tester.Click("catalog"); err != nil || app.release.historyProject.Get() != 2 || app.release.project.Get() != first || app.release.message.Get() != "" {
		t.Fatalf("history selection must only filter records: %v", err)
	}
	app.release.history.Set(false)
	tester.Frame()
	if err := tester.Click("catalog"); err != nil || app.release.project.Get() != second || app.release.message.Get() != "draft" || app.release.busy.Get() {
		t.Fatalf("execution must check unsaved changes before reading hosts: %v", err)
	}
}

func TestReleaseComposeCompatibility(t *testing.T) {
	api := hostcheck.ComposeAPI{Requested: "1.53", Maximum: "1.41"}
	args := remoteComposeCommand("/home/test", "/release", "shop", api)
	if !slices.Equal(args[:7], []string{"env", "-i", "PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/home/test", "DOCKER_API_VERSION=1.41", "docker", "compose"}) {
		t.Fatalf("missing verified API: %v", args)
	}
	if strings.Contains(remoteShellCommand(remoteComposeCommand("/home/test", "/release", "shop", hostcheck.ComposeAPI{})), "DOCKER_API_VERSION") {
		t.Fatal("a normal host inherited a different host's Docker API")
	}
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			hosts := inventoryFixture()[:2]
			app.prepareReleaseTargets(projectSummary{}, hosts)
			app.release.preflight.Set(&preflightProgress{stage: "environment", index: -1, checks: []preflightCheck{{phase: "remote", status: hostcheck.ComposeIncompatible, composeAPI: api}, {active: true}}})
			tester := ui.NewTester(app.preflightPanel, float32(width), 850)
			defer tester.Close()
			text := strings.Join(tester.Texts(), "\n")
			if !strings.Contains(text, "客户端请求 1.53，服务端最高支持 1.41") || !strings.Contains(text, "升级 Docker Engine") || !hostSSHReady(hostcheck.ComposeIncompatible) {
				t.Fatal(text)
			}
		})
	}
}

func TestReleaseConfirmationTargets(t *testing.T) {
	t.Setenv("DEVINGPANEL_BATCH_ACCEPTANCE", "")
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			a.page.Set(deploy)
			a.docker.Set(dockerStatus{version: "test"})
			a.compact.Set(width < 768)
			a.wide.Set(width >= 768)
			first := localstate.Host{ID: 2, Name: "vps2", Endpoint: hostcheck.Endpoint{Address: "192.0.2.2", Port: 22}}
			second := localstate.Host{ID: 1, Name: "vps1", Endpoint: hostcheck.Endpoint{Address: "192.0.2.1", Port: 22}}
			bound := []localstate.Host{first, second}
			a.prepareReleaseTargets(projectSummary{Project: localstate.Project{ID: 3}}, bound)
			if got := a.release.batchHosts.Get(); !slices.Equal(got, bound) {
				t.Fatalf("default hosts = %v, want binding order %v", got, bound)
			}
			a.release.step.Set(releaseConfirmStep)
			const imageRef = "example/myapp:a1b2c3d"
			ready := releaseCheck{phase: "ready", platform: "linux/amd64", services: []string{"web"}, images: []string{imageRef}}
			blocked := ready
			blocked.phase = "remote-image"
			ready.reused = map[string]string{imageRef: "sha256:existing"}
			review := &releaseReview{projectName: "myapp", host: first, check: ready, parallelism: 1,
				tag:   "a1b2c3d",
				batch: []batchTarget{{Host: first, Check: ready}, {Host: second, Check: blocked}}}
			a.release.review.Set(review)
			if reviewReady(review) {
				t.Fatal("failed host must block the whole batch")
			}
			review.batch[1].Check = ready
			if !reviewReady(review) {
				t.Fatal("ready hosts of the same architecture must be allowed without acceptance mode")
			}
			review.mixed = true
			if reviewReady(review) {
				t.Fatal("mixed architectures must still use acceptance mode")
			}
			review.mixed = false
			review.batch[1].Check = blocked
			tester := ui.NewTester(a.View, float32(width), 1080)
			defer tester.Close()
			tester.Frame()
			version, _ := tester.Find("发布版本")
			hostList, _ := tester.Find("本次发布到 2 台主机")
			if version.Y >= hostList.Y || version.X != hostList.X {
				t.Fatalf("version and host sections have incorrect layout at %d: %v, %v", width, version, hostList)
			}
			order := []string{"1. vps2", "2. vps1"}
			firstRow, _ := tester.Find(order[0])
			secondRow, _ := tester.Find(order[1])
			if firstRow.Y <= hostList.Y || secondRow.Y <= firstRow.Y || firstRow.X != secondRow.X {
				t.Fatal("host rows must be aligned in binding order")
			}
			if strings.Count(strings.Join(tester.Texts(), "\n"), imageRef) != 1 ||
				!tester.HasText("目标主机的同名标签") || !tester.HasText("待处理") || !tester.HasText("复用本机镜像，跳过构建") {
				t.Fatal("show one image reference and the blocking reason and host status")
			}
			if capture := os.Getenv("PANEL_LAYOUT_CAPTURE"); capture != "" {
				file, err := os.Create(filepath.Join(capture, fmt.Sprintf("release-confirm-native-%d.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, tester.Image())
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, label := range []string{"myapp", "发布版本", "a1b2c3d", "本次发布到 2 台主机", "部署服务", "传输方式", "并行度", "调整目标", "开始发布"} {
				bounds, ok := tester.Find(label)
				if !ok || bounds.X < 0 || bounds.X+bounds.W > float32(width)+1 {
					t.Fatalf("%s outside viewport: %v", label, bounds)
				}
			}
			if bounds, _ := tester.Find("调整目标"); bounds.Y+bounds.H > 1080 {
				tester.Scroll(ui.Point{X: 190, Y: 800}, 0, 1500)
				tester.Frame()
			}
			if err := tester.Click("调整目标"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tester.Find("开始发布"); ok || a.release.review.Get() != nil {
				t.Fatal("adjusting targets must invalidate preflight and hide the start action")
			}
			if err := tester.Click(second.Name + " · " + second.NetworkAddress()); err != nil {
				t.Fatal(err)
			}
			if got := a.release.batchHosts.Get(); !slices.Equal(got, bound[:1]) || a.release.host.Get() != first {
				t.Fatalf("adjusted hosts = %v, want only %v", got, first)
			}
			if err := tester.Click("全选主机"); err != nil {
				t.Fatal(err)
			}
			if got := a.release.batchHosts.Get(); !slices.Equal(got, bound) {
				t.Fatalf("restored hosts = %v, want %v", got, bound)
			}
		})
	}
}

func TestReleaseResultLayout(t *testing.T) {
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			a.wide.Set(width >= 1100)
			a.compact.Set(width < 768)
			first := localstate.ReleaseTask{ID: 4, Position: 1, Project: "devinggo", Tag: "test-release", Host: "vps1",
				BatchID: "test-batch", Platform: "linux/amd64", Result: "running", Phase: "uploading"}
			second := localstate.ReleaseTask{ID: 5, Position: 2, Host: "vps2", BatchID: first.BatchID,
				Platform: "linux/amd64", Result: "pending"}
			a.updateReleaseTask(first)
			a.release.tasks.Set([]localstate.ReleaseTask{second, first})
			a.release.busy.Set(true)
			a.release.uploadProgress.Set(map[int64]int{first.ID: 45})
			a.page.Set(deploy)
			a.docker.Set(dockerStatus{version: "test"})
			a.release.step.Set(releaseResultStep)
			tester := ui.NewTester(a.View, float32(width), 900)
			defer tester.Close()
			labels := []string{"devinggo", "test-release", "目标主机", "预检", "镜像", "传输", "部署", "健康检查", "0/2 台通过健康检查", "vps1", "vps2", "45%", "传输中", "等待", "构建日志", "终止"}
			if width >= 1100 {
				labels = append(labels, "顺序", "主机", "状态", "阶段", "进度", "耗时")
			}
			for _, label := range labels {
				bounds, ok := tester.Find(label)
				if !ok || bounds.X < 0 || bounds.X+bounds.W > float32(width)+1 {
					t.Fatalf("%s outside viewport: %v", label, bounds)
				}
			}
			firstHost, _ := tester.Find("vps1")
			secondHost, _ := tester.Find("vps2")
			summary, _ := tester.Find("devinggo")
			log, _ := tester.Find("构建日志")
			if !(summary.Y < firstHost.Y && firstHost.Y < secondHost.Y && secondHost.Y < log.Y) {
				t.Fatal("summary, hosts in binding order and build log must appear in that order")
			}
			if capture := os.Getenv("PANEL_LAYOUT_CAPTURE"); capture != "" {
				file, err := os.Create(filepath.Join(capture, fmt.Sprintf("release-result-native-%d.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, tester.Image())
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if a.release.openReleaseLog.Get() != first.ID || !tester.HasText("复制日志") {
				t.Fatal("release log did not open by default")
			}
			if err := tester.Click("构建日志"); err != nil {
				t.Fatal(err)
			}
			a.updateReleaseTask(second)
			tester.Frame()
			if tester.HasText("复制日志") || a.release.openReleaseLog.Get() != 0 {
				t.Fatal("a different host in the same batch reopened the log")
			}
			if err := tester.Click("构建日志"); err != nil {
				t.Fatal(err)
			}
			first.Phase, first.Result = "health-check", "failed"
			a.release.batchWaiting.Set(first.BatchID)
			a.replaceReleaseTask(first)
			tester.Frame()
			if a.release.openReleaseLog.Get() != first.ID || !tester.HasText("跳过此台继续") || !tester.HasText("已暂停") {
				t.Fatal("task updates must keep the log open and surface failure recovery")
			}
			recovery, _ := tester.Find("跳过此台继续")
			waiting, _ := tester.Find("vps2")
			if recovery.Y >= waiting.Y || tester.HasText("45%") || !tester.HasText("容器已启动，但健康检查未通过。") {
				t.Fatal("the failed host must replace progress with the cause and actions before the waiting host")
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("release-paused-%d.png", width))
			if width < 768 {
				tester.Scroll(ui.Point{X: 190, Y: 800}, 0, 1500)
				tester.Frame()
			}
			if err := tester.Click("构建日志"); err != nil {
				t.Fatal(err)
			}
			a.updateReleaseTask(first)
			tester.Frame()
			if tester.HasText("复制日志") {
				t.Fatal("refresh reopened a manually collapsed log")
			}
			a.release.batchWaiting.Set("")
			a.release.busy.Set(false)
			first.Result = "canceled"
			a.refreshBatchResults(first.BatchID, []localstate.ReleaseTask{first, second})
			tester.Frame()
			if a.release.active.Get().Result != "canceled" || tester.HasText("复制日志") {
				t.Fatal("batch completion did not refresh the active task or preserve the collapsed log")
			}
			next := localstate.ReleaseTask{ID: 6, Host: "vps1", Project: "shop", Result: "running", Phase: "building"}
			a.updateReleaseTask(next)
			tester.Frame()
			if a.release.openReleaseLog.Get() != next.ID || !tester.HasText("复制日志") {
				t.Fatal("starting a new release did not open its log")
			}
		})
	}
}

func TestReleaseOutcomeKeepsUnknownVisibleDuringParallelWork(t *testing.T) {
	app := New(t.Context())
	tasks := []localstate.ReleaseTask{{Result: "running", Phase: "deploying"}, {Result: "unknown", Phase: "uploading"}}
	tester := ui.NewTester(func() { app.releaseOutcome(tasks, false) }, 390, 120)
	defer tester.Close()
	if !tester.HasText("待核实") || tester.HasText("发布进行中") {
		t.Fatalf("a running peer hid the unresolved host: %v", tester.Texts())
	}
}

func TestReleaseResultTracksHealthAndUnverifiedHosts(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.theme.Set(desktopTheme(true))
			app.dataStatus.Set("ready")
			app.page.Set(deploy)
			app.release.step.Set(releaseResultStep)
			task := localstate.ReleaseTask{ID: 10, Project: "catalog", Tag: strings.Repeat("a1b2c3d4", 5), Host: "web-1", Platform: "linux/amd64", Phase: "verifying", Result: "running", StartedMS: time.Now().UnixMilli()}
			app.updateReleaseTask(task)
			app.release.busy.Set(true)
			tester := ui.NewTester(app.View, float32(width), 840)
			defer tester.Close()
			tester.Advance(time.Second)
			if !tester.HasText("已用时") || !tester.HasText("正在核对容器状态和镜像版本") || !tester.HasText("无法读取发布日志") {
				t.Fatal(tester.Texts())
			}
			if err := tester.Click("重试"); err != nil || !tester.HasText("无法读取发布日志") || app.release.openReleaseLog.Get() != task.ID {
				t.Fatalf("failed log retry should preserve the open release: %v", err)
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("release-dark-running-%d.png", width))
			app.release.busy.Set(false)
			task.FinishedMS = task.StartedMS + 18000
			for _, sample := range []struct{ result, label string }{{"unknown", "核实远端结果"}, {"started", "已启动，未验证就绪"}, {"failed", "发布失败"}, {"healthy", "发布成功"}} {
				task.Result = sample.result
				app.updateReleaseTask(task)
				tester.Frame()
				healthy := sample.result == "healthy"
				if !tester.HasText(sample.label) || tester.HasText("发布成功") != healthy || tester.HasText("1/1 台通过健康检查") != healthy || !tester.HasText("耗时 18s") {
					t.Fatalf("wrong result for %s: %v", sample.result, tester.Texts())
				}
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("release-dark-success-%d.png", width))
			if err := tester.Click("准备下一次发布"); err != nil || app.release.active.Get() != nil || app.release.step.Get() != releaseProjectStep {
				t.Fatalf("cannot return to the preview: %v", err)
			}
		})
	}
}

func TestReleaseTargetHeaderAlignment(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			host := localstate.Host{
				ID:       1,
				Name:     "node-1",
				Endpoint: hostcheck.Endpoint{Address: "192.0.2.10", Port: 22, User: "deploy"},
			}
			app.release.targets.Set([]localstate.Host{host})
			target := batchTarget{Host: host, Check: releaseCheck{phase: "ready", platform: "linux/amd64"}}
			targets := []batchTarget{target}
			review := &releaseReview{host: host, check: target.Check, batch: targets}

			tester := ui.NewTester(func() {
				app.releaseTargetFacts(targets, review)
			}, width, 300)
			defer tester.Close()
			tester.Frame()

			title, ok1 := tester.Find("本次发布到 1 台主机")
			badge, ok2 := tester.Find("预检通过")
			adjust, ok3 := tester.Find("调整目标")
			if !ok1 || !ok2 || !ok3 {
				t.Fatalf("missing header elements: title=%v badge=%v adjust=%v texts=%v", ok1, ok2, ok3, tester.Texts())
			}
			for name, rect := range map[string]ui.Rect{"title": title, "badge": badge, "adjust": adjust} {
				if rect.X < 0 || rect.X+rect.W > width+1 {
					t.Fatalf("%s out of bounds at width %.0f: %+v", name, width, rect)
				}
			}
			if width >= 1200 {
				if !(title.X < badge.X && badge.X < adjust.X) {
					t.Fatalf("expected order title < badge < adjust: title=%+v badge=%+v adjust=%+v", title, badge, adjust)
				}
				titleCY := title.Y + title.H/2
				badgeCY := badge.Y + badge.H/2
				adjustCY := adjust.Y + adjust.H/2
				if math.Abs(float64(badgeCY-titleCY)) > 3 || math.Abs(float64(badgeCY-adjustCY)) > 3 {
					t.Fatalf("vertical centers misaligned: titleCY=%.1f badgeCY=%.1f adjustCY=%.1f", titleCY, badgeCY, adjustCY)
				}
			}
		})
	}
}

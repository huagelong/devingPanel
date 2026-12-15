package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
		Version: 2, Name: "myapp", Tag: "a1b2c3d",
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
			for _, label := range []string{"执行", "历史", "选择项目", "确认发布", "执行结果", "项目与版本", "预计发布标识，以确认页为准", manifest.Tag, "下一步"} {
				bounds, ok := tester.Find(label)
				if !ok || bounds.X < 0 || bounds.X+bounds.W > float32(width)+1 {
					t.Fatalf("%s outside viewport: %v", label, bounds)
				}
			}
			if width < 768 {
				project, _ := tester.Find("项目")
				tag, _ := tester.Find("预计发布标识，以确认页为准")
				next, _ := tester.Find("下一步")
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
			version, _ := tester.Find("项目与版本")
			hostList, _ := tester.Find("本次发布到 2 台主机")
			if width >= 1100 && (version.Y != hostList.Y || version.X >= hostList.X) ||
				width < 768 && (version.Y >= hostList.Y || version.X != hostList.X) {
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
			for _, label := range []string{"项目与版本", "本次发布到 2 台主机", "部署服务", "传输方式", "并行度", "调整目标", "开始发布"} {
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
			if err := tester.Click("按绑定顺序选择全部主机"); err != nil {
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
			for _, label := range []string{"devinggo", "test-release", "顺序", "主机", "状态", "阶段", "进度", "耗时", "vps1", "vps2", "构建日志", "终止"} {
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

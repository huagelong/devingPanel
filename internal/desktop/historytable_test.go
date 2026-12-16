package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestReleaseHistoryTableAlignment(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			records := [][]localstate.ReleaseTask{
				{{ID: 2, Project: "devinggo", Tag: "release-success", CreatedAt: "2026-12-10 14:12:14", Result: "healthy"}},
				{{ID: 1, Project: "devinggo", Tag: "release-failure", Result: "failed"}, {ID: 3, Result: "canceled"}},
			}
			tester := ui.NewTester(func() { a.releaseHistoryTable(records, true) }, float32(width), 840)
			defer tester.Close()
			tester.Frame()
			for _, label := range []string{"release-success", "release-failure", "成功", "失败", "详情", "回滚"} {
				bounds, found := tester.Find(label)
				if !found || bounds.X < 0 || bounds.X+bounds.W > float32(width)+1 {
					t.Fatalf("%s outside the viewport: %v", label, bounds)
				}
			}
			if width == 390 {
				if tester.HasText(records[0][0].CreatedAt) {
					t.Fatal("time should be collapsed at narrow width")
				}
				if err := tester.Click("更多发布信息"); err != nil || !tester.HasText(records[0][0].CreatedAt) {
					t.Fatalf("could not expand release information: %v", err)
				}
			} else {
				header, _ := tester.Find("发布标识")
				tag, _ := tester.Find("release-success")
				if header.X != tag.X || header.Y >= tag.Y {
					t.Fatalf("tag header and value should share a column: %v, %v", header, tag)
				}
			}
			if dir := os.Getenv("PANEL_LAYOUT_CAPTURE"); dir != "" {
				file, err := os.Create(filepath.Join(dir, fmt.Sprintf("release-history-%d.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, tester.Image())
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestReleaseRollbackPickerShowsVersionAndCancelKeepsHistory(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "test.tar")
	if err := os.WriteFile(archive, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.hosts.entries.Set([]localstate.Host{{ID: 1}, {ID: 2}})
			first := localstate.ReleaseTask{ID: 1, Project: "catalog", Tag: strings.Repeat("abcd", 10), HostID: 1, Host: "web-1", Result: "healthy", HasMaterials: true, Archive: archive}
			second := first
			second.ID, second.HostID, second.Host = 2, 2, "web-2"
			tester := ui.NewTester(func() { app.releaseHistoryTable([][]localstate.ReleaseTask{{first, second}}, true) }, float32(width), 600)
			defer tester.Close()
			tester.Frame()
			if err := tester.Click("回滚"); err != nil {
				t.Fatal(err)
			}
			tester.Advance(250 * time.Millisecond)
			for _, label := range []string{"选择回滚主机", first.Project, first.Tag, first.Host, second.Host, "关闭"} {
				bounds, found := tester.Find(label)
				if !found || bounds.X < 0 || bounds.X+bounds.W > float32(width)+1 {
					t.Fatalf("rollback target %s missing or clipped: %v %v", label, bounds, tester.Texts())
				}
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("release-rollback-%d.png", width))
			if err := tester.Click("关闭"); err != nil || app.release.busy.Get() || !tester.HasText("详情") || tester.HasText("选择回滚主机") {
				t.Fatalf("closing the picker should leave history idle: %v", err)
			}
		})
	}
}

func TestHistoryDetailsButtonMatchesAcrossResults(t *testing.T) {
	for _, width := range []int{1200, 390} {
		for _, global := range []bool{true, false} {
			var success ui.Rect
			for i, result := range []string{"healthy", "failed"} {
				a := New(t.Context())
				task := localstate.ReleaseTask{ID: int64(i + 1), Project: "web", Tag: "v1", Result: result}
				tester := ui.NewTester(func() {
					a.releaseHistoryTable([][]localstate.ReleaseTask{{task}}, global)
				}, float32(width), 640)
				tester.Frame()
				button, found := tester.Find("详情")
				if !found {
					t.Fatal("missing details button")
				}
				if i == 0 {
					success = button
				} else if button.X != success.X || button.W != success.W || button.H != success.H {
					t.Fatalf("width %d, global %t: success %v, failure %v", width, global, success, button)
				}
				originalPage := a.page.Get()
				if err := tester.Click("详情"); err != nil || a.release.historyDetails.Get() != task.ID || a.page.Get() != originalPage {
					t.Fatalf("wrong details for %s: %v", result, err)
				}
				tester.Close()
			}
		}
	}
}

func TestReleaseHistoryDetailSheet(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			task := localstate.ReleaseTask{ID: 3, Project: "devinggo", Tag: "release-detail", Host: "vps1", Result: "healthy", Cleanup: "untagged"}
			tester := ui.NewTester(func() {
				ui.Button("详情").OnClick(func() { a.release.historyDetails.Set(task.ID) })
				a.releaseHistorySheet(func(id int64) {
					a.releaseHistoryContent(id, []localstate.ReleaseTask{task}, ui.NewSignal[*bool](nil))
				})
			}, float32(width), 840)
			defer tester.Close()
			tester.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
			if err := tester.Click("详情"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			moving, found := tester.Find("发布详情")
			left := float32(max(0, width-672))
			if !found || moving.X <= left || moving.X > left+32 || moving.Y < 44 {
				t.Fatalf("unexpected opening position: %v", moving)
			}
			tester.Advance(220 * time.Millisecond)
			for _, label := range []string{"发布详情", task.Project, task.Tag, "1/1 台通过健康检查", "目标主机（1 台）", task.Host, "镜像标签已删除，无法回滚。", "构建日志", "关闭"} {
				bounds, found := tester.Find(label)
				if !found || bounds.X < float32(max(0, width-672)) || bounds.X+bounds.W > float32(width)+1 {
					t.Fatalf("%s outside the right-side panel: %v", label, bounds)
				}
				if bounds.Y < 44 {
					t.Fatalf("%s overlaps the title bar: %v", label, bounds)
				}
			}
			frame := tester.Image()
			if frame.At(width-8, 820) != frame.At(width-8, 800) || frame.At(width-8, 820) == frame.At(0, 0) {
				t.Fatal("detail sheet must have an opaque surface distinct from the dimmed background")
			}
			if dir := os.Getenv("PANEL_LAYOUT_CAPTURE"); dir != "" {
				file, err := os.Create(filepath.Join(dir, fmt.Sprintf("release-history-detail-%d.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, tester.Image())
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			tester.SetTitleBar(ui.TitleBar{})
			tester.Frame()
			if closeButton, ok := tester.Find("关闭"); !ok || closeButton.Y >= 44 {
				t.Fatalf("fullscreen retained the title bar gap: %v", closeButton)
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if a.release.historyDetails.Get() != 0 {
				t.Fatal("Escape should close release details")
			}
			if err := tester.Click("详情"); err != nil {
				t.Fatal(err)
			}
			tester.SetTitleBar(ui.TitleBar{Height: 56, Right: 160, Bottom: 56})
			tester.Frame()
			if closeButton, ok := tester.Find("关闭"); !ok || closeButton.Y < 56 {
				t.Fatalf("close button overlaps resized title bar: %v", closeButton)
			}
			if err := tester.Click("关闭"); err != nil || a.release.historyDetails.Get() != 0 {
				t.Fatalf("could not close release details: %v", err)
			}
		})
	}
}

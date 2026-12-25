package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestHostFormResizeAndDismiss(t *testing.T) {
	a := New(t.Context())
	a.page.Set(hosts)
	a.docker.Set(dockerStatus{version: "test"})
	a.dataStatus.Set("ready")
	tester := ui.NewTester(a.View, 1440, 850)
	defer tester.Close()
	if err := tester.Click("添加主机"); err != nil {
		t.Fatal(err)
	}
	form := a.hosts.form.Get()
	draft := rand.Text()
	form.password.Set(draft)
	form.proxyPassword.Set(draft)
	for _, width := range []int{390, 1440} {
		tester.Resize(float32(width), 850)
		a.compact.Set(width < 768)
		a.wide.Set(width >= 1100)
		tester.Frame()
		if a.hosts.form.Get() != form || form.password.Get() != draft || form.proxyPassword.Get() != draft {
			t.Fatalf("resizing to %d discarded the credential draft", width)
		}
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if a.hosts.form.Get() != nil || form.password.Get() != "" || form.proxyPassword.Get() != "" {
		t.Fatal("closing the form must clear credential drafts")
	}
}

func TestGroupRenameKeepsCreateDraft(t *testing.T) {
	for _, width := range []int{390, 1440} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			a.page.Set(hosts)
			a.compact.Set(width < 768)
			a.wide.Set(width >= 1100)
			a.docker.Set(dockerStatus{version: "test"})
			a.dataStatus.Set("ready")
			a.hosts.groups.Set([]string{"staging"})
			tester := ui.NewTester(a.View, float32(width), 850)
			defer tester.Close()
			if width < 1100 {
				if err := tester.Click("切换侧栏"); err != nil {
					t.Fatal(err)
				}
			}
			for _, label := range []string{"管理分组", "新分组名称"} {
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			tester.Type("second")
			if err := tester.Click("编辑分组"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			form := a.hosts.groupDialog.Get()
			if form.name.Get() != "second" || form.rename.Get() != "staging" || !tester.HasText("创建分组") {
				t.Fatal("rename must preserve the create row and its draft")
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("group-rename-%d.png", width))
			if err := tester.Click("取消"); err != nil {
				t.Fatal(err)
			}
			if form.name.Get() != "second" || form.editing.Get() != "" {
				t.Fatal("cancelling rename changed the draft")
			}
		})
	}
}

func TestHostChoiceLabelsAvoidAliasCollisions(t *testing.T) {
	hosts := []localstate.Host{{ID: 1, Name: "web"}, {ID: 2, Name: "web"}}
	alias := hostChoiceLabels(hosts)[1]
	hosts = append(hosts, localstate.Host{ID: 3, Name: alias})
	labels := hostChoiceLabels(hosts)
	for i, label := range labels {
		if slices.Index(labels, label) != i {
			t.Fatalf("label for host %d selects a different host", hosts[i].ID)
		}
	}
}

func TestWorkspaceConfirmation(t *testing.T) {
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			a.compact.Set(width < 768)
			a.wide.Set(width >= 1100)
			a.docker.Set(dockerStatus{version: "test"})
			a.page.Set(hosts)
			tester := ui.NewTester(a.View, float32(width), 820)
			defer tester.Close()
			for _, action := range []string{"取消", "关闭", "Escape", "删除", "锁屏"} {
				result := make(chan int, 2)
				req := &confirmation{
					icons: []string{"delete"},
					options: mygo.MessageOptions{
						Title: "删除主机？", Message: "web-1", Detail: "仅移除本机配置。",
						Buttons: []string{"取消", "删除"}, DestructiveButtons: []int{1},
					},
					onResult: func(button int) { result <- button },
				}
				a.confirmation.Set(req)
				tester.Frame()
				if action == "删除" {
					tester.Advance(300 * time.Millisecond)
					captureDesktopLayout(t, tester, fmt.Sprintf("confirmation-%d.png", width))
				}
				switch action {
				case "Escape":
					tester.Key(0, ui.KeyEscape)
				case "锁屏":
					a.screenLock.locked.Set(true)
				default:
					if err := tester.Click(action); err != nil {
						t.Fatal(err)
					}
				}
				tester.Frame()
				select {
				case button := <-result:
					if (button == 1) != (action == "删除") {
						t.Fatalf("%s returned %d", action, button)
					}
				default:
					t.Fatalf("%s left operation waiting", action)
				}
				if a.confirmation.Get() != nil || len(result) > 0 {
					t.Fatalf("%s did not resolve exactly once", action)
				}
			}
		})
	}
}

func TestReplaceTargetHost(t *testing.T) {
	for _, width := range []int{390, 1100} {
		a := New(t.Context())
		a.compact.Set(width < 768)
		a.hosts.entries.Set([]localstate.Host{
			{ID: 1, Name: "web-1", Group: "a"}, {ID: 2, Name: "web-2", Group: "b"},
			{ID: 3, Name: "web-3", Group: "b"}, {ID: 4, Name: "web-4", Group: "b"},
		})
		editor := &projectEditor{record: localstate.Project{HostGroup: "b"}, targetDraft: ui.NewSignalFunc([]int64{2, 3}, slices.Equal)}
		tester := ui.NewTester(func() { a.projectTargetForm(editor) }, float32(width), 840)
		tester.Frame()
		// 只能替换同分组主机，且不能把不同分组混绑。
		if err := tester.Click("主机别名 · b"); err != nil {
			t.Fatal(err)
		}
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type("web-4")
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		if !slices.Equal(editor.targetDraft.Get(), []int64{4, 3}) {
			t.Fatalf("unexpected same-group replacement %v", editor.targetDraft.Get())
		}
		editor.targetDraft.Set([]int64{1, 2})
		tester.Frame()
		if !tester.HasText("同一项目环境只能绑定同一分组的主机") {
			t.Fatalf("missing mixed-group warning: %v", tester.Texts())
		}
		preview := a.projectTargetsConfirmation([]int64{1, 2}, []int64{4, 2})
		for _, text := range []string{"web-4", "web-2", "将取消绑定", "web-1"} {
			if !strings.Contains(preview.Detail, text) {
				t.Fatalf("missing %s in %s", text, preview.Detail)
			}
		}
		tester.Close()
	}
}

func TestBatchImageSelection(t *testing.T) {
	for _, width := range []int{390, 1440} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			a.wide.Set(width >= 1100)
			a.containerImages.Set(true)
			host := localstate.Host{Name: "web-1", Address: "203.0.113.10", Port: 22}
			shared := "sha256:" + strings.Repeat("a", 64)
			inventory := &containerInventory{
				instance: "engine", imageProtection: map[string]bool{"docker.io/library/web:v1": true, shared: true}, usedImages: map[string]bool{"used": true},
				images: []dockerImage{
					{ID: shared, Repository: "worker", Tag: "old", Size: "96 MB", CreatedAt: "7 天前"},
					{ID: shared, Repository: "worker", Tag: "previous", Size: "96 MB", CreatedAt: "7 天前"},
					{ID: shared, Repository: "web", Tag: "v1"},
					{ID: "used", Repository: "db", Tag: "live"},
					{ID: "sha256:" + strings.Repeat("b", 64), Repository: "<none>", Tag: "<none>"},
				},
			}
			result := ui.NewSignal(inventory)
			tester := ui.NewTester(func() {
				a.containerInventoryView(func() localstate.Host { return host }, result, func() {}, func() {})
				a.confirmationDialog()
			}, float32(width), 900)
			defer tester.Close()
			tester.Frame()
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatalf("%s: %v, %v", label, err, tester.Texts())
				}
				tester.Frame()
			}
			click("选择镜像 · worker:old")
			click("批量删除（1）")
			if review := a.confirmation.Get(); review == nil || !strings.Contains(review.options.Detail, "worker:old") || strings.Contains(review.options.Detail, "worker:previous") {
				t.Fatal("individual selection must distinguish tags sharing one ID")
			}
			click("取消")
			if !tester.HasText("批量删除（1）") {
				t.Fatal("cancel discarded selection")
			}
			click("全选未使用镜像")
			captureDesktopLayout(t, tester, fmt.Sprintf("image-batch-%d.png", width))
			click("批量删除（2）")
			review := a.confirmation.Get()
			if review == nil || !strings.Contains(review.options.Message, "web-1 · 203.0.113.10:22") || !strings.HasPrefix(review.options.Detail, "worker:old\nworker:previous\n\n") || !strings.Contains(review.options.Detail, "无法再回滚") {
				t.Fatalf("wrong batch selection: %v", tester.Texts())
			}
			tester.Advance(300 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("image-batch-confirm-%d.png", width))
			click("取消")
			click("全选未使用镜像")
			if !tester.HasText("批量删除（0）") {
				t.Fatal("selection was not cleared")
			}
			click("全选未使用镜像")
			refreshed := *inventory
			result.Set(&refreshed)
			tester.Frame()
			if !tester.HasText("批量删除（0）") {
				t.Fatal("new inventory retained stale selection")
			}
		})
	}
}

func TestImageUsageAndCleanup(t *testing.T) {
	for _, width := range []int{390, 1440} {
		a := New(t.Context())
		a.wide.Set(width >= 1100)
		a.containerImages.Set(true)
		inventory := &containerInventory{
			images: []dockerImage{
				{ID: "1", Repository: "web", Tag: "v1"},
				{ID: "2", Repository: "db", Tag: "v2"},
				{ID: "3", Repository: "api", Tag: "v3"},
			},
			imageProtection: map[string]bool{"web:v1": true}, usedImages: map[string]bool{"2": true},
		}
		host := localstate.Host{Name: "web-1", Address: "203.0.113.10", Port: 22}
		result := ui.NewSignal(inventory)
		tester := ui.NewTester(func() {
			a.containerInventoryView(func() localstate.Host { return host }, result, func() {}, func() {})
			a.confirmationDialog()
		}, float32(width), 840)
		tester.Frame()
		for _, label := range []string{"清理悬空镜像", "发布保护中", "容器正在引用", "未使用"} {
			if !tester.HasText(label) {
				t.Fatalf("missing %s: %v", label, tester.Texts())
			}
		}
		click := func(label string) {
			t.Helper()
			if err := tester.Click(label); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
		}
		click("清理悬空镜像")
		if notice := a.feedback.Get(); notice == nil || !strings.Contains(notice.text, "没有可清理") || a.confirmation.Get() != nil {
			t.Fatalf("expected empty cleanup feedback at %d: %v", width, tester.Texts())
		}
		withDangling := *inventory
		withDangling.instance = "engine-1"
		withDangling.images = append(inventory.images, dockerImage{ID: "sha256:" + strings.Repeat("a4e9d631", 8), Repository: "<none>", Tag: "<none>", Size: "120 MB"})
		result.Set(&withDangling)
		a.feedback.Set(nil)
		tester.Frame()
		captureDesktopLayout(t, tester, fmt.Sprintf("images-usage-%d.png", width))
		click("清理悬空镜像")
		review := a.confirmation.Get()
		if review == nil || !tester.HasText("清理悬空镜像？") || !strings.Contains(review.options.Message, "web-1 · 203.0.113.10:22") || !strings.Contains(review.options.Detail, "a4e9d631a4e9") {
			t.Fatalf("missing cleanup preview at %d: %v", width, tester.Texts())
		}
		captureDesktopLayout(t, tester, fmt.Sprintf("images-confirm-%d.png", width))
		click("取消")
		if a.confirmation.Get() != nil || a.containerBusy.Get() || a.containerUpdate.Get() != 0 {
			t.Fatal("cancel must close the preview without starting cleanup")
		}
		tester.Close()
	}
}

func TestSharedImageIDContainerReferenceByTag(t *testing.T) {
	a := New(t.Context())
	a.wide.Set(true)
	a.containerImages.Set(true)
	shared := "sha256:" + strings.Repeat("e", 64)
	inventory := &containerInventory{
		instance:        "engine",
		imageProtection: map[string]bool{},
		usedImages:      map[string]bool{shared: true},
		usedImageRefs:   map[string]map[string]bool{shared: {"docker.io/library/app:live": true}},
		images: []dockerImage{
			{ID: shared, Repository: "app", Tag: "live"},
			{ID: shared, Repository: "app", Tag: "old"},
		},
	}
	host := localstate.Host{Name: "web-1", Address: "203.0.113.10", Port: 22}
	result := ui.NewSignal(inventory)
	tester := ui.NewTester(func() {
		a.containerInventoryView(func() localstate.Host { return host }, result, func() {}, func() {})
		a.confirmationDialog()
	}, 1200, 720)
	defer tester.Close()
	tester.Frame()
	if !tester.HasText("容器正在引用") || !tester.HasText("未使用") {
		t.Fatalf("expected sibling tag to stay unused: %v", tester.Texts())
	}
	if err := tester.Click("选择镜像 · app:old"); err != nil {
		t.Fatalf("failed tag sharing image ID should be selectable: %v", err)
	}
}

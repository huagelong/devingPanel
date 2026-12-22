package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestServiceLogSearchAndHighlightPreserveOriginalText(t *testing.T) {
	const body = "INFO no errors\nERROR 心跳 failed\njava.io.IOException: Closed\nWARN end"
	for _, tc := range []struct{ query, want string }{
		{"", body}, {"  心跳 ", "ERROR 心跳 failed\n"}, {"error", "INFO no errors\nERROR 心跳 failed\n"}, {"IOEXCEPTION", "java.io.IOException: Closed\n"}, {"WARN", "WARN end"}, {"[.*]", ""},
	} {
		if got := filterServiceLog(body, tc.query); got != tc.want {
			t.Errorf("filter %q: %q", tc.query, got)
		}
	}
	spans := serviceLogSpans(body)
	var plain strings.Builder
	for _, span := range spans {
		plain.WriteString(span.Text)
	}
	if plain.String() != body || len(spans) != 7 || spans[1].Text != "ERROR" || spans[4].Text != "IOException" {
		t.Fatalf("incorrect log highlighting: %q (%d spans)", plain.String(), len(spans))
	}
}

func TestServiceLogPanelControls(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			h := localstate.Host{ID: 1, Name: "qa", Address: "example.invalid", Port: 22}
			a.hosts.entries.Set([]localstate.Host{h})
			a.dataStatus.Set("ready")
			a.openHostDetail(h.ID)
			a.hosts.serviceLog.Set(&serviceLogTarget{host: h, unit: "admin.service", body: "INFO start\nERROR Heartbeat\nINFO done\n"})
			tester := ui.NewTester(a.View, float32(width), 790)
			defer tester.Close()
			tester.Advance(300 * time.Millisecond)
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Advance(160 * time.Millisecond)
			}
			before, ok := tester.Find("展开日志")
			if !ok || before.Y < 250 || !tester.Checked("自动跟随") {
				t.Fatalf("not docked or not following: %v", before)
			}
			click("搜索日志")
			tester.Type("heart")
			tester.Frame()
			if tester.Checked("自动跟随") || !tester.HasText("匹配 1 行") || tester.HasText("INFO start") || !tester.HasText("Heartbeat") {
				t.Fatalf("search: %v", tester.Texts())
			}
			click("展开日志")
			after, ok := tester.Find("停靠到底部")
			if !ok || after.Y >= before.Y || !tester.HasText("匹配 1 行") {
				t.Fatalf("expand: %v -> %v", before, after)
			}
			click("停靠到底部")
			click("搜索日志")
			tester.Type("missing")
			tester.Frame()
			if !tester.HasText("没有匹配的日志") {
				t.Fatal("missing empty filter state")
			}
			click("清除搜索")
			if !tester.HasText("INFO start") || tester.Checked("自动跟随") {
				t.Fatal("search reset should stay paused")
			}
			a.hosts.serviceLog.Set(&serviceLogTarget{host: h, unit: "job.service", failed: true})
			tester.Advance(300 * time.Millisecond)
			if tester.HasText("Heartbeat") || !tester.HasText("读取失败") || tester.Checked("自动跟随") {
				t.Fatal("failed service should not show old logs or poll")
			}
			click("关闭日志")
			if a.hosts.serviceLog.Get() != nil || tester.HasText("读取失败") {
				t.Fatal("logs still open")
			}
		})
	}
}

func TestServiceLogScrollUpPausesFollow(t *testing.T) {
	a := New(t.Context())
	target := &serviceLogTarget{unit: "api.service", body: strings.Repeat("INFO ready\n", 100)}
	a.hosts.serviceLog.Set(target)
	tester := ui.NewTester(func() { a.serviceLogPanel(target) }, 900, 760)
	defer tester.Close()
	tester.Advance(300 * time.Millisecond)
	tester.Frame()
	if !tester.Checked("自动跟随") {
		t.Fatal("expected automatic follow on open")
	}
	title, ok := tester.Find("展开日志")
	if !ok {
		t.Fatal("log panel did not open")
	}
	tester.Scroll(ui.Point{X: 200, Y: title.Y + 170}, 0, -180)
	tester.Frame()
	if tester.Checked("自动跟随") || !tester.HasText("已暂停跟随") {
		t.Fatal("scrolling up should pause automatic updates")
	}
}

func TestServiceLogPanelPermissionDenied(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			h := localstate.Host{ID: 1, Name: "qa", Address: "example.invalid", Port: 22}
			a.hosts.entries.Set([]localstate.Host{h})
			a.dataStatus.Set("ready")
			a.openHostDetail(h.ID)
			a.hosts.serviceLog.Set(&serviceLogTarget{host: h, unit: "admin.service", failed: true, denied: true})
			tester := ui.NewTester(a.View, float32(width), 790)
			defer tester.Close()
			tester.Advance(300 * time.Millisecond)
			if tester.HasText("该服务暂无日志") {
				t.Fatalf("permission denied should not show empty logs message: %v", tester.Texts())
			}
			if !tester.HasText("当前 SSH 账号无权读取系统日志") || !tester.HasText("无权读取系统日志") {
				t.Fatalf("missing permission denied guidance: %v", tester.Texts())
			}
			if tester.Checked("自动跟随") {
				t.Fatal("follow should be unchecked when permission denied")
			}
			followInfo, ok := tester.AccessNamed("自动跟随")
			if !ok || !followInfo.Disabled {
				t.Fatalf("expected follow checkbox disabled, ok=%v info=%+v", ok, followInfo)
			}
			refreshInfo, ok := tester.AccessNamed("刷新日志")
			if !ok || refreshInfo.Disabled {
				t.Fatalf("expected refresh button enabled, ok=%v info=%+v", ok, refreshInfo)
			}
			if err := tester.Click("关闭日志"); err != nil {
				t.Fatal(err)
			}
			tester.Advance(160 * time.Millisecond)
			if a.hosts.serviceLog.Get() != nil || tester.HasText("无权读取系统日志") {
				t.Fatal("logs still open after close")
			}
		})
	}
}

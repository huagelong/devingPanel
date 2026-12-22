package desktop

import (
	"errors"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestServiceActionLoadingOnlyOnClickedButton(t *testing.T) {
	for _, tc := range []struct{ label, action, working string }{
		{"启动", "start", "启动中"},
		{"停止", "stop", "停止中"},
		{"重启", "restart", "重启中"},
		{"日志", "logs", "正在读取日志"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			a := New(t.Context())
			running := ui.NewSignal(serviceOperation{})
			calls := 0
			tester := ui.NewTester(func() {
				for _, name := range []string{"admin.service", "job.service"} {
					ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
						a.serviceActions(serviceRow{name, "deactivating"}, running, func(unit, action, label string) {
							calls++
							a.containerBusy.Set(true)
							running.Set(serviceOperation{unit, action})
						})
					})
				}
			}, 390, 240)
			defer tester.Close()
			before, ok := tester.Find(tc.label)
			if !ok {
				t.Fatal("missing service action")
			}
			tester.ClickAt(before.Center())
			tester.Advance(80 * time.Millisecond)
			if running.Get() != (serviceOperation{"admin.service", tc.action}) || tester.HasExactText(tc.working) {
				t.Fatal("wrong target or spinner appeared before the delay")
			}
			tester.Advance(200 * time.Millisecond)
			if during, ok := tester.Find(tc.working); !ok || during != before {
				t.Fatalf("missing or shifted busy button: %v -> %v", before, during)
			}
			working, idle := 0, 0
			for _, node := range tester.Access().Nodes {
				if node.Role == ui.RoleButton {
					switch node.Label {
					case tc.working:
						working++
					case tc.label:
						idle++
					}
				}
			}
			if working != 1 || idle != 1 {
				t.Fatalf("expected only the clicked service to be busy, working=%d idle=%d", working, idle)
			}
			tester.ClickAt(before.Center())
			if calls != 1 {
				t.Fatal("repeated click submitted another operation")
			}
			running.Set(serviceOperation{})
			a.containerBusy.Set(false)
			tester.Frame()
			if after, ok := tester.Find(tc.label); !ok || after != before || tester.HasExactText(tc.working) {
				t.Fatal("button did not reset")
			}
			tester.ClickAt(before.Center())
			if calls != 2 {
				t.Fatal("button still disabled after completion")
			}
		})
	}
}

func TestClassifyServiceLogError(t *testing.T) {
	exitErr := errors.New("exit status 1")
	t.Run("insufficient permissions with error", func(t *testing.T) {
		got := classifyServiceLogError(exitErr, "No journal files were opened due to insufficient permissions.\n")
		if !errors.Is(got, errServiceLogDenied) {
			t.Fatalf("expected errServiceLogDenied, got %v", got)
		}
	})
	t.Run("hint without error", func(t *testing.T) {
		got := classifyServiceLogError(nil, "Hint: You are currently not seeing messages from other users and the system.")
		if !errors.Is(got, errServiceLogDenied) {
			t.Fatalf("expected errServiceLogDenied, got %v", got)
		}
	})
	t.Run("empty stderr nil error", func(t *testing.T) {
		if got := classifyServiceLogError(nil, ""); got != nil {
			t.Fatalf("expected nil, got %v", got)
		}
	})
	t.Run("generic error passthrough", func(t *testing.T) {
		other := errors.New("journal corrupted")
		got := classifyServiceLogError(other, "Failed to read journal")
		if got != other || errors.Is(got, errServiceLogDenied) {
			t.Fatalf("expected passthrough %v, got %v", other, got)
		}
	})
}

func TestClassifyServiceControlError(t *testing.T) {
	exitErr := errors.New("exit status 4")
	for _, tc := range []struct {
		name   string
		err    error
		stderr string
		denied bool
	}{
		{"access denied", exitErr, "Failed to start admin.service: Access denied", true},
		{"interactive auth required", exitErr, "Failed to restart admin.service: Interactive authentication required.", true},
		{"permission denied", exitErr, "Permission denied", true},
		{"generic failure", errors.New("exit status 1"), "Job for admin.service failed because the control process exited with error code.", false},
		{"nil error", nil, "Access denied", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyServiceControlError(tc.err, tc.stderr)
			if tc.err == nil {
				if got != nil {
					t.Fatalf("expected nil, got %v", got)
				}
				return
			}
			if errors.Is(got, errServicePermissionDenied) != tc.denied {
				t.Fatalf("denied=%v, got err=%v", tc.denied, got)
			}
			if !tc.denied && got != tc.err {
				t.Fatalf("expected passthrough %v, got %v", tc.err, got)
			}
		})
	}
}

func TestServiceErrorMessages(t *testing.T) {
	a := New(t.Context())
	for _, tc := range []struct {
		english bool
		name    string
		fn      func(string, error) string
		err     error
		want    string
	}{
		{false, "ctrl denied zh", a.serviceControlErrorMessage, errServicePermissionDenied, "无权控制系统服务"},
		{true, "ctrl denied en", a.serviceControlErrorMessage, errServicePermissionDenied, "cannot control system services"},
		{false, "ctrl ssh zh", a.serviceControlErrorMessage, errServiceSSH, "SSH 连接失败"},
		{true, "ctrl ssh en", a.serviceControlErrorMessage, errServiceSSH, "SSH connection failed"},
		{false, "ctrl generic zh", a.serviceControlErrorMessage, errors.New("boom"), "操作失败"},
		{true, "ctrl generic en", a.serviceControlErrorMessage, errors.New("boom"), "Operation failed"},
		{false, "log denied zh", a.serviceLogErrorMessage, errServiceLogDenied, "systemd-journal / adm"},
		{true, "log denied en", a.serviceLogErrorMessage, errServiceLogDenied, "systemd-journal or adm"},
		{false, "log ssh zh", a.serviceLogErrorMessage, errServiceSSH, "SSH 连接失败"},
		{true, "log ssh en", a.serviceLogErrorMessage, errServiceSSH, "SSH connection failed"},
		{false, "log generic zh", a.serviceLogErrorMessage, errors.New("boom"), "无法读取日志"},
		{true, "log generic en", a.serviceLogErrorMessage, errors.New("boom"), "Could not read logs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.english.Set(tc.english)
			got := tc.fn("admin.service", tc.err)
			if !strings.HasPrefix(got, "admin.service · ") || !strings.Contains(got, tc.want) {
				t.Fatalf("unexpected message: %q (want substring %q)", got, tc.want)
			}
		})
	}
}

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestScreenLockTimeout(t *testing.T) {
	now := time.Now()
	started := now.Add(-5 * time.Minute)
	for _, test := range []struct {
		name             string
		minutes          int
		started, blurred time.Time
		idle             time.Duration
		want             bool
	}{
		{"disabled", 0, started, started, 5 * time.Minute, false},
		{"recently unlocked", 1, now, time.Time{}, 5 * time.Minute, false},
		{"recent activity", 5, started, time.Time{}, 4 * time.Minute, false},
		{"idle at the limit", 5, started, time.Time{}, 5 * time.Minute, true},
		{"window left in background", 5, started, started, 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := screenLockExpired(test.minutes, now, test.started, test.blurred, test.idle); got != test.want {
				t.Fatalf("expired = %t, want %t", got, test.want)
			}
		})
	}
}

func TestScreenLockReplacesWorkspace(t *testing.T) {
	for _, width := range []float32{1440, 390} {
		a := New(context.Background())
		a.page.Set(settings)
		a.compact.Set(width < 768)
		a.dataStatus.Set("ready")
		a.docker.Set(dockerStatus{version: "test"})
		a.screenLock.config.Set(localstate.ScreenLock{Minutes: 5})
		tester := ui.NewTester(a.View, width, 850)
		a.settingsSection.Set(settingsSecurity)
		tester.Frame()
		if _, ok := tester.Find("本机锁屏"); !ok {
			t.Fatalf("security page is missing at width %.0f", width)
		}
		captureDesktopLayout(t, tester, "security-"+strconv.Itoa(int(width))+".png")
		if err := tester.Click("修改锁屏密码"); err != nil {
			t.Fatal(err)
		}
		if _, ok := tester.Find("当前锁屏密码"); !ok {
			t.Fatal("changing the password must ask for the current password")
		}
		tester.Key(0, ui.KeyEscape)
		form := newHostForm(localstate.Host{})
		form.password.Set("fixture-host-password")
		a.hosts.form.Set(form)
		a.lockScreen()
		tester.Frame()
		if form.password.Get() != "" || a.hosts.form.Get() != nil {
			t.Fatal("locking did not discard host credentials")
		}
		if _, ok := tester.Find("已锁定"); !ok {
			t.Fatal("lock screen is missing")
		}
		captureDesktopLayout(t, tester, "locked-"+strconv.Itoa(int(width))+".png")
		tester.Key(0, ui.KeyEscape)
		if _, ok := tester.Find("本机锁屏"); ok || !a.screenLock.locked.Get() {
			t.Fatal("Escape exposed the workspace")
		}
		tester.Close()
	}
}

func TestScreenLockStartupRecovery(t *testing.T) {
	a := New(context.Background())
	a.setScreenLock(localstate.ScreenLock{}, errors.New("fixture read error"))
	if !a.screenLock.unavailable.Get() {
		t.Fatal("a read error must hide the workspace")
	}
	a.setScreenLock(localstate.ScreenLock{}, nil)
	if a.screenLock.unavailable.Get() || a.screenLock.locked.Get() {
		t.Fatal("reading a disabled lock must clear the startup error")
	}
	a.setScreenLock(localstate.ScreenLock{Minutes: 5}, nil)
	if !a.screenLock.locked.Get() {
		t.Fatal("startup must lock a configured workspace")
	}
}

func TestScreenLockAuditMetadata(t *testing.T) {
	directory := t.TempDir()
	if err := appendScreenLockAudit(directory, "unlock", false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(directory, "audit", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var event map[string]string
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if len(event) != 6 || event["result"] != "failure" || event["subject"] != "screen-lock" ||
		strings.Contains(string(raw), `"password":`) {
		t.Fatalf("unexpected audit event fields: %v", event)
	}
}

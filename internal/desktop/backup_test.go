package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestBackupSettingsPasswordFlow(t *testing.T) {
	for _, width := range []int{1440, 390} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			a := New(t.Context())
			a.page.Set(settings)
			a.settingsSection.Set(settingsBackup)
			a.compact.Set(width < 768)
			a.dataStatus.Set("ready")
			a.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(a.View, float32(width), 850)
			defer tester.Close()
			if _, ok := tester.Find("本地配置备份"); !ok {
				t.Fatal("backup category did not open")
			}
			captureDesktopLayout(t, tester, "backup-"+strconv.Itoa(width)+".png")
			if err := tester.Click("设置加密密码"); err != nil {
				t.Fatal(err)
			}
			passphrase := strconv.FormatInt(9876543210, 10)
			typeField := func(label, value string) {
				t.Helper()
				fieldLabel, ok := tester.Find(label)
				if !ok {
					t.Fatalf("missing label: %s", label)
				}
				tester.ClickAt(ui.Point{X: fieldLabel.X + 10, Y: fieldLabel.Y + fieldLabel.H + 14})
				tester.Type(value)
			}
			typeField("加密密码", passphrase)
			typeField("确认密码", "unmatched-confirmation")
			if err := tester.Click("保存加密密码"); err != nil {
				t.Fatal(err)
			}
			if a.backupPassword.Get() != "" {
				t.Fatal("mismatched password was accepted")
			}
			tester.Advance(300 * time.Millisecond)
			if !tester.HasText(a.backupMessage("password-length")) {
				t.Fatal("missing password validation message")
			}
			captureDesktopLayout(t, tester, "backup-error-"+strconv.Itoa(width)+".png")
			tester.Key(0, ui.KeyEscape)
			if err := tester.Click("设置加密密码"); err != nil {
				t.Fatal(err)
			}
			typeField("加密密码", passphrase)
			typeField("确认密码", passphrase)
			if err := tester.Click("保存加密密码"); err != nil || a.backupPassword.Get() != passphrase {
				t.Fatalf("session password did not save: %v", err)
			}
			if err := tester.Click("清除密码"); err != nil || a.backupPassword.Get() != "" {
				t.Fatalf("session password did not clear: %v", err)
			}
		})
	}
}

func TestBackupExportNeverOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.json")
	if err := writeNewBackup(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := writeNewBackup(path, []byte("second")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrite was accepted: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "first" {
		t.Fatalf("original file changed: %q %v", got, err)
	}
}

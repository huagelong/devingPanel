package localstate

import (
	"errors"
	"strings"
	"testing"
)

func TestScreenLockLifecycle(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	empty, err := store.ScreenLock(ctx)
	if err != nil || empty.Minutes != 0 {
		t.Fatalf("new database must start without a lock: %v", err)
	}
	if _, err = store.UpdateScreenLock(ctx, empty, "", "short", 5); !errors.Is(err, ErrLockNewPassword) {
		t.Fatalf("short password accepted: %v", err)
	}
	if _, err = store.UpdateScreenLock(ctx, empty, "", "fixture-password", 1441); !errors.Is(err, ErrLockInterval) {
		t.Fatalf("invalid interval accepted: %v", err)
	}
	enabled, err := store.UpdateScreenLock(ctx, empty, "", "fixture-password", 5)
	if err != nil || enabled.Minutes != 5 {
		t.Fatalf("enable failed: %v", err)
	}
	rows, err := store.db.Query(ctx, "SELECT value FROM settings WHERE key = 'screen_lock'")
	if err != nil || len(rows.Values) != 1 || strings.Contains(rows.Values[0][0].(string), "fixture-password") {
		t.Fatalf("invalid persisted lock record: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.ScreenLock(ctx)
	if err != nil || loaded != enabled || !loaded.Matches("fixture-password") || loaded.Matches("incorrect-password") {
		t.Fatalf("lock password did not survive reopen correctly: %v", err)
	}
	if _, err = store.UpdateScreenLock(ctx, loaded, "incorrect-password", "", 0); !errors.Is(err, ErrLockPassword) {
		t.Fatalf("could disable without the current password: %v", err)
	}
	changed, err := store.UpdateScreenLock(ctx, loaded, "fixture-password", "replacement-password", 15)
	if err != nil || changed.Salt == enabled.Salt || changed.Matches("fixture-password") || !changed.Matches("replacement-password") {
		t.Fatalf("password change failed: %v", err)
	}
	if _, err = store.UpdateScreenLock(ctx, loaded, "fixture-password", "", 0); !errors.Is(err, ErrLockChanged) {
		t.Fatalf("stale lock update accepted: %v", err)
	}
	intervalChanged, err := store.UpdateScreenLock(ctx, changed, "replacement-password", "", 1)
	if err != nil || intervalChanged.Minutes != 1 || intervalChanged.Verifier != changed.Verifier {
		t.Fatalf("interval change altered the password: %v", err)
	}
	if _, err = store.UpdateScreenLock(ctx, intervalChanged, "replacement-password", "", 0); err != nil {
		t.Fatal(err)
	}
	if disabled, err := store.ScreenLock(ctx); err != nil || disabled != empty {
		t.Fatalf("lock was not removed: %v", err)
	}
}

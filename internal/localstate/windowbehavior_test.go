package localstate

import (
	"testing"
)

func TestWindowBehaviorDefaultsAndRoundTrip(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	got := store.WindowBehavior(ctx)
	want := WindowBehavior{BossKey: DefaultBossKey}
	if got != want {
		t.Fatalf("default WindowBehavior = %+v, want %+v", got, want)
	}

	custom := WindowBehavior{
		MinimizeToTray:    true,
		BossKeyEnabled:    true,
		BossKey:           "Ctrl+Shift+H",
		BossKeyLockScreen: true,
	}
	if err := store.SaveWindowBehavior(ctx, custom); err != nil {
		t.Fatal(err)
	}
	if got = store.WindowBehavior(ctx); got != custom {
		t.Fatalf("round-trip WindowBehavior = %+v, want %+v", got, custom)
	}

	// Explicitly cleared BossKey must stay empty instead of reverting to default.
	cleared := WindowBehavior{
		MinimizeToTray: true,
		BossKeyEnabled: false,
		BossKey:        "   ",
	}
	if err := store.SaveWindowBehavior(ctx, cleared); err != nil {
		t.Fatal(err)
	}
	got = store.WindowBehavior(ctx)
	if got.BossKey != "" || !got.MinimizeToTray || got.BossKeyEnabled {
		t.Fatalf("cleared WindowBehavior = %+v, want empty BossKey", got)
	}

	// Corrupt JSON falls back to defaults.
	if _, err := store.db.Execute(ctx, `UPDATE settings SET value=? WHERE key=?`, "{not-json", windowBehaviorKey); err != nil {
		t.Fatal(err)
	}
	if got = store.WindowBehavior(ctx); got != want {
		t.Fatalf("corrupt JSON fallback = %+v, want %+v", got, want)
	}
}

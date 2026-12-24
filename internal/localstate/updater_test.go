package localstate

import (
	"context"
	"testing"
)

func TestUpdaterSettingsDefaultsAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	got := store.UpdaterSettings(ctx)
	if got.Source != UpdateSourceMirror || !got.AutoCheck || got.SkippedVersion != "" || got.LastCheckedMS != 0 {
		t.Fatalf("unexpected defaults: %+v", got)
	}

	want := UpdaterSettings{
		Source:         UpdateSourceGitHub,
		AutoCheck:      false,
		SkippedVersion: "0.3.0",
		LastCheckedMS:  1735020000123,
	}
	if err := store.SaveUpdaterSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	got = store.UpdaterSettings(ctx)
	if got != want {
		t.Fatalf("round-trip mismatch: got %+v want %+v", got, want)
	}
}

func TestUpdaterSettingsNormalizesUnknownSourceAndCorruptJSON(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.SaveUpdaterSettings(ctx, UpdaterSettings{
		Source:    "unexpected-mirror",
		AutoCheck: false,
	}); err != nil {
		t.Fatal(err)
	}
	got := store.UpdaterSettings(ctx)
	if got.Source != UpdateSourceMirror || got.AutoCheck {
		t.Fatalf("unexpected normalized prefs: %+v", got)
	}

	if _, err := store.db.Execute(ctx, `UPDATE settings SET value='{bad-json' WHERE key='desktop-updater'`); err != nil {
		t.Fatal(err)
	}
	got = store.UpdaterSettings(ctx)
	if got != defaultUpdaterSettings() {
		t.Fatalf("expected defaults for corrupt JSON, got %+v", got)
	}
}

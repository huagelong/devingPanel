package localstate

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/huagelong/devingPanel/internal/hostcheck"
)

func TestBackupRoundTripAndRestoreGuard(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = store.CreateHostGroup(ctx, "Test")
	check(err)
	host, err := store.AddHost(ctx, Host{Endpoint: hostcheck.Endpoint{Address: "192.0.2.30", Port: 22, User: "root"},
		Name: "fixture", Group: "Test", Auth: "password", CredentialRef: "fixture-secret-reference", Fingerprint: "fixture-fingerprint"})
	check(err)
	project, err := store.ImportProject(ctx, t.TempDir())
	check(err)
	check(store.SaveProjectTargets(ctx, project.ID, []int64{host.ID}))
	check(store.SaveEnvironmentVariable(ctx, project.ID, EnvironmentVariable{Name: "TOKEN", Value: "fixture-secret-value"}))
	check(store.SetHostCollectionSeconds(ctx, 17))
	check(store.SetThemeMode(ctx, "dark"))
	check(store.SetLanguage(ctx, "en"))
	check(store.SaveRetentionPolicy(ctx, 7, CleanupSchedule{Enabled: true}))
	backup, err := store.BackupSnapshot(ctx)
	check(err)
	if len(backup.Hosts) != 1 || len(backup.Projects) != 1 || !reflect.DeepEqual(backup.Projects[0].Environment, []string{"TOKEN"}) ||
		backup.Keep != 7 || backup.CollectionSeconds != 17 || !backup.AutoCleanup || backup.Theme != "dark" {
		t.Fatalf("unexpected backup contents: %+v", backup)
	}
	data, err := EncryptBackup(backup, "fixture-backup-passphrase")
	check(err)
	if bytes.Contains(data, []byte("fixture")) || bytes.Contains(data, []byte("TOKEN")) {
		t.Fatal("encrypted file exposed its contents")
	}
	envelope, err := ParseBackup(data)
	check(err)
	if _, err := envelope.Decrypt("incorrect-password"); !errors.Is(err, ErrBackupPassword) {
		t.Fatalf("incorrect password was accepted: %v", err)
	}
	tampered := envelope
	tampered.CreatedAt = tampered.CreatedAt.Add(time.Minute)
	if _, err := tampered.Decrypt("fixture-backup-passphrase"); !errors.Is(err, ErrBackupPassword) {
		t.Fatalf("tampered metadata was accepted: %v", err)
	}
	decoded, err := envelope.Decrypt("fixture-backup-passphrase")
	check(err)
	if !reflect.DeepEqual(decoded, backup) {
		t.Fatalf("round trip changed data")
	}
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: project.ID, HostID: host.ID, Result: "running"})
	check(err)
	if err := store.RestoreBackup(ctx, decoded); !errors.Is(err, ErrRestoreBusy) {
		t.Fatalf("restore should be blocked by the active task: %v", err)
	}
	before, err := store.Hosts(ctx)
	check(err)
	if len(before) != 1 || before[0].CredentialRef == "" {
		t.Fatal("blocked restore changed the current hosts")
	}
	task.Result = "failed"
	check(store.UpdateReleaseTask(ctx, &task))
	newSettings := decoded
	newSettings.Projects[0].BuildArgs = []string{"VERSION"}
	newSettings.Keep = 9
	newSettings.CollectionSeconds = 30
	newSettings.Theme = "light"
	check(store.RestoreBackup(ctx, newSettings))
	after, err := store.Hosts(ctx)
	check(err)
	if len(after) != 1 || after[0].CredentialRef != "" || after[0].Fingerprint != "" {
		t.Fatalf("restore must clear trust and credentials")
	}
	history, err := store.LoadReleaseTasks(ctx)
	check(err)
	if len(history) != 0 {
		t.Fatal("restore retained obsolete release history")
	}
	review, err := store.ProjectNeedsReview(ctx, project.ID)
	check(err)
	if !review {
		t.Fatal("restored project was not flagged for review")
	}
	refs, err := store.HostCredentialsToRemove(ctx)
	check(err)
	if !reflect.DeepEqual(refs, []string{"fixture-secret-reference"}) {
		t.Fatalf("old credential wasn't queued for removal: %v", refs)
	}
	snapshot, err := store.BackupSnapshot(ctx)
	check(err)
	keys, err := store.ProjectReviewKeys(ctx, project.ID)
	check(err)
	statuses, err := store.ProjectStatuses(ctx)
	check(err)
	if !statuses[project.ID].NeedsReview || statuses[project.ID].Targets != 1 || !reflect.DeepEqual(keys.Environment, []string{"TOKEN"}) || !reflect.DeepEqual(keys.BuildArgs, []string{"VERSION"}) || !reflect.DeepEqual(snapshot.Projects, newSettings.Projects) {
		t.Fatal("lost restored keys or review state")
	}
	language, err := store.Language(ctx)
	check(err)
	if snapshot.Keep != 9 || snapshot.CollectionSeconds != 30 || snapshot.Theme != "light" || language != "en" {
		t.Fatalf("unexpected restored settings: %+v, %s", snapshot, language)
	}
	if err := store.ConfirmRestoredProject(ctx, project.ID); err == nil {
		t.Fatal("project review accepted without a verified host")
	}
	verified := after[0]
	verified.Fingerprint = "verified-test-host"
	check(store.UpdateHost(ctx, after[0], verified))
	check(store.ConfirmRestoredProject(ctx, project.ID))
	keys, err = store.ProjectReviewKeys(ctx, project.ID)
	check(err)
	if len(keys.Environment)+len(keys.BuildArgs) != 0 {
		t.Fatal("review keys retained after confirmation")
	}
	review, err = store.ProjectNeedsReview(ctx, project.ID)
	check(err)
	if review {
		t.Fatal("confirmed project still needs review")
	}
}

func TestBackupRejectsUnsupportedFiles(t *testing.T) {
	for _, raw := range []string{`{"version":1}`, `{"format":"devingpanel-desktop-config","password":"fixture"}`, `{}{}`} {
		if _, err := ParseBackup([]byte(raw)); !errors.Is(err, ErrBackupInvalid) {
			t.Fatalf("invalid backup was accepted: %v", err)
		}
	}
}

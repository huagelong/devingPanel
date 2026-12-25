package localstate

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/huagelong/devingPanel/internal/hostcheck"
)

func TestScopedBackupAndRelocation(t *testing.T) {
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
	host, err := store.AddHost(ctx, Host{Name: "fixture", Endpoint: hostcheck.Endpoint{Address: "192.0.2.3", Port: 22, User: "root"}, Auth: "password"})
	check(err)
	project, err := store.ImportProject(ctx, t.TempDir())
	check(err)
	check(store.SaveProjectTargets(ctx, project.ID, []int64{host.ID}))
	check(store.SaveEnvironmentVariable(ctx, project.ID, EnvironmentVariable{HostID: host.ID, Name: "PORT", Value: "8080"}))
	other, err := store.ImportProject(ctx, t.TempDir())
	check(err)
	if _, err := store.RelocateProject(ctx, project, other.Directory); err == nil {
		t.Fatal("duplicate path accepted")
	}
	relinked, err := store.RelocateProject(ctx, project, t.TempDir())
	check(err)
	if relinked.ID != project.ID {
		t.Fatal("relink replaced project identity")
	}
	if _, err := store.RelocateProject(ctx, project, t.TempDir()); err == nil {
		t.Fatal("stale relink accepted")
	}
	backup, err := store.BackupSnapshot(ctx)
	check(err)
	entry := &backup.Projects[0]
	if entry.Directory != relinked.Directory || !reflect.DeepEqual(entry.Scopes, []BackupKeyScope{{HostID: host.ID, Name: "PORT"}}) {
		t.Fatalf("wrong scope or folder: %+v", entry)
	}
	entry.BuildArgs = []string{"PORT"}
	entry.Scopes = append(entry.Scopes, BackupKeyScope{Service: "web", Name: "PORT"})
	backup.Projects[1].Scopes = nil
	backup.Projects[1].Environment = []string{"LEGACY"}
	check(store.RestoreBackup(ctx, backup))
	keys, err := store.ProjectReviewKeys(ctx, project.ID)
	check(err)
	if !reflect.DeepEqual(keys.Scopes, entry.Scopes) {
		t.Fatalf("review lost scopes: %+v", keys)
	}
	second, err := store.BackupSnapshot(ctx)
	check(err)
	if len(second.Projects[0].Scopes) != 2 || len(second.Projects[1].Scopes) != 0 || !reflect.DeepEqual(second.Projects[1].Environment, []string{"LEGACY"}) {
		t.Fatalf("wrong rebackup: %+v", second.Projects)
	}
}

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

func TestBackupMultiConfigAndLegacyOmittedConfigFile(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	dir := t.TempDir()
	_, err = store.CreateHostGroup(ctx, "生产环境")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetHostGroupEnvCode(ctx, "生产环境", "prod"); err != nil {
		t.Fatal(err)
	}
	p1, err := store.ImportProjectEnv(ctx, dir, "", "devingpanel.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p2, err := store.ImportProjectEnv(ctx, dir, "生产环境", ".devingpanel/prod/devingpanel.docker.yaml")
	if err != nil {
		t.Fatal(err)
	}
	backup, err := store.BackupSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(backup.Projects) != 2 || backup.Projects[0].ConfigFile != "devingpanel.yaml" || backup.Projects[1].HostGroup != "生产环境" || backup.GroupEnvCodes["生产环境"] != "prod" {
		t.Fatalf("unexpected backup projects: %+v, codes=%+v", backup.Projects, backup.GroupEnvCodes)
	}
	if err := store.RestoreBackup(ctx, backup); err != nil {
		t.Fatalf("restore multi-config backup failed: %v", err)
	}
	restored, err := store.Projects(ctx)
	if err != nil || len(restored) != 2 || restored[0].ID != p1.ID || restored[1].ID != p2.ID || restored[1].HostGroup != "生产环境" || restored[1].ConfigFile != ".devingpanel/prod/devingpanel.docker.yaml" {
		t.Fatalf("unexpected restored projects: %+v, %v", restored, err)
	}
	codes, err := store.HostGroupEnvCodes(ctx)
	if err != nil || codes["生产环境"] != "prod" {
		t.Fatalf("env code lost after restore: %+v, %v", codes, err)
	}
	// 旧备份缺少 configFile 字段时应默认还原为 devingpanel.yaml。
	legacy := BackupConfig{
		Version:           1,
		Hosts:             []BackupHost{},
		Groups:            []string{},
		Projects:          []BackupProject{{ID: 1, Directory: dir, Targets: []int64{}, Environment: []string{}, BuildArgs: []string{}}},
		Keep:              3,
		CollectionSeconds: 60,
		Theme:             "system",
	}
	if err := store.RestoreBackup(ctx, legacy); err != nil {
		t.Fatalf("restore legacy backup failed: %v", err)
	}
	legacyProjects, err := store.Projects(ctx)
	if err != nil || len(legacyProjects) != 1 || legacyProjects[0].ManifestFile() != "devingpanel.yaml" {
		t.Fatalf("legacy configFile default failed: %+v, %v", legacyProjects, err)
	}
}

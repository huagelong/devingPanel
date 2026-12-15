package desktop

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestDockerInstallRejectsUnverifiedSource(t *testing.T) {
	if os.Getenv("PANEL_DOCKER_TEST") != "1" {
		t.Skip("requires a local Docker engine and debian:13-slim")
	}
	setup := `mkdir -p /run/systemd/system /tmp/tools
export PATH=/tmp/tools:$PATH
for tool in curl gpg systemctl apt-get; do
  printf '#!/bin/sh\necho %s\n' "$tool" > "/tmp/tools/$tool"
  chmod +x "/tmp/tools/$tool"
done
printf '#!/bin/sh\necho "fpr:::::::::invalid:"\n' > /tmp/tools/gpg
`
	command := exec.CommandContext(t.Context(), "docker", "run", "--rm", "--network=none", "--read-only", "--tmpfs=/tmp:exec", "--tmpfs=/run", "debian:13-slim", "sh", "-c", setup+installDocker, "install", "https://example.invalid", "example.invalid")
	output, err := command.CombinedOutput()
	if err == nil || command.ProcessState == nil || command.ProcessState.ExitCode() != 46 || strings.TrimSpace(string(output)) != "curl" {
		t.Fatalf("expected rejection after key retrieval and before apt: %v, %s", err, output)
	}
}

func TestCloseWithVariableDraftRequiresExplicitDiscard(t *testing.T) {
	app := New(t.Context())
	editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir()}, projectconfig.Manifest{Name: "web"}, nil, nil)
	app.projects.editor.Set(editor)
	editor.environment.name.Set("PORT")
	app.handleClose(&mygo.CloseEvent{})
	pending := app.confirmation.Peek()
	if pending == nil || len(pending.options.Buttons) != 2 || pending.options.Buttons[1] != "放弃并退出" {
		t.Fatal("missing explicit discard choice")
	}
	pending.resolve(0)
	if editor.environment.name.Peek() != "PORT" || app.page.Peek() != projects {
		t.Fatal("cancel did not preserve the draft")
	}
}

func TestEnvironmentDeleteConfirmsScopeAndCancelKeepsValue(t *testing.T) {
	app := New(t.Context())
	editor := makeProjectEditor(localstate.Project{ID: 1}, projectconfig.Manifest{}, nil, nil)
	app.projects.editor.Set(editor)
	editor.environment.records.Set([]localstate.EnvironmentVariable{{Name: "PORT", Value: "8080"}})
	tester := ui.NewTester(func() { app.projectEnvironmentForm(editor); app.confirmationDialog() }, 390, 800)
	defer tester.Close()
	if err := tester.Click("删除"); err != nil {
		t.Fatal(err)
	}
	pending := app.confirmation.Peek()
	if pending == nil || pending.options.Message != "PORT\n项目通用" || strings.Contains(pending.options.Detail, "同名") {
		t.Fatal("incorrect deletion context")
	}
	if err := tester.Click("取消"); err != nil || app.confirmation.Peek() != nil || editor.environment.records.Peek()[0].Value != "8080" {
		t.Fatalf("cancel failed: %v", err)
	}
}

func TestReviewExcludesUnboundVariables(t *testing.T) {
	editor := makeProjectEditor(localstate.Project{ID: 1}, projectconfig.Manifest{}, nil, []int64{3})
	editor.reviewKeys = localstate.BackupProject{Environment: []string{"PORT", "BASE"}, BuildArgs: []string{"VERSION"}}
	editor.environment.records.Set([]localstate.EnvironmentVariable{{HostID: 2, Name: "PORT"}, {Name: "BASE"}})
	variables, arguments := editor.missingReviewKeys()
	if strings.Join(variables, ",") != "PORT" || strings.Join(arguments, ",") != "VERSION" {
		t.Fatal(variables, arguments)
	}
	editor.targets.Set([]int64{2})
	editor.manifest.Builds = []projectconfig.Build{{Args: map[string]string{"VERSION": "1"}}}
	if variables, arguments = editor.missingReviewKeys(); len(variables)+len(arguments) != 0 {
		t.Fatal("saved keys still missing")
	}
}

func TestHostHistoryMigrationPreservesDockerCheckAndTrend(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	host, err := store.AddHost(ctx, localstate.Host{Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Truncate(time.Millisecond)
	previous := hostSourceDigest(host)
	if err := store.SaveHostCheck(ctx, host.ID, previous, "docker-missing", at, true); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveHostResourceSample(ctx, host.ID, previous, "run", 1, localstate.HostResourceSample{CollectedAt: at.Add(time.Second), CPUPercent: 12}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.MigrateHostSources(ctx, []localstate.Host{host}, hostSourceDigest, hostResourceSource); err != nil {
			t.Fatal(err)
		}
	}
	host.Name = "renamed"
	current := hostResourceSource(host)
	snapshot, err := store.HostSnapshot(ctx, host.ID, current)
	if err != nil || snapshot.Status != "docker-missing" || snapshot.CPUPercent != 12 || !snapshotOnline(snapshot) {
		t.Fatal(snapshot, err)
	}
	points, err := store.HostResourceHistory(ctx, host.ID, current, at, at.Add(time.Minute))
	if err != nil || len(points) != 1 || points[0].Percent != 12 {
		t.Fatal(points, err)
	}
}

func TestLatestFailedSampleOverridesEarlierSuccess(t *testing.T) {
	app := New(t.Context())
	host := localstate.Host{ID: 1}
	at := time.Now()
	app.hosts.checks.Set(map[int64]hostObservation{1: {host: host, checkedAt: at, result: hostcheck.Result{Status: hostcheck.Ready}}})
	app.hostSnapshots = ui.NewSignal(&map[int64]localstate.HostSnapshot{1: {CheckedAt: at.Add(time.Second), Status: "sample-failed"}})
	observation := app.currentHostObservation(host)
	if observation.message != "sample-failed" || !hostSSHReady(observation.result.Status) {
		t.Fatal("sampling failure incorrectly reported")
	}
}

func TestMaintenanceAndContainerChangesBlockReleaseReview(t *testing.T) {
	app := New(t.Context())
	app.docker.Set(dockerStatus{version: "test"})
	for _, busy := range []*ui.Signal[bool]{app.maintenanceBusy, app.containerBusy} {
		busy.Set(true)
		before := app.release.step.Peek()
		app.reviewRelease()
		if app.release.step.Peek() != before || !app.projectChangesBlocked() {
			t.Fatal("conflicting review or edit allowed")
		}
		busy.Set(false)
		if app.projectChangesBlocked() {
			t.Fatal("lock retained after completion")
		}
	}
}

func TestConfiguredDirectoryPreservesVariableDraft(t *testing.T) {
	draft := makeProjectEditor(localstate.Project{}, projectconfig.Manifest{}, nil, nil)
	draft.environment.name.Set("PORT")
	draft.environment.value.Set("8080")
	draft.environment.expanded.Set(true)
	editor := makeProjectEditor(localstate.Project{ID: 1}, projectconfig.Manifest{}, nil, nil)
	editor.environment = newEnvironmentEditor([]localstate.EnvironmentVariable{{Name: "OTHER"}})
	editor.adoptProjectDraft(draft)
	if editor.environment.name.Get() != "PORT" || editor.environment.value.Get() != "8080" || len(editor.environment.records.Get()) != 1 {
		t.Fatal("selecting a folder lost the draft or replaced existing variables")
	}
}

func TestMonitoringIdentityIgnoresDisplayEdits(t *testing.T) {
	record := localstate.Host{ID: 1, Name: "first"}
	original := hostResourceSource(record)
	record.Name, record.Note, record.Group = "renamed", "updated", "group"
	if hostResourceSource(record) != original {
		t.Fatal("metadata reset history")
	}
	record.Address = "192.0.2.10"
	if hostResourceSource(record) == original {
		t.Fatal("different endpoint reused history")
	}
}

func TestHostShortcutClearsPreviousFeedback(t *testing.T) {
	app := New(t.Context())
	app.containerFeedback.Set("previous")
	app.openHostContainers(localstate.Host{ID: 2}, true)
	if app.containerFeedback.Get() != "" {
		t.Fatal("stale feedback")
	}
}

func TestOverviewReleaseOpensExecutionAfterHistory(t *testing.T) {
	app := New(t.Context())
	app.docker.Set(dockerStatus{version: "test"})
	app.release.history.Set(true)
	tester := ui.NewTester(app.View, 1200, 800)
	defer tester.Close()
	if err := tester.Click("去发布"); err != nil || app.release.history.Get() || app.page.Get() != deploy {
		t.Fatalf("not on execution: %v", err)
	}
}

func TestOfflineDockerStillAllowsSettings(t *testing.T) {
	app := New(t.Context())
	app.docker.Set(dockerStatus{failure: "unavailable"})
	app.page.Set(settings)
	app.settingsSection.Set(settingsSecurity)
	tester := ui.NewTester(app.View, 390, 800)
	defer tester.Close()
	if !tester.HasText("本机锁屏") {
		t.Fatal(tester.Texts())
	}
}

func TestOfflineReleaseShortcutRetainsRequestedProject(t *testing.T) {
	app := New(t.Context())
	app.docker.Set(dockerStatus{failure: "unavailable"})
	app.release.project.Set(projectSummary{Project: localstate.Project{ID: 1}})
	app.release.review.Set(&releaseReview{})
	app.release.targets.Set([]localstate.Host{{ID: 3}})
	app.selectReleaseProject(projectSummary{Project: localstate.Project{ID: 2}})
	if app.release.project.Peek().ID != 2 || app.release.review.Peek() != nil || len(app.release.targets.Peek()) != 0 || app.release.busy.Peek() {
		t.Fatal("offline selection retained a previous release or started work")
	}
}

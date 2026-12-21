package localstate

import (
	"maps"
	"testing"
	"time"
)

func TestComponentHistorySeparatesHostsAndSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	tasks := []ReleaseTask{{ProjectID: 1, HostID: 7, Result: "pending", Phase: "queued"}, {ProjectID: 1, HostID: 8, Result: "pending", Phase: "queued"}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(store.CreateBatchTasks(ctx, "components", 1, tasks))
	task := tasks[0]
	must(store.StartBatchTarget(ctx, task.ID, "building"))
	task.Components = []ComponentVersion{{Name: "api", Unit: "api", State: "staged", Version: "a", Directory: "/opt/apps/api"}}
	task.ComponentHostKey = "test-host"
	must(store.SaveComponents(ctx, task))
	must(store.ReadyAfterBuild(ctx, task.ID))
	must(store.StartBatchTarget(ctx, task.ID, "deploying"))
	task.ComponentHostKey = "changed"
	if store.SaveComponents(ctx, task) == nil {
		t.Fatal("allowed different host identity")
	}
	task.ComponentHostKey = "test-host"
	store.Close()
	store, err = Open(ctx, dir)
	must(err)
	defer store.Close()
	_, err = store.LoadReleaseTasks(ctx)
	must(err)
	for _, host := range []int64{7, 8} {
		rows, err := store.ComponentHistory(ctx, 1, host, "api")
		must(err)
		if host == 8 && len(rows) > 0 {
			t.Fatal("wrong target")
		}
		if host == 7 && (len(rows) != 1 || rows[0].Result != "unknown" || rows[0].ComponentHostKey != "test-host" || rows[0].Components[0].Version != "a") {
			t.Fatal(rows)
		}
	}
	if ok, err := store.PendingDeployment(ctx, 1, 7); !ok || err != nil {
		t.Fatal("lost pending application")
	}
	if _, err := store.PreviousCompose(ctx, 1, 7, task.ID+1); err == nil {
		t.Fatal("native application treated as Docker")
	}
}
func TestComponentBuildCannotRestartStoppedBatch(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rows := []ReleaseTask{{HostID: 2, Result: "pending", Phase: "queued"}}
	if store.CreateBatchTasks(ctx, "stop", 1, rows) != nil || store.StartBatchTarget(ctx, rows[0].ID, "building") != nil || store.StopBatch(ctx, "stop") != nil {
		t.Fatal("setup")
	}
	if err := store.ReadyAfterBuild(ctx, rows[0].ID); err != ErrBatchTargetCanceled {
		t.Fatal(err)
	}
}

func TestEachHostAndComponentRetainsIndependentVersions(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	save := func(host int64, items ...ComponentVersion) int64 {
		t.Helper()
		task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 2, HostID: host, Phase: "verifying", Result: "running", Components: items, ComponentHostKey: "test"})
		if err != nil {
			t.Fatal(err)
		}
		if err = store.SaveComponents(ctx, task); err != nil {
			t.Fatal(err)
		}
		task.Result = "healthy"
		if err = store.UpdateReleaseTask(ctx, &task); err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	v := ComponentVersion{Name: "api", Version: "first", State: "healthy", FilesDigest: "digest"}
	web := ComponentVersion{Name: "web", Version: "web1", State: "healthy", FilesDigest: "digest"}
	first := save(1, v, web)
	v.Version = "next"
	save(1, v)
	save(2, v)
	rows, err := store.RetentionVersions(ctx)
	if err != nil || len(rows) != 4 {
		t.Fatal(rows, err)
	}
	candidates := 0
	for _, row := range rows {
		if !row.CleanupEligible(1) {
			continue
		}
		candidates++
		if row.ID != first || row.Component.Name != "api" {
			t.Fatal("unrelated version removed", row)
		}
	}
	if candidates != 1 {
		t.Fatal("incorrect retention", rows)
	}
	if err := store.MarkComponentRemoved(ctx, first, "first"); err != nil {
		t.Fatal(err)
	}
	records, err := store.ReadReleaseDetails(ctx, first)
	if err != nil || records[0].Components[0].State != "removed" || records[0].Components[1].State != "healthy" {
		t.Fatal(records, err)
	}
}

func TestComponentFailurePausesNextWave(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rows := []ReleaseTask{{HostID: 1, Phase: "queued", Result: "pending"}, {HostID: 2, Phase: "queued", Result: "pending"}}
	if err := store.CreateBatchTasks(ctx, "apps", 1, rows); err != nil {
		t.Fatal(err)
	}
	first := rows[0]
	first.ComponentHostKey = "qa"
	first.Components = []ComponentVersion{{Name: "web", State: "queued"}}
	if store.StartBatchTarget(ctx, first.ID, "building") != nil || store.SaveComponents(ctx, first) != nil || store.ReadyAfterBuild(ctx, first.ID) != nil {
		t.Fatal("build")
	}
	if ok, err := store.ClaimBatchWave(ctx, "apps", 1, 1, 1); !ok || err != nil {
		t.Fatal(ok, err)
	}
	first.Components[0].State = "restored"
	first.Result, first.Phase = "failed", "deploying"
	if store.SaveComponents(ctx, first) != nil || store.UpdateReleaseTask(ctx, &first) != nil {
		t.Fatal("record failure")
	}
	if ok, err := store.ClaimBatchWave(ctx, "apps", 2, 1, 1); ok || err != nil {
		t.Fatal("second host started", err)
	}
	if err := store.SkipBatchTarget(ctx, "apps", first.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.ClaimBatchWave(ctx, "apps", 2, 1, 1); !ok || err != nil {
		t.Fatal("second host did not start after skip", err)
	}
}

func TestPreviousComposeFollowsManualRollback(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	save := func(tag string) ReleaseTask {
		row, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 3, HostID: 7, Tag: tag, Phase: "verified", Result: "healthy", Images: []string{"api:" + tag}})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetReleaseRemote(ctx, row.ID, Host{ID: 7}, "shop", "/tmp/"+tag); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseEvidence(ctx, row.ID, "qa", map[string]string{"api": tag}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseMaterials(ctx, row.ID, ReleaseMaterials{ArchiveDigest: tag}); err != nil {
			t.Fatal(err)
		}
		return row
	}
	a := save("a")
	b := save("b")
	rollback, err := store.CreateRollbackTask(ctx, ReleaseTask{ProjectID: 3, RollbackOf: a.ID, Images: a.Images, Phase: "rollback", Result: "healthy"}, ReleaseEvidence{HostID: 7, DockerID: "qa"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.PreviousCompose(ctx, 3, 7, rollback.ID+1)
	if err != nil || got.ID != a.ID {
		t.Fatalf("after rollback to a, got %s instead: %v", got.Tag, err)
	}
	// 回滚单个应用不应改变同一次发布中 Compose 的来源。
	app, err := store.CreateRollbackTask(ctx, ReleaseTask{ProjectID: 3, RollbackOf: b.ID, Phase: "rollback", Result: "healthy"}, ReleaseEvidence{HostID: 7})
	if err != nil {
		t.Fatal(err)
	}
	got, err = store.PreviousCompose(ctx, 3, 7, app.ID+1)
	if err != nil || got.ID != a.ID {
		t.Fatal(got.Tag, err)
	}
	c := save("c")
	got, err = store.PreviousCompose(ctx, 3, 7, c.ID+1)
	if err != nil || got.ID != c.ID {
		t.Fatal(got.Tag, err)
	}
}

func TestMixedFailureKeepsComposeDiagnosticsAfterRecovery(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 1, HostID: 7, Phase: "deploying", Result: "running", ComponentHostKey: "qa", Components: []ComponentVersion{{Name: "compose", Kind: "compose", State: "restored"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveComponents(ctx, task); err != nil {
		t.Fatal(err)
	}
	const report = `{"step":"up","reason":"port"}`
	if err := store.AppendComposeFailure(ctx, task.ID, report); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendDockerBuildEvent(ctx, task.ID, "compose · restored"); err != nil {
		t.Fatal(err)
	}
	task.Result = "failed"
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	rows, err := store.ReadReleaseDetails(ctx, task.ID)
	if err != nil || len(rows) != 1 || rows[0].ComposeFailure != report {
		t.Fatalf("missing failure after recovery: %+v %v", rows, err)
	}
}

func TestPartialReleasesRetainOnlyVerifiedComponents(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	save := func(tag, result, composeState string) ReleaseTask {
		t.Helper()
		task, err := store.CreateReleaseTask(ctx, ReleaseTask{
			ProjectID: 3, HostID: 7, Tag: tag, Phase: "deploying", Result: "running", Images: []string{"gateway:" + tag},
			ComponentHostKey: "qa",
			Components: []ComponentVersion{
				{Name: "api", Kind: "java", State: "healthy", Version: tag, FilesDigest: "digest"},
				{Name: "compose", Kind: "compose", State: composeState},
				{Name: "web", Kind: "static", State: "failed", Version: tag + "-web", FilesDigest: "digest"},
			},
		})
		must(err)
		must(store.SetReleaseRemote(ctx, task.ID, Host{ID: 7}, "shop", "/opt/shop/"+tag))
		must(store.SaveReleaseEvidence(ctx, task.ID, "qa", map[string]string{"gateway": "image-" + tag}))
		must(store.SaveReleaseMaterials(ctx, task.ID, ReleaseMaterials{ArchiveDigest: tag}))
		must(store.SaveComponents(ctx, task))
		task.Result = result
		must(store.UpdateReleaseTask(ctx, &task))
		return task
	}
	first := save("first", "failed", "healthy")
	second := save("second", "skipped", "healthy")
	save("third", "failed", "restored")
	pending := save("pending", "unknown", "healthy")
	must(store.SaveRetentionPolicy(ctx, 1, CleanupSchedule{}))
	rows, err := store.RetentionVersions(ctx)
	must(err)
	got := map[string]int{}
	for _, row := range rows {
		name := "compose"
		if row.Component != nil {
			name = row.Component.Name
		}
		got[row.Tag+"/"+name] = row.Rank
	}
	want := map[string]int{"first/api": 3, "second/api": 2, "third/api": 1, "first/compose": 2, "second/compose": 1}
	if !maps.Equal(got, want) {
		t.Errorf("version ranks = %v, want %v", got, want)
	}
	refs, err := store.ProtectedImageReferences(ctx, "qa", 0)
	must(err)
	if !refs["gateway:second"] || !refs["image-second"] || refs["image-first"] || refs["image-third"] || !refs["image-pending"] {
		t.Errorf("incorrect protected images: %v", refs)
	}
	must(store.RecordRemovedImageTag(ctx, "qa", first.Images))
	details, err := store.ReadReleaseDetails(ctx, first.ID)
	must(err)
	if len(details) != 1 || details[0].Cleanup != "untagged" {
		t.Error("missing tag removal record")
	}
	previous, err := store.PreviousCompose(ctx, 3, 7, pending.ID+1)
	must(err)
	if previous.ID != second.ID {
		t.Fatal("Compose recovery and retention disagree")
	}
}

func TestRollbackSnapshotSurvivesImmediateRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	source, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 2, HostID: 7, Result: "healthy", Phase: "verified"})
	if err != nil {
		t.Fatal(err)
	}
	v := ComponentVersion{Name: "web", Kind: "static", State: "activating", Version: "previousversion123456", Directory: "/opt/shop/web", FilesDigest: "archive"}
	start := ReleaseTask{ProjectID: 2, RollbackOf: source.ID, Result: "running", Phase: "rollback", Components: []ComponentVersion{v}}
	evidence := ReleaseEvidence{HostID: 7, Fingerprint: "qa", Directory: v.Directory + "/releases/" + v.Version}
	task, err := store.CreateRollbackTask(ctx, start, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rows, err := store.LoadReleaseTasks(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	got := rows[0]
	if got.ID != task.ID || got.RollbackOf != source.ID || got.Result != "unknown" || got.ComponentHostKey != evidence.Fingerprint || len(got.Components) != 1 || got.Components[0] != v {
		t.Fatalf("rollback lost its verification data on restart: %+v", got)
	}
}

func TestRollbackSnapshotWriteFailureLeavesNoPendingTask(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	source, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 2, HostID: 7, Result: "healthy", Phase: "verified"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.db.Execute(ctx, `CREATE TRIGGER reject_snapshot BEFORE INSERT ON release_components
	BEGIN SELECT RAISE(ABORT,'test component write failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	task := ReleaseTask{ProjectID: 2, RollbackOf: source.ID, Result: "running", Phase: "rollback", Components: []ComponentVersion{{Name: "web", Kind: "static", State: "activating"}}}
	if _, err = store.CreateRollbackTask(ctx, task, ReleaseEvidence{HostID: 7, Fingerprint: "qa"}); err == nil {
		t.Error("rollback committed without snapshot")
	}
	if pending, err := store.PendingDeployment(ctx, 2, 7); err != nil || pending {
		t.Fatalf("failed write blocked the host: %v, %v", pending, err)
	}
	rows, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != source.ID {
		t.Fatal(rows, err)
	}
}

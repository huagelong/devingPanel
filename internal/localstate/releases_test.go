package localstate

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestMCPRequestSurvivesInterruptedReleaseAndRollback(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	open := func() *Store {
		t.Helper()
		s, err := Open(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	store := open()
	defer func() { store.Close() }()
	deploy := MCPRequest{ID: "deploy-01", ProjectID: 3, HostID: 7, Operation: "deploy"}
	must(store.BeginMCPRequest(ctx, deploy))
	tasks := []ReleaseTask{{MCPRequestID: deploy.ID, ProjectID: 3, HostID: 7, Phase: "health-check", Result: "running"}}
	must(store.CreateBatchTasks(ctx, "test-batch", 1, tasks))
	rollback := MCPRequest{ID: "rollback-01", ProjectID: 3, HostID: 7, Operation: "rollback"}
	must(store.BeginMCPRequest(ctx, rollback))
	source, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 3, HostID: 7, Result: "healthy"})
	must(err)
	revert, err := store.CreateRollbackTask(ctx, ReleaseTask{
		MCPRequestID: rollback.ID, ProjectID: 3, RollbackOf: source.ID, Phase: "rollback", Result: "running",
	}, ReleaseEvidence{HostID: 7})
	must(err)
	check := func(id string, taskID int64, want string) {
		t.Helper()
		r, err := store.MCPRequest(ctx, id)
		if err != nil || taskID == 0 || r.TaskID != taskID || r.Result != want {
			t.Fatalf("%s: task %d result %s, want %d %s: %v", id, r.TaskID, r.Result, taskID, want, err)
		}
	}
	check(deploy.ID, tasks[0].ID, "running")
	check(rollback.ID, revert.ID, "running")
	store.Close()
	store = open()
	_, err = store.LoadReleaseTasks(ctx)
	must(err)
	must(store.InterruptMCPRequests(ctx))
	check(deploy.ID, tasks[0].ID, "unknown")
	check(rollback.ID, revert.ID, "unknown")
	must(store.ResolveReleaseTask(ctx, &tasks[0], "verified", "healthy"))
	must(store.ResolveReleaseTask(ctx, &revert, "health-check", "failed"))
	check(deploy.ID, tasks[0].ID, "healthy")
	check(rollback.ID, revert.ID, "failed")
}

func TestMCPRequestCanOnlyCreateOneMatchingTask(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	req := MCPRequest{ID: "deploy-01", ProjectID: 3, HostID: 7, Operation: "deploy"}
	if err := store.BeginMCPRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	task := ReleaseTask{MCPRequestID: req.ID, ProjectID: 3, HostID: 8, Result: "running"}
	if _, err := store.CreateReleaseTask(ctx, task); err == nil {
		t.Fatal("accepted task for a different host")
	}
	task.HostID = 7
	created, err := store.CreateReleaseTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateReleaseTask(ctx, task); err == nil {
		t.Fatal("accepted a second task for one request")
	}
	rows, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != created.ID {
		t.Fatal("rejected creation left an extra task", err)
	}
}

func TestBeginReleaseUploadCommitsPhaseAndEvidenceTogether(t *testing.T) {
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
	host := Host{ID: 7, Fingerprint: "qa-fingerprint"}
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{
		HostID: host.ID, Phase: "connecting", Result: "running", Archive: "release-test.tar",
	})
	must(err)
	_, err = store.db.Execute(ctx, `CREATE TRIGGER reject_upload_phase BEFORE UPDATE OF phase ON release_tasks
		WHEN NEW.phase='uploading' BEGIN SELECT RAISE(ABORT,'test phase write failure'); END`)
	must(err)
	if err := store.BeginReleaseUpload(ctx, &task, host, "qa", "/release/qa", "qa-docker"); err == nil {
		t.Fatal("upload started despite a failed phase write")
	}
	rows, err := store.db.Query(ctx, "SELECT count(*) FROM release_remote WHERE task_id=?", task.ID)
	must(err)
	if rows.Values[0][0].(int64) != 0 || task.Phase != "connecting" {
		t.Fatal("failed upload transaction left a remote record or advanced the task")
	}
	_, err = store.db.Execute(ctx, "DROP TRIGGER reject_upload_phase")
	must(err)
	if err := store.BeginReleaseUpload(ctx, &task, Host{ID: 8}, "qa", "/release/wrong", "qa-docker"); err == nil {
		t.Fatal("upload accepted evidence for a different host")
	}
	must(store.BeginReleaseUpload(ctx, &task, host, "qa", "/release/qa", "qa-docker"))
	evidence, err := store.ReleaseEvidence(ctx, task.ID)
	must(err)
	if task.Phase != "uploading" || evidence.HostID != host.ID || evidence.DockerID != "qa-docker" ||
		evidence.Directory != "/release/qa" {
		t.Fatalf("unexpected upload state: %+v, %+v", task, evidence)
	}
	history, err := store.LoadReleaseTasks(ctx)
	must(err)
	if len(history) != 1 || history[0].Phase != "uploading" || history[0].Result != "unknown" ||
		history[0].Archive != task.Archive {
		t.Fatalf("upload could not be recovered after interruption: %+v", history)
	}
}

func TestImageProtectionExpiresAfterThreeVersionsPerHost(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	create := func(hostID int64, tag, result string) ReleaseTask {
		t.Helper()
		task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 3, HostID: hostID, Images: []string{"web:" + tag}, Tag: tag, Result: result, Phase: "verifying"})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetReleaseRemote(ctx, task.ID, Host{ID: hostID}, "shop", "/release/"+tag); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseEvidence(ctx, task.ID, "engine-a", map[string]string{"web": "sha256:" + tag}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseMaterials(ctx, task.ID, ReleaseMaterials{ArchiveDigest: "digest"}); err != nil {
			t.Fatal(err)
		}
		return task
	}
	create(2, "peer", "healthy")
	old := create(1, "old", "healthy")
	for _, tag := range []string{"one", "two", "three"} {
		create(1, tag, "healthy")
	}
	for _, result := range []string{"running", "pending", "unknown"} {
		create(1, result, result)
	}
	refs, err := store.ProtectedImageReferences(ctx, "engine-a", 0)
	if err != nil || refs["web:old"] || refs["sha256:old"] {
		t.Fatalf("old version still locked: %v, %v", refs, err)
	}
	for _, tag := range []string{"peer", "one", "two", "three", "running", "pending", "unknown"} {
		if !refs["web:"+tag] || !refs["sha256:"+tag] {
			t.Fatalf("missing protection for %s: %v", tag, refs)
		}
	}
	if err := store.SaveRetentionPolicy(ctx, 4, CleanupSchedule{}); err != nil {
		t.Fatal(err)
	}
	refs, err = store.ProtectedImageReferences(ctx, "engine-a", 0)
	if err != nil || !refs["web:old"] {
		t.Fatalf("increased retention ignored: %v, %v", refs, err)
	}
	if err := store.BeginCleanup(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRetentionPolicy(ctx, 1, CleanupSchedule{}); err != nil {
		t.Fatal(err)
	}
	refs, err = store.ProtectedImageReferences(ctx, "engine-a", 0)
	if err != nil || !refs["web:old"] || refs["web:two"] || !refs["web:three"] {
		t.Fatalf("pending cleanup or reduced retention ignored: %v, %v", refs, err)
	}
}

func TestReleaseImagesSharedOnSameDockerEngine(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	create := func(hostID int64, engine, image string) ReleaseTask {
		t.Helper()
		task, err := store.CreateReleaseTask(ctx, ReleaseTask{HostID: hostID, Phase: "connecting", Result: "running", Images: []string{image}})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.BeginReleaseUpload(ctx, &task, Host{ID: hostID}, "qa", "/release/qa", engine); err != nil {
			t.Fatal(err)
		}
		return task
	}
	same := "example/web:qa"
	original := create(1, "engine-a", same)
	create(2, "engine-b", same)
	create(1, "engine-a", "example/web:other")
	if refs, err := store.ProtectedImageReferences(ctx, "engine-a", original.ID); refs[same] || err != nil {
		t.Fatalf("different tag or engine matched: refs=%v, err=%v", refs, err)
	}
	create(3, "engine-a", same)
	if refs, err := store.ProtectedImageReferences(ctx, "engine-a", original.ID); !refs[same] || err != nil {
		t.Fatalf("shared tag on the same engine not protected: refs=%v, err=%v", refs, err)
	}
}

func TestCreateRollbackTaskCommitsEvidenceWithHistory(t *testing.T) {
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
	source, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 5, HostID: 7, Phase: "verified", Result: "healthy"})
	must(err)
	task := ReleaseTask{ProjectID: source.ProjectID, RollbackOf: source.ID, Phase: "rollback", Result: "running"}
	evidence := ReleaseEvidence{
		HostID: source.HostID, Fingerprint: "qa-fingerprint", ProjectKey: "qa", Directory: "/release/qa",
		DockerID: "qa-docker", ServiceImages: map[string]string{"web": "qa-image"},
	}
	_, err = store.db.Execute(ctx, `CREATE TRIGGER reject_rollback_evidence BEFORE INSERT ON release_evidence
		BEGIN SELECT RAISE(ABORT,'test evidence write failure'); END`)
	must(err)
	if _, err := store.CreateRollbackTask(ctx, task, evidence); err == nil {
		t.Fatal("rollback creation succeeded despite a failed evidence write")
	}
	history, err := store.ReadReleaseTasks(ctx)
	must(err)
	if len(history) != 1 || history[0].ID != source.ID || history[0].Result != "healthy" {
		t.Fatalf("failed transaction touched release history: %+v", history)
	}
	_, err = store.db.Execute(ctx, "DROP TRIGGER reject_rollback_evidence")
	must(err)
	created, err := store.CreateRollbackTask(ctx, task, evidence)
	must(err)
	events, err := store.ReadReleaseEvents(ctx, created.ID)
	must(err)
	if len(events) != 1 || events[0].Phase != "rollback" || events[0].Result != "running" {
		t.Fatalf("unexpected rollback events: %+v", events)
	}
	saved, err := store.ReleaseEvidence(ctx, created.ID)
	must(err)
	if saved.HostID != source.HostID || saved.DockerID != evidence.DockerID || saved.ServiceImages["web"] != "qa-image" {
		t.Fatalf("unexpected rollback evidence: %+v", saved)
	}
	history, err = store.ReadReleaseTasks(ctx)
	must(err)
	if len(history) != 2 || history[0].RollbackOf != source.ID || history[0].HostID != source.HostID ||
		history[1].ID != source.ID || history[1].Result != "healthy" {
		t.Fatalf("rollback history did not preserve the original release: %+v", history)
	}
}

func TestCleanupLogPreservesReleaseAndRecordsEachTransitionOnce(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{Phase: "deploying", Result: "running"})
	if err != nil {
		t.Fatal(err)
	}
	task.Result, task.Archive = "healthy", "release-test.tar"
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	if err := store.SetReleaseRemote(ctx, task.ID, Host{ID: 1}, "qa", "/release/test"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReleaseEvidence(ctx, task.ID, "qa", nil); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReleaseMaterials(ctx, task.ID, ReleaseMaterials{ArchiveDigest: "qa-digest"}); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishCleanup(ctx, task.ID); err == nil {
		t.Fatal("cleanup was never started")
	}
	rows, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(rows) != 1 || rows[0].Archive != task.Archive {
		t.Fatalf("finishing a cleanup that never started cleared the archive: %v, %v", rows, err)
	}
	if err := store.BeginCleanup(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReleaseMaterials(ctx, task.ID); err == nil {
		t.Fatal("pending cleanup still exposed rollback materials")
	}
	pending, err := store.PendingCleanupMaterials(ctx, task.ID)
	if err != nil || pending.ArchiveDigest != "qa-digest" {
		t.Fatalf("missing evidence for cleanup recovery: %+v, %v", pending, err)
	}
	if err := store.BeginCleanup(ctx, task.ID); err == nil {
		t.Fatal("cleanup is already pending")
	}
	if err := store.FinishCleanup(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishCleanup(ctx, task.ID); err == nil {
		t.Fatal("cleanup is already finished")
	}
	events, err := store.ReadReleaseEvents(ctx, task.ID)
	if err != nil || len(events) != 4 {
		t.Fatalf("release and cleanup log: %v, %v", events, err)
	}
	if events[1].Result != "healthy" || events[2].Phase != "cleanup" || events[2].Result != "unknown" ||
		events[3].Phase != "cleanup" || events[3].Result != "cleaned" || events[2].RecordedAt == "" || events[3].RecordedAt == "" {
		t.Fatalf("unexpected release and cleanup events: %v", events)
	}
}

func TestCleanupScheduleDefaultsOffAndPersists(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := store.CleanupSchedule(ctx)
	if err != nil || initial.Enabled || !initial.Next.IsZero() {
		t.Fatalf("unexpected default schedule: %+v, %v", initial, err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	want := CleanupSchedule{Enabled: true, Last: now, Next: now.Add(15 * time.Minute)}
	if err := store.SaveRetentionPolicy(ctx, 2, want); err != nil {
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
	got, err := store.CleanupSchedule(ctx)
	if err != nil || got != want {
		t.Fatalf("schedule after reopening: %+v, %v", got, err)
	}
	if count, err := store.RetentionCount(ctx); err != nil || count != 2 {
		t.Fatalf("retention count after reopening: %d, %v", count, err)
	}
}

func TestRetentionRanksRemainingVersionsAfterCleanup(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	host := Host{ID: 1}
	var tasks []ReleaseTask
	for _, tag := range []string{"oldest", "older", "cleaned", "latest"} {
		task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 1, Tag: tag, Phase: "verifying", Result: "healthy"})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetReleaseRemote(ctx, task.ID, host, "qa", "/release/"+tag); err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, task)
	}
	if err := store.BeginCleanup(ctx, tasks[2].ID); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishCleanup(ctx, tasks[2].ID); err != nil {
		t.Fatal(err)
	}
	versions, err := store.RetentionVersions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []ReleaseTask{tasks[3], tasks[1], tasks[0]}
	if len(versions) != len(want) {
		t.Fatalf("expected three remaining versions, got %v", versions)
	}
	for i, task := range want {
		if versions[i].ID != task.ID || versions[i].Rank != i+1 {
			t.Errorf("version %s should rank %d, got %s at %d", task.Tag, i+1, versions[i].Tag, versions[i].Rank)
		}
	}
	history, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(history) != len(tasks) {
		t.Fatalf("finished cleanup must preserve release history: %v, %v", history, err)
	}
}

func TestFailedReleaseTags(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	add := func(projectID, hostID int64, dockerID, tag, result string, images []string, rollbackOf int64) ReleaseTask {
		t.Helper()
		task := ReleaseTask{
			ProjectID: projectID, HostID: hostID, Tag: tag, Result: result, Images: images, RollbackOf: rollbackOf,
		}
		if rollbackOf != 0 {
			created, err := store.CreateRollbackTask(ctx, task, ReleaseEvidence{
				HostID: hostID, Fingerprint: "qa", ProjectKey: "qa", Directory: "/release/" + tag,
				DockerID: dockerID, ServiceImages: map[string]string{"web": "sha256:test"},
			})
			if err != nil {
				t.Fatal(err)
			}
			return created
		}
		created, err := store.CreateReleaseTask(ctx, task)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetReleaseRemote(ctx, created.ID, Host{ID: hostID}, "qa", "/release/"+tag); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveReleaseEvidence(ctx, created.ID, dockerID, map[string]string{"web": "sha256:test"}); err != nil {
			t.Fatal(err)
		}
		return created
	}
	first := add(1, 1, "engine-a", "f1", "failed", []string{"app:f1", "app:dup"}, 0)
	add(1, 1, "engine-a", "ok", "healthy", []string{"app:ok"}, 0)
	add(1, 1, "engine-a", "run", "running", []string{"app:run"}, 0)
	add(1, 1, "engine-a", "rb", "failed", []string{"app:rb"}, first.ID)
	add(2, 1, "engine-a", "other-proj", "failed", []string{"app:other-proj"}, 0)
	add(1, 2, "engine-a", "other-host", "failed", []string{"app:other-host"}, 0)
	add(1, 1, "engine-b", "other-engine", "failed", []string{"app:other-engine"}, 0)
	add(1, 1, "engine-a", "f2", "failed", []string{"app:f2", "app:dup"}, 0)

	got, err := store.FailedReleaseTags(ctx, 1, 1, "engine-a")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"app:f2", "app:dup", "app:f1"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	empty, err := store.FailedReleaseTags(ctx, 0, 1, "engine-a")
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty tags for invalid project ID: %v, %v", empty, err)
	}
}

func TestResolveConfirmedHealthFailure(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{Phase: "deploying", Result: "unknown"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ResolveReleaseTask(ctx, &task, "health-check", "failed"); err != nil {
		t.Fatal(err)
	}
	if task.Phase != "health-check" || task.Result != "failed" || task.FinishedMS < task.StartedMS || task.FinishedMS == 0 {
		t.Fatalf("verification did not finalize the task: %+v", task)
	}
	finished := task.FinishedMS
	if err := store.ResolveReleaseTask(ctx, &task, "verified", "healthy"); err == nil {
		t.Fatal("a resolved task cannot be changed by another verification")
	}
	history, err := store.ReadReleaseDetails(ctx, task.ID)
	if err != nil || len(history) != 1 || history[0].FinishedMS != finished || task.FinishedMS != finished || task.Result != "failed" {
		t.Fatalf("verification did not preserve the completion time and result: %v, %v", history, err)
	}
	events, err := store.ReadReleaseEvents(ctx, task.ID)
	if err != nil || len(events) != 2 || events[1].Phase != "health-check" || events[1].Result != "failed" {
		t.Fatalf("expected a persisted health check failure: %v, %v", events, err)
	}
}

func TestResolveInterruptedTransferPreservesVerifiedPhase(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, tc := range []struct{ phase, verified string }{
		{"uploading", "verified-upload"},
		{"loading", "verified-load"},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			task, err := store.CreateReleaseTask(ctx, ReleaseTask{Phase: tc.phase, Result: "unknown"})
			if err != nil {
				t.Fatal(err)
			}
			stale := task
			stale.Phase = "deploying"
			if err := store.ResolveInterruptedTransfer(ctx, &stale); err == nil {
				t.Fatal("deployment must not be resolved as an interrupted transfer")
			}
			if err := store.ResolveInterruptedTransfer(ctx, &task); err != nil {
				t.Fatal(err)
			}
			if task.Phase != tc.verified || task.Result != "failed" || task.FinishedMS < task.StartedMS {
				t.Fatalf("unexpected transfer result: %+v", task)
			}
			stale.Phase = tc.phase
			if err := store.ResolveInterruptedTransfer(ctx, &stale); err == nil {
				t.Fatal("a second verification overwrote the original result")
			}
			events, err := store.ReadReleaseEvents(ctx, task.ID)
			if err != nil || len(events) != 2 || events[1].Phase != tc.verified || events[1].Result != "failed" {
				t.Fatalf("unexpected transfer verification log: %+v, %v", events, err)
			}
		})
	}
}

func TestStopBatchPreservesRunningTargetAndBlocksStagedArtifact(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks := make([]ReleaseTask, 3)
	for i := range tasks {
		tasks[i] = ReleaseTask{Result: "pending", Phase: "queued"}
	}
	if err := store.CreateBatchTasks(ctx, "test-stop", 2, tasks); err != nil {
		t.Fatal(err)
	}
	if err := store.StartBatchTarget(ctx, tasks[0].ID, "deploying"); err != nil {
		t.Fatal(err)
	}
	if err := store.StartBatchTarget(ctx, tasks[1].ID, "building"); err != nil {
		t.Fatal(err)
	}
	if err := store.StopBatch(ctx, "test-stop"); err != nil {
		t.Fatal(err)
	}
	if err := store.StageBatchArtifact(ctx, tasks[1].ID, BatchArchive{Path: "artifact.tar", Digest: "artifact-digest"}); err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks[1:] {
		if err := store.StartBatchTarget(ctx, task.ID, "connecting"); !errors.Is(err, ErrBatchTargetCanceled) {
			t.Fatalf("target %d: got %v", task.ID, err)
		}
	}
	recovered, err := store.LoadReleaseTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered) != 3 || recovered[0].Result != "canceled" || recovered[1].Result != "canceled" ||
		recovered[2].Result != "unknown" || recovered[2].Phase != "deploying" || recovered[2].Parallelism != 2 {
		t.Fatalf("unexpected recovered batch: %+v", recovered)
	}
	if recovered[0].FinishedMS < recovered[0].StartedMS || recovered[1].FinishedMS < recovered[1].StartedMS ||
		recovered[2].StartedMS == 0 || recovered[2].FinishedMS != 0 {
		t.Fatal("unexpected timing for canceled and interrupted targets")
	}
}

func TestBatchArtifactsPersistByBatchAndPlatform(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	tasks := []ReleaseTask{
		{Phase: "queued", Result: "pending", Platform: "linux/amd64"},
		{Phase: "queued", Result: "pending", Platform: "linux/arm64"},
		{Phase: "queued", Result: "pending", Platform: "linux/amd64"},
	}
	if err := store.CreateBatchTasks(ctx, "artifacts", 2, tasks); err != nil {
		t.Fatal(err)
	}
	if err := store.StageBatchArtifact(ctx, tasks[2].ID, BatchArchive{Path: "wrong.tar", Digest: "wrong-digest"}); err == nil {
		t.Fatal("a queued target cannot publish an artifact")
	}
	amd64 := BatchArchive{Path: "amd64.tar", Digest: "amd64-digest"}
	arm64 := BatchArchive{Path: "arm64.tar", Digest: "arm64-digest"}
	for i, archive := range []BatchArchive{amd64, arm64} {
		if err := store.StartBatchTarget(ctx, tasks[i].ID, "building"); err != nil {
			t.Fatal(err)
		}
		if err := store.StageBatchArtifact(ctx, tasks[i].ID, archive); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.StartBatchTarget(ctx, tasks[2].ID, "building"); err != nil {
		t.Fatal(err)
	}
	if err := store.StageBatchArtifact(ctx, tasks[2].ID, BatchArchive{Path: "replacement.tar", Digest: "replacement-digest"}); err == nil {
		t.Fatal("replaced a staged artifact for the same platform")
	}
	details, err := store.ReadReleaseDetails(ctx, tasks[2].ID)
	if err != nil || len(details) != len(tasks) || details[2].Result != "running" || details[2].Archive != "" {
		t.Fatalf("rejected artifact changed its task: %+v, %v", details, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i, expected := range []BatchArchive{amd64, arm64, amd64} {
		archive, err := store.BatchArtifact(ctx, tasks[i].BatchID, tasks[i].Platform)
		if err != nil || archive != expected {
			t.Fatalf("target %d got batch archive %+v, want %+v: %v", i+1, archive, expected, err)
		}
	}
	if _, err := store.BatchArtifact(ctx, "different-batch", tasks[0].Platform); err == nil {
		t.Fatal("artifact was shared with a different batch")
	}
}

func TestBatchSkipAndUndoGateLaterWaves(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks := make([]ReleaseTask, 4)
	for i := range tasks {
		tasks[i] = ReleaseTask{Phase: "queued", Result: "pending"}
	}
	const batchID = "skip-gates"
	if err := store.CreateBatchTasks(ctx, batchID, 2, tasks); err != nil {
		t.Fatal(err)
	}
	claim := func(first, size int, want bool) {
		t.Helper()
		got, err := store.ClaimBatchWave(ctx, batchID, first, size, size)
		if err != nil || got != want {
			t.Fatalf("claim wave starting at %d = %t, %v, want %t", first, got, err, want)
		}
	}
	finish := func(i int, result string) {
		t.Helper()
		tasks[i].Phase, tasks[i].Result = "deploying", result
		if err := store.UpdateReleaseTask(ctx, &tasks[i]); err != nil {
			t.Fatal(err)
		}
	}
	claim(1, 2, true)
	finish(0, "failed")
	now := time.Now()
	if err := store.SkipBatchTarget(ctx, batchID, tasks[0].ID, now); err == nil {
		t.Fatal("skipped before the peer finished")
	}
	finish(1, "healthy")
	claim(3, 1, false)
	if err := store.SkipBatchTarget(ctx, batchID, tasks[0].ID, now); err != nil {
		t.Fatal(err)
	}
	claim(3, 1, true)
	if err := store.UndoBatchSkip(ctx, batchID, tasks[0].ID, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	finish(2, "healthy")
	claim(4, 1, false)
	if err := store.SkipBatchTarget(ctx, batchID, tasks[0].ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.UndoBatchSkip(ctx, batchID, tasks[0].ID, now.Add(BatchSkipUndoWindow)); err == nil {
		t.Fatal("allowed undo after the window closed")
	}
	if err := store.StopBatch(ctx, batchID); err != nil {
		t.Fatal(err)
	}
	claim(4, 1, false)
	details, err := store.ReadReleaseDetails(ctx, tasks[0].ID)
	if err != nil || len(details) != 4 || details[0].Result != "skipped" ||
		details[1].Result != "healthy" || details[2].Result != "healthy" || details[3].Result != "canceled" {
		t.Fatalf("unexpected final target states: %+v, %v", details, err)
	}
}

func TestBatchRetryClaimsOnlyTheSelectedKnownFailure(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks := []ReleaseTask{
		{Phase: "health-check", Result: "failed"},
		{Phase: "verifying", Result: "healthy"},
		{Phase: "queued", Result: "pending"},
	}
	if err := store.CreateBatchTasks(ctx, "retry", 1, tasks); err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks[1:] {
		if err := store.ClaimBatchRetry(ctx, task, "deploying"); !errors.Is(err, ErrBatchRetryUnavailable) {
			t.Fatalf("non-failed task could be retried: %v", err)
		}
	}
	if err := store.ClaimBatchRetry(ctx, tasks[0], "deploying"); err != nil {
		t.Fatal(err)
	}
	if err := store.ClaimBatchRetry(ctx, tasks[0], "deploying"); !errors.Is(err, ErrBatchRetryUnavailable) {
		t.Fatalf("duplicate retry was not rejected: %v", err)
	}
	if claimed, err := store.ClaimBatchWave(ctx, "retry", 3, 1, 1); err != nil || claimed {
		t.Fatalf("later target started during retry: %v, %v", claimed, err)
	}
	events, err := store.ReadReleaseEvents(ctx, tasks[0].ID)
	if err != nil || len(events) != 2 || events[0].Result != "failed" ||
		events[1].Phase != "deploying" || events[1].Result != "running" {
		t.Fatalf("retry lost original failure event: %+v, %v", events, err)
	}
	tasks[0].Phase, tasks[0].Result = "verifying", "healthy"
	if err := store.UpdateReleaseTask(ctx, &tasks[0]); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimBatchWave(ctx, "retry", 3, 1, 1); err != nil || !claimed {
		t.Fatalf("later target did not start after successful retry: %v, %v", claimed, err)
	}
}

func TestBatchRetryRejectsSupersededTarget(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks := []ReleaseTask{{ProjectID: 3, HostID: 5, Phase: "connection", Result: "failed"}}
	if err := store.CreateBatchTasks(ctx, "older", 1, tasks); err != nil {
		t.Fatal(err)
	}
	newer, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 3, HostID: 5, Phase: "verified", Result: "healthy"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetReleaseRemote(ctx, newer.ID, Host{ID: 5}, "project", "/release/newer"); err != nil {
		t.Fatal(err)
	}
	if err := store.ClaimBatchRetry(ctx, tasks[0], "connecting"); !errors.Is(err, ErrBatchRetryUnavailable) {
		t.Fatalf("superseded target could start again: %v", err)
	}
	events, err := store.ReadReleaseEvents(ctx, tasks[0].ID)
	if err != nil || len(events) != 1 || events[0].Result != "failed" {
		t.Fatalf("rejected retry changed the older release log: %+v, %v", events, err)
	}
}

func TestBatchExitPreservesRecoverableQueue(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks := []ReleaseTask{
		{HostID: 1, Platform: "linux/amd64", Phase: "queued", Result: "pending"},
		{HostID: 2, Platform: "linux/amd64", Phase: "queued", Result: "pending"},
	}
	const batchID = "recoverable-on-exit"
	if err := store.CreateBatchTasks(ctx, batchID, 1, tasks); err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if err := store.SaveBatchInputs(ctx, task.ID, make([]byte, 32), ""); err != nil {
			t.Fatal(err)
		}
	}
	first := tasks[0]
	if err := store.StartBatchTarget(ctx, first.ID, "building"); err != nil {
		t.Fatal(err)
	}
	if err := store.StageBatchArtifact(ctx, first.ID, BatchArchive{Path: "test.tar", Digest: "digest"}); err != nil {
		t.Fatal(err)
	}
	if err := store.StartBatchTarget(ctx, first.ID, "deploying"); err != nil {
		t.Fatal(err)
	}
	first.Phase, first.Result = "deploying", "unknown"
	if err := store.UpdateReleaseTask(ctx, &first); err != nil {
		t.Fatal(err)
	}
	if err := store.CancelUnresumableBatchTargets(ctx, batchID); err != nil {
		t.Fatal(err)
	}
	details, err := store.ReadReleaseDetails(ctx, first.ID)
	if err != nil || len(details) != 2 || details[0].Result != "unknown" ||
		details[1].Result != "pending" || !details[1].CanResumeBatch {
		t.Fatalf("batch exit lost the recoverable queue: %+v, %v", details, err)
	}
	unbuilt := []ReleaseTask{{HostID: 1, Platform: "linux/amd64", Phase: "queued", Result: "pending"}}
	if err := store.CreateBatchTasks(ctx, "unbuilt", 1, unbuilt); err != nil {
		t.Fatal(err)
	}
	if err := store.CancelUnresumableBatchTargets(ctx, "unbuilt"); err != nil {
		t.Fatal(err)
	}
	details, err = store.ReadReleaseDetails(ctx, unbuilt[0].ID)
	if err != nil || len(details) != 1 || details[0].Result != "canceled" {
		t.Fatalf("batch exit kept an unrecoverable target: %+v, %v", details, err)
	}
}

func TestRestartPreservesOnlyBatchTargetsWithRecoveryInputs(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	tasks := []ReleaseTask{
		{HostID: 1, Platform: "linux/amd64", Phase: "queued", Result: "pending"},
		{HostID: 2, Platform: "linux/amd64", Phase: "queued", Result: "pending"},
	}
	if err := store.CreateBatchTasks(ctx, "recoverable", 2, tasks); err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if err := store.SaveBatchInputs(ctx, task.ID, make([]byte, 32), ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.StartBatchTarget(ctx, tasks[0].ID, "building"); err != nil {
		t.Fatal(err)
	}
	if err := store.StageBatchArtifact(ctx, tasks[0].ID, BatchArchive{Path: "test.tar", Digest: "digest"}); err != nil {
		t.Fatal(err)
	}
	if err := store.StartBatchTarget(ctx, tasks[0].ID, "deploying"); err != nil {
		t.Fatal(err)
	}
	// Older clients could persist container startup without verified health.
	if _, err := store.db.Execute(ctx, "UPDATE release_tasks SET result='started',finished_ms=1 WHERE id=?", tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := store.StartBatchTarget(ctx, tasks[1].ID, "connecting"); err != nil {
		t.Fatal(err)
	}
	legacy := []ReleaseTask{{Phase: "queued", Result: "pending"}}
	if err := store.CreateBatchTasks(ctx, "legacy", 1, legacy); err != nil {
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
	history, err := store.LoadReleaseTasks(ctx)
	if err != nil || len(history) != 3 || history[0].Result != "canceled" || !history[1].CanResumeBatch ||
		history[1].Result != "pending" || history[2].Result != "unknown" || history[2].FinishedMS != 0 {
		t.Fatalf("unexpected recovery: %+v, %v", history, err)
	}
	if claimed, err := store.ClaimBatchWave(ctx, "recoverable", 1, 2, 1); err != nil || claimed {
		t.Fatalf("unverified target allowed dispatch after restart: %t, %v", claimed, err)
	}
	if err := store.ResolveReleaseTask(ctx, &tasks[0], "verified", "healthy"); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimBatchWave(ctx, "recoverable", 1, 2, 1); err != nil || !claimed {
		t.Fatalf("verified wave could not dispatch only its queued target: %t, %v", claimed, err)
	}
	details, err := store.ReadReleaseDetails(ctx, tasks[0].ID)
	if err != nil || len(details) != 2 || details[0].Result != "healthy" || details[1].Result != "running" {
		t.Fatalf("dispatch changed the completed target: %+v, %v", details, err)
	}
}

func TestBatchWaitsForVerifiedHealthBeforeClaimingNextWave(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks := []ReleaseTask{{Phase: "deploying", Result: "running"}, {Phase: "queued", Result: "pending"}}
	if err := store.CreateBatchTasks(ctx, "verify", 1, tasks); err != nil {
		t.Fatal(err)
	}
	tasks[0].Phase, tasks[0].Result = "verifying", "started"
	if err := store.UpdateReleaseTask(ctx, &tasks[0]); err != nil {
		t.Fatal(err)
	}
	if tasks[0].Result != "unknown" || tasks[0].FinishedMS != 0 {
		t.Fatalf("batch recorded unverified startup as final: %+v", tasks[0])
	}
	state, err := store.BatchProgress(ctx, "verify")
	if err != nil || !state.Unknown {
		t.Fatalf("unverified target missing from batch progress: %+v, %v", state, err)
	}
	if claimed, err := store.ClaimBatchWave(ctx, "verify", 2, 1, 1); err != nil || claimed {
		t.Fatalf("unverified task allowed next wave: %v, %v", claimed, err)
	}
	if err := store.ResolveReleaseTask(ctx, &tasks[0], "verified", "started"); err == nil {
		t.Fatal("confirmed container startup without a health check let the batch progress")
	}
	if err := store.ResolveReleaseTask(ctx, &tasks[0], "verified", "healthy"); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimBatchWave(ctx, "verify", 2, 1, 1); err != nil || !claimed {
		t.Fatalf("verified health did not allow next wave: %v, %v", claimed, err)
	}
}

func TestBatchKeepsHostIdentityBeforeDeployment(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	host, err := store.AddHost(ctx, Host{Name: "Target"})
	if err != nil {
		t.Fatal(err)
	}
	legacy := []ReleaseTask{{Result: "healthy"}}
	if err := store.CreateBatchTasks(ctx, "legacy", 1, legacy); err != nil {
		t.Fatal(err)
	}
	if err := store.SetReleaseRemote(ctx, legacy[0].ID, host, "qa", "/release/legacy"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Execute(ctx, "ALTER TABLE release_batch_targets DROP COLUMN host_id"); err != nil {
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
	tasks := []ReleaseTask{{HostID: host.ID, Result: "pending", Phase: "queued"}}
	if err := store.CreateBatchTasks(ctx, "target-bound", 1, tasks); err != nil {
		t.Fatal(err)
	}
	history, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(history) != 2 || history[0].HostID != host.ID || history[1].HostID != host.ID {
		t.Fatalf("expected queued and legacy host identities in history: %+v, %v", history, err)
	}
	if err := store.DeleteHost(ctx, host.ID); err == nil {
		t.Fatal("deleted a host with a queued target")
	}
	if err := store.SetReleaseRemote(ctx, tasks[0].ID, Host{ID: host.ID + 1}, "qa", "/release/wrong"); err == nil {
		t.Fatal("attached a different host to the queued task")
	}
	if err := store.StopBatch(ctx, "target-bound"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteHost(ctx, host.ID); err != nil {
		t.Fatal(err)
	}
	details, err := store.ReadReleaseDetails(ctx, tasks[0].ID)
	if err != nil || len(details) != 1 || details[0].HostID != host.ID || details[0].Result != "canceled" {
		t.Fatalf("expected the canceled task to retain its original host: %+v, %v", details, err)
	}
}

func TestReleaseTimingPersistsWithFinalResult(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{Result: "running", Phase: "building"})
	if err != nil || task.StartedMS == 0 {
		t.Fatalf("task creation did not record a start: %v", err)
	}
	task.Phase, task.Result = "verifying", "healthy"
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ReadReleaseTasks(ctx)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("could not read completed task: %v", err)
	}
	if task.FinishedMS < task.StartedMS || tasks[0].StartedMS != task.StartedMS || tasks[0].FinishedMS != task.FinishedMS {
		t.Fatal("completed task and stored timing differ")
	}
	events, err := store.ReadReleaseEvents(ctx, task.ID)
	if err != nil || len(events) != 2 {
		t.Fatalf("expected one event per transition, got %d: %v", len(events), err)
	}
	if events[0].Phase != "building" || events[0].Result != "running" || events[0].RecordedAt == "" ||
		events[1].Phase != "verifying" || events[1].Result != "healthy" || events[1].RecordedAt == "" {
		t.Fatalf("unexpected release events: %+v", events)
	}
}

func TestReviewedBatchRejectsStaleBindingsAndWrongOrder(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project, err := store.ImportProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, name := range []string{"first", "second", "third"} {
		host, err := store.AddHost(ctx, Host{Name: name, Address: name + ".invalid"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, host.ID)
	}
	if err := store.SaveProjectTargets(ctx, project.ID, ids); err != nil {
		t.Fatal(err)
	}
	tasks := []ReleaseTask{{HostID: ids[0], ProjectID: project.ID, Host: "first", Result: "failed"}, {HostID: ids[2], ProjectID: project.ID, Host: "third", Result: "healthy"}}
	if err := store.CreateReviewedBatch(ctx, "stale", 1, tasks, []int64{ids[0], ids[2]}); err == nil {
		t.Fatal("stale bindings accepted")
	}
	if err := store.CreateReviewedBatch(ctx, "wrong", 1, []ReleaseTask{tasks[1], tasks[0]}, ids); err == nil {
		t.Fatal("wrong order accepted")
	}
	if err := store.CreateReviewedBatch(ctx, "correct", 1, tasks, ids); err != nil {
		t.Fatal(err)
	}
	rows, total, err := store.ReadHistoryPage(ctx, "first", "failed", 0, 20)
	if err != nil || total != 1 || len(rows) != 2 || rows[1].HostID != ids[0] || rows[1].Position != 1 || rows[0].Position != 2 {
		t.Fatalf("incomplete history: %v %d %v", err, total, rows)
	}
	if _, total, err = store.ReadHistoryPage(ctx, "", "", 0, 20); err != nil || total != 1 {
		t.Fatalf("unexpected batch count: %d %v", total, err)
	}
}

func TestReleaseResultsKeepAllHostsInLargeBatch(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	batch := make([]ReleaseTask, 51)
	if err := store.CreateBatchTasks(ctx, "large-batch", 1, batch); err != nil {
		t.Fatal(err)
	}
	results, err := store.ReadBatchResults(ctx, "large-batch")
	if err != nil || len(results) != len(batch) || results[0].ID != batch[0].ID || results[50].ID != batch[50].ID {
		t.Fatalf("lost the first host after refreshing batch results: %d targets, %v", len(results), err)
	}
}

func TestGlobalReleaseHistoryKeepsBatchAtRecordLimit(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	batch := []ReleaseTask{{ProjectID: 1}, {ProjectID: 1}}
	if err := store.CreateBatchTasks(ctx, "at-limit", 1, batch); err != nil {
		t.Fatal(err)
	}
	for range 49 {
		if _, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 2}); err != nil {
			t.Fatal(err)
		}
	}
	history, err := store.ReadReleaseHistory(ctx)
	if err != nil || len(history) != 51 || history[49].ID != batch[1].ID || history[50].ID != batch[0].ID {
		t.Fatalf("global history split the batch at the record limit: %d targets, %v", len(history), err)
	}
	if _, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 2}); err != nil {
		t.Fatal(err)
	}
	history, total, err := store.ReadHistoryPage(ctx, "", "", 2, 20)
	if err != nil || total != 51 || len(history) != 12 || history[11].ID != batch[0].ID {
		t.Fatalf("last page: %d rows, total %d: %v", len(history), total, err)
	}
}

func TestLatestProjectReleasesKeepsOlderProjectsAndCompleteBatches(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	add := func(project int64, phase, result string) ReleaseTask {
		t.Helper()
		task, err := store.CreateReleaseTask(ctx, ReleaseTask{
			ProjectID: project, Project: "same name", Phase: phase, Result: result,
		})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	older := add(1, "health-check", "failed")
	add(2, "health-check", "failed")
	batch := []ReleaseTask{
		{ProjectID: 2, Phase: "health-check", Result: "failed"},
		{ProjectID: 2, Phase: "verified", Result: "healthy"},
	}
	if err := store.CreateBatchTasks(ctx, "latest-batch", 1, batch); err != nil {
		t.Fatal(err)
	}
	add(2, "cleanup", "cleaned")
	var newest ReleaseTask
	for range 51 {
		newest = add(3, "verified", "healthy")
	}
	tasks, err := store.ReadLatestProjectReleases(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, task := range tasks {
		got = append(got, task.ID)
	}
	if want := []int64{newest.ID, batch[1].ID, batch[0].ID, older.ID}; !slices.Equal(got, want) {
		t.Fatalf("latest releases = %v, want %v", got, want)
	}
}

func TestGlobalReleaseHistoryKeepsOlderUnfinishedRecords(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	create := func(result string) ReleaseTask {
		t.Helper()
		task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 1, Result: result})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	cleanup := create("healthy")
	if err := store.BeginCleanup(ctx, cleanup.ID); err != nil {
		t.Fatal(err)
	}
	completed := create("healthy")
	batch := []ReleaseTask{{ProjectID: 1, Result: "unknown"}, {ProjectID: 1, Result: "healthy"}}
	if err := store.CreateBatchTasks(ctx, "older-batch", 1, batch); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		create("healthy")
	}
	history, err := store.ReadReleaseHistory(ctx)
	if err != nil || len(history) != 53 ||
		history[50].ID != batch[1].ID || history[51].ID != batch[0].ID || history[52].ID != cleanup.ID {
		t.Fatalf("history omitted an unfinished release or split its batch: %d tasks, %v", len(history), err)
	}
	if slices.ContainsFunc(history, func(task ReleaseTask) bool { return task.ID == completed.ID }) {
		t.Fatal("older completed release exceeded the history limit")
	}
	if err := store.ResolveReleaseTask(ctx, &batch[0], "verified", "healthy"); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishCleanup(ctx, cleanup.ID); err != nil {
		t.Fatal(err)
	}
	history, err = store.ReadReleaseHistory(ctx)
	if err != nil || len(history) != 50 {
		t.Fatalf("history retained older records after resolution: %d tasks, %v", len(history), err)
	}
}

func TestProjectReleasePageIncludesRecordsOutsideRecentTasks(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	batch := []ReleaseTask{{ProjectID: 1}, {ProjectID: 1}}
	if err := store.CreateBatchTasks(ctx, "old-batch", 1, batch); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if _, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 1}); err != nil {
			t.Fatal(err)
		}
	}
	for range 51 {
		if _, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: 2}); err != nil {
			t.Fatal(err)
		}
	}
	first, total, err := store.ReadProjectReleasePage(ctx, 1, 0, 20)
	if err != nil || total != 21 || len(first) != 20 {
		t.Fatalf("first page has %d tasks and %d records: %v", len(first), total, err)
	}
	for _, task := range first {
		if task.ProjectID != 1 || task.BatchID != "" {
			t.Fatalf("unexpected task on first page: %+v", task)
		}
	}
	second, _, err := store.ReadProjectReleasePage(ctx, 1, 1, 20)
	if err != nil || len(second) != 2 || second[0].ID != batch[1].ID || second[1].ID != batch[0].ID {
		t.Fatalf("second page did not keep the complete batch: %+v, %v", second, err)
	}
	details, err := store.ReadReleaseDetails(ctx, batch[1].ID)
	if err != nil || len(details) != 2 || details[0].ID != batch[0].ID || details[1].ID != batch[1].ID {
		t.Fatalf("batch details did not preserve target order: %+v, %v", details, err)
	}
}

func TestInterruptedReleaseIsRetainedOnRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{
		ProjectID: 42, Project: "release fixture", Host: "test", Platform: "linux/amd64",
		Tag: "v1", Images: []string{"example/test:v1"}, Phase: "exporting", Result: "running",
	})
	if closeErr := store.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks, err := store.LoadReleaseTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].ID != task.ID || tasks[0].Phase != "exporting" ||
		tasks[0].Result != "canceled" || !slices.Equal(tasks[0].Images, task.Images) {
		t.Fatalf("unexpected recovered task: %+v", tasks)
	}
	task.Result = "archive-ready"
	if err := store.UpdateReleaseTask(ctx, &task); err == nil {
		t.Fatal("finished worker overwrote the recovered status")
	}
}

func TestRestartRecoveryKeepsRemoteWorkAwaitingVerification(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cases := []struct{ phase, before, after string }{
		{"building", "running", "canceled"},
		{"batch-health", "unknown", "canceled"},
		{"exporting", "unknown", "canceled"},
		{"connecting", "running", "canceled"},
		{"queued", "pending", "canceled"},
		{"uploading", "running", "unknown"},
		{"loading", "running", "unknown"},
		{"deploying", "running", "unknown"},
		{"verifying", "unknown", "unknown"},
		{"rollback", "running", "unknown"},
		{"building", "failed", "failed"},
	}
	expected := make(map[int64]string, len(cases))
	for _, tc := range cases {
		task, err := store.CreateReleaseTask(ctx, ReleaseTask{Phase: tc.phase, Result: tc.before})
		if err != nil {
			t.Fatal(err)
		}
		expected[task.ID] = tc.after
	}
	finished := make(map[int64]int64, len(cases))
	for pass := range 2 {
		history, err := store.LoadReleaseTasks(ctx)
		if err != nil || len(history) != len(cases) {
			t.Fatalf("read recovered history: %+v, %v", history, err)
		}
		for _, task := range history {
			if task.Result != expected[task.ID] {
				t.Errorf("unexpected recovery for %s: %+v", task.Phase, task)
			}
			if task.Result == "canceled" {
				if task.FinishedMS == 0 || task.FinishedMS < task.StartedMS {
					t.Errorf("missing completion time for canceled %s task: %+v", task.Phase, task)
				}
			} else if task.FinishedMS != 0 {
				t.Errorf("unexpected completion time for %s task: %+v", task.Result, task)
			}
			if pass == 0 {
				finished[task.ID] = task.FinishedMS
			} else if task.FinishedMS != finished[task.ID] {
				t.Errorf("repeated recovery changed the completion time of task %d", task.ID)
			}
		}
	}
}

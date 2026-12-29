package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type batchTarget struct {
	Host  localstate.Host
	Check releaseCheck
}

func batchAcceptanceEnabled() bool {
	return os.Getenv("DEVINGPANEL_BATCH_ACCEPTANCE") == "1"
}

func reviewReady(review *releaseReview) bool {
	if review == nil || review.check.phase != "ready" {
		return false
	}
	return (!review.mixed || batchAcceptanceEnabled()) && !slices.ContainsFunc(review.batch, func(target batchTarget) bool {
		return target.Check.phase != "ready"
	})
}

func (a *App) runBatch(store *localstate.Store, project localstate.Project, review *releaseReview) {
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
	defer cancel()
	manifest, reason := refreshBuildInputs(ctx, store, project, review)
	if reason != "" {
		a.finishReleaseReview(nil, reason)
		return
	}
	for _, target := range review.batch[1:] {
		targetReview := *review
		targetReview.host, targetReview.check = target.Host, target.Check
		if _, reason := refreshBuildInputs(ctx, store, project, &targetReview); reason != "" {
			a.finishReleaseReview(nil, reason)
			return
		}
	}
	batchID := rand.Text()
	tasks := make([]localstate.ReleaseTask, 0, len(review.batch))
	defer a.finishBatch(store, batchID, true)
	for _, target := range review.batch {
		tasks = append(tasks, localstate.ReleaseTask{
			ProjectID: project.ID, HostID: target.Host.ID, Project: manifest.Name, Host: environmentHostLabel(target.Host),
			Tag: review.tag, Platform: target.Check.platform, Images: target.Check.images,
			OmittedHosts: review.omittedHosts,
			RegistryRef:  review.registry.CredentialRef,
			CreatedAt:    time.Now().Format(time.DateTime), Phase: "queued", Result: "pending",
		})
	}
	if err := store.CreateReviewedBatch(ctx, batchID, review.parallelism, tasks, review.boundIDs); err != nil {
		mygo.RunOnMain(func() { a.release.message.Set("database") })
		return
	}
	key, keyErr := batchInputKey()
	if keyErr == nil {
		defer clear(key)
		ids, err := store.ProjectTargets(ctx, project.ID)
		if err != nil {
			mygo.RunOnMain(func() { a.release.message.Set("database") })
			return
		}
		for i, task := range tasks {
			digest, err := batchInputDigest(key, project, task, review.source, review.commit, ids, review.batch[i])
			if err != nil || store.SaveBatchInputs(ctx, task.ID, digest, review.commit) != nil {
				mygo.RunOnMain(func() { a.release.message.Set("database") })
				return
			}
		}
	}
	for _, task := range tasks {
		mygo.RunOnMain(func() { a.replaceReleaseTask(task) })
	}
	endTarget := func(task localstate.ReleaseTask, reason string) bool {
		return a.finishBatchTarget(store, task, reason)
	}
	buildOwners := make(map[int64]bool)
	for _, index := range firstTargetPerPlatform(tasks) {
		task := tasks[index]
		reused := review.batch[index].Check.reused
		phase := "building"
		if len(reused) == len(task.Images) {
			phase = "exporting"
		}
		if err := store.StartBatchTarget(ctx, task.ID, phase); err != nil {
			if !errors.Is(err, localstate.ErrBatchTargetCanceled) {
				mygo.RunOnMain(func() { a.release.message.Set("database") })
			}
			return
		}
		buildOwners[task.ID] = true
		task.Phase, task.Result = phase, "running"
		a.showBuild(task)
		if err := buildImages(ctx, project.Directory, manifest, task, reused, releaseBuildCommand(store, task.ID)); err != nil {
			task.Result = outcome(ctx)
			endTarget(task, "")
			failBuildOwners(store, tasks, buildOwners, task.ID)
			return
		}
		if !imagesHaveHealthChecks(ctx, task.Images) {
			task.Phase, task.Result = "batch-health", outcome(ctx)
			endTarget(task, "")
			failBuildOwners(store, tasks, buildOwners, task.ID)
			return
		}
		archive, err := exportImages(ctx, task.Images)
		if err != nil {
			task.Phase, task.Result = "exporting", outcome(ctx)
			endTarget(task, "")
			failBuildOwners(store, tasks, buildOwners, task.ID)
			return
		}
		digest, err := archiveDigest(archive)
		if err != nil {
			task.Phase, task.Result = "exporting", "failed"
			endTarget(task, "")
			failBuildOwners(store, tasks, buildOwners, task.ID)
			return
		}
		if task.RegistryRef != "" {
			task.Archive = archive
			if !a.remotePhase(ctx, store, &task, "registry-push") {
				return
			}
			if err := pushRegistryImages(ctx, store, review.registry, task.Images); err != nil {
				task.Phase, task.Result = registryPushOutcome(err)
				endTarget(task, "")
				failBuildOwners(store, tasks, buildOwners, task.ID)
				return
			}
		}
		if err := store.StageBatchArtifact(ctx, task.ID, localstate.BatchArchive{Path: archive, Digest: digest}); err != nil {
			mygo.RunOnMain(func() { a.release.message.Set("database") })
			failBuildOwners(store, tasks, buildOwners, 0)
			return
		}
	}
	a.deployBatch(ctx, store, project, batchID, tasks, review.batch, review.parallelism, manifest, key)
}

func (a *App) finishBatch(store *localstate.Store, batchID string, cancelUnresumable bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var err error
	if cancelUnresumable && a.ctx.Err() == nil && batchID != "" {
		err = store.CancelUnresumableBatchTargets(ctx, batchID)
	}
	results, readErr := store.ReadBatchResults(ctx, batchID)
	mygo.RunOnMain(func() {
		a.release.batchWaiting.Set("")
		a.release.batchVerifying.Set("")
		a.release.batchRetry.Set(nil)
		a.release.batchRetrying.Set(false)
		if err == nil && readErr == nil {
			a.refreshBatchResults(batchID, results)
			if active := a.release.active.Get(); active != nil && active.BatchID == batchID && a.release.message.Get() == "" && a.release.rollbackMessage.Get() == "" {
				a.notifyReleaseResult(results)
			}
		} else {
			a.release.message.Set("database")
		}
		a.release.starting.Set(false)
		a.release.busy.Set(false)
	})
}

func (a *App) refreshBatchResults(batchID string, results []localstate.ReleaseTask) {
	active := a.release.active.Get()
	if active != nil && active.BatchID == batchID {
		for _, task := range results {
			if task.ID == active.ID {
				a.release.active.Set(&task)
				break
			}
		}
	} else if active != nil && active.BatchID != "" {
		for _, task := range a.release.tasks.Get() {
			if task.BatchID == active.BatchID {
				results = append(results, task)
			}
		}
	}
	a.release.tasks.Set(results)
}

func (a *App) finishBatchTarget(store *localstate.Store, task localstate.ReleaseTask, reason string) bool {
	databaseContext, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if reason != "" || store.UpdateReleaseTask(databaseContext, &task) != nil {
		mygo.RunOnMain(func() { a.release.message.Set("database") })
		return false
	}
	a.showBuild(task)
	return task.Result == "healthy" || task.Result == "failed" || task.Result == "unknown"
}

func (a *App) deployBatch(ctx context.Context, store *localstate.Store, project localstate.Project, batchID string,
	tasks []localstate.ReleaseTask, targets []batchTarget, parallelism int, manifest projectconfig.Manifest, key []byte) {
	endTarget := func(task localstate.ReleaseTask, reason string) bool {
		return a.finishBatchTarget(store, task, reason)
	}
	archives := make(map[string]localstate.BatchArchive)
	for _, index := range firstTargetPerPlatform(tasks) {
		platform := tasks[index].Platform
		archive, err := store.BatchArtifact(ctx, batchID, platform)
		if err != nil {
			mygo.RunOnMain(func() { a.release.message.Set("database") })
			return
		}
		archives[platform] = archive
	}
	retries := make(chan localstate.ReleaseTask, 1)
	mygo.RunOnMain(func() { a.release.batchRetry.Set(retries) })
	retry := func(task localstate.ReleaseTask) bool {
		if task.BatchID != batchID || task.Position < 1 || task.Position > int64(len(tasks)) ||
			tasks[task.Position-1].ID != task.ID {
			return false
		}
		target := targets[task.Position-1]
		if key != nil && !batchInputsMatch(ctx, store, key, project, task, target) {
			mygo.RunOnMain(func() { a.release.message.Set("batch-inputs-changed") })
			return true
		}
		return a.retryBatchTarget(ctx, store, task, target, manifest, archives[task.Platform], endTarget)
	}
	complete := runBatchWaves(ctx, len(tasks), parallelism, func(offset, size int) bool {
		pending := 0
		for _, task := range tasks[offset : offset+size] {
			if task.Result == "pending" {
				pending++
			}
		}
		return pending == 0 || a.awaitBatchProgress(ctx, store, batchID, offset+1, size, pending, retries, retry)
	}, func(index int) bool {
		task := tasks[index]
		if task.Result != "pending" {
			return true
		}
		archive := archives[task.Platform]
		task.Result, task.Archive = "running", archive.Path
		target := targets[index]
		if key != nil && !batchInputsMatch(ctx, store, key, project, task, target) {
			task.Phase, task.Result = "batch-inputs-changed", "failed"
			return endTarget(task, "")
		}
		if !a.deployPhase(ctx, store, &task, func(task localstate.ReleaseTask, reason string) { endTarget(task, reason) }, "connecting") {
			return false
		}
		proceed := false
		a.deployArchive(ctx, store, task, target.Host, manifest, target.Check, archive.Digest,
			func(task localstate.ReleaseTask, reason string) { proceed = endTarget(task, reason) })
		return proceed
	})
	if complete {
		a.awaitBatchProgress(ctx, store, batchID, 0, 0, 0, retries, retry)
	}
}

func firstTargetPerPlatform(tasks []localstate.ReleaseTask) []int {
	seen := make(map[string]bool)
	var indexes []int
	for index, task := range tasks {
		if !seen[task.Platform] {
			indexes = append(indexes, index)
			seen[task.Platform] = true
		}
	}
	return indexes
}

func failBuildOwners(store *localstate.Store, tasks []localstate.ReleaseTask, owners map[int64]bool, failed int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, task := range tasks {
		if owners[task.ID] && task.ID != failed {
			_ = store.CancelBatchBuild(ctx, task.ID)
		}
	}
}

func imagesHaveHealthChecks(ctx context.Context, images []string) bool {
	for _, image := range images {
		data, err := dockerOutput(ctx, "", "image", "inspect", "--format", "{{json .Config.Healthcheck}}", "--", image)
		var health struct{ Test []string }
		if err != nil || json.Unmarshal(data, &health) != nil || len(health.Test) < 2 || health.Test[0] == "NONE" {
			return false
		}
	}
	return true
}

func runBatchWaves(ctx context.Context, count, parallelism int, prepare func(int, int) bool, run func(int) bool) bool {
	parallelism = max(1, parallelism)
	for offset := 0; offset < count && ctx.Err() == nil; offset += parallelism {
		size := min(parallelism, count-offset)
		if !prepare(offset, size) {
			return false
		}
		results := make(chan bool, size)
		for index := offset; index < offset+size; index++ {
			go func() { results <- run(index) }()
		}
		proceed := true
		for range size {
			if !<-results {
				proceed = false
			}
		}
		if !proceed {
			return false
		}
	}
	return ctx.Err() == nil
}

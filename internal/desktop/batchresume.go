package desktop

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (a *App) resumeBatch(task localstate.ReleaseTask) {
	if !task.CanResumeBatch || a.store == nil ||
		a.releaseWorkInProgress() || a.projects.busy.Get() || a.hosts.form.Get() != nil {
		return
	}
	a.release.busy.Set(true)
	a.release.message.Set("")
	a.release.rollbackMessage.Set("")
	store := a.store
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
		defer cancel()
		defer a.finishBatch(store, task.BatchID, false)
		tasks, err := store.ReadReleaseDetails(ctx, task.ID)
		if err != nil {
			mygo.RunOnMain(func() { a.release.rollbackMessage.Set("database") })
			return
		}
		if !slices.ContainsFunc(tasks, func(target localstate.ReleaseTask) bool { return target.ID == task.ID && target.CanResumeBatch }) {
			return
		}
		key, err := mygo.Secrets.Get(batchInputKeyRef)
		defer clear(key)
		if err != nil || len(key) != 32 {
			mygo.RunOnMain(func() { a.release.rollbackMessage.Set("batch-inputs-changed") })
			return
		}
		project, manifest, targets, reason := prepareBatchResume(ctx, store, key, tasks)
		if reason != "" {
			mygo.RunOnMain(func() { a.release.rollbackMessage.Set(reason) })
			return
		}
		mygo.RunOnMain(func() {
			for _, target := range tasks {
				a.replaceReleaseTask(target)
			}
			a.release.active.Set(&task)
			a.release.openReleaseLog.Set(task.ID)
			a.release.history.Set(false)
			a.release.step.Set(releaseResultStep)
		})
		a.deployBatch(ctx, store, project, task.BatchID, tasks, targets, int(task.Parallelism), manifest, key)
	}()
}

func prepareBatchResume(ctx context.Context, store *localstate.Store, key []byte, tasks []localstate.ReleaseTask) (localstate.Project, projectconfig.Manifest, []batchTarget, string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var project localstate.Project
	var manifest projectconfig.Manifest
	projects, err := store.Projects(ctx)
	if err != nil {
		return project, manifest, nil, "database"
	}
	index := slices.IndexFunc(projects, func(project localstate.Project) bool { return project.ID == tasks[0].ProjectID })
	if index < 0 {
		return project, manifest, nil, "batch-inputs-changed"
	}
	project = projects[index]
	manifest, _, err = projectconfig.LoadFile(project.Directory, project.ManifestFile())
	if err != nil {
		return project, manifest, nil, "batch-inputs-changed"
	}
	// 可续传归档只来自单独发布的 Compose，恢复时跳过未选中的应用。
	if len(manifest.Builds) == 0 {
		return project, manifest, nil, "batch-inputs-changed"
	}
	manifest.Components, manifest.DockerIndex = nil, 0
	hosts, err := store.Hosts(ctx)
	if err != nil {
		return project, manifest, nil, "database"
	}
	mixed := len(firstTargetPerPlatform(tasks)) > 1
	targets := make([]batchTarget, len(tasks))
	for i, task := range tasks {
		if task.Result == "healthy" || task.Result == "skipped" || task.Result == "canceled" {
			continue
		}
		superseded, err := store.BatchTargetSuperseded(ctx, task)
		if err != nil {
			return project, manifest, nil, "database"
		}
		if superseded {
			return project, manifest, nil, "retry-version"
		}
		index := slices.IndexFunc(hosts, func(host localstate.Host) bool { return host.ID == task.HostID })
		if index < 0 {
			return project, manifest, nil, "batch-inputs-changed"
		}
		host := hosts[index]
		check := checkRelease(ctx, store, project, manifest, host, task.Tag, mixed)
		if check.status == hostcheck.ComposeIncompatible {
			return project, manifest, nil, string(check.status)
		}
		if check.phase != "ready" {
			return project, manifest, nil, check.phase
		}
		targets[i] = batchTarget{Host: host, Check: check}
		if !batchInputsMatch(ctx, store, key, project, task, targets[i]) {
			return project, manifest, nil, "batch-inputs-changed"
		}
	}
	for _, i := range firstTargetPerPlatform(tasks) {
		task := tasks[i]
		archive, err := store.BatchArtifact(ctx, task.BatchID, task.Platform)
		if err != nil || archive.Digest == "" {
			return project, manifest, nil, "archive-changed"
		}
		digest, err := archiveDigest(archive.Path)
		if err != nil || digest != archive.Digest {
			return project, manifest, nil, "archive-changed"
		}
	}
	return project, manifest, targets, ""
}

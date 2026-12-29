package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type builtApplications struct {
	packages map[string]componentBundle
	docker   localstate.BatchArchive
	imageIDs map[string]string
}

func (a *App) runApplications(store *localstate.Store, p localstate.Project, r *releaseReview, auto bool) {
	ctx, cancel := context.WithTimeout(a.ctx, 60*time.Minute)
	defer cancel()
	targets := r.batch
	if len(targets) == 0 {
		targets = []batchTarget{{Host: r.host, Check: r.check}}
	}
	var m projectconfig.Manifest
	tasks := make([]localstate.ReleaseTask, len(targets))
	for i, t := range targets {
		review := *r
		review.host = t.Host
		review.check = t.Check
		var issue string
		m, issue = refreshBuildInputs(ctx, store, p, &review)
		if issue != "" {
			a.finishReleaseReview(nil, issue)
			return
		}
		if pending, err := store.PendingDeployment(ctx, p.ID, t.Host.ID); err != nil || pending {
			a.finishReleaseReview(nil, "component-pending")
			return
		}
		tasks[i] = localstate.ReleaseTask{
			MCPRequestID: r.mcpRequestID,
			ProjectID:    p.ID, Project: m.Name, HostID: t.Host.ID, Host: environmentHostLabel(t.Host),
			Platform: t.Check.platform, Tag: r.tag, Images: t.Check.images, OmittedHosts: r.omittedHosts,
			CreatedAt: time.Now().Format(time.DateTime), Phase: "queued", Result: "pending",
			ComponentHostKey: t.Host.Fingerprint,
		}
	}
	id := rand.Text()
	if store.CreateReviewedBatch(ctx, id, r.parallelism, tasks, r.boundIDs) != nil {
		a.finishReleaseReview(nil, "database")
		return
	}
	defer a.finishBatch(store, id, true)
	cache := newBuildCache()
	defer cache.close()
	builds := map[string]builtApplications{}
	for _, task := range tasks {
		mygo.RunOnMain(func() { a.replaceReleaseTask(task) })
	}
	allEnv := make(map[string]string)
	for _, t := range targets {
		maps.Copy(allEnv, t.Check.environment)
	}
	envRedact := environmentRedactor(allEnv)
	for _, i := range firstTargetPerPlatform(tasks) {
		task := tasks[i]
		if store.StartBatchTarget(ctx, task.ID, "building") != nil {
			return
		}
		task.Phase, task.Result = "building", "running"
		task.Components = plannedVersions(m)
		if store.SaveComponents(ctx, task) != nil {
			task.Result = "failed"
			a.finishBatchTarget(store, task, "")
			return
		}
		a.showBuild(task)
		record := func(line string) { _ = store.AppendDockerBuildEvent(ctx, task.ID, line) }
		built := builtApplications{packages: map[string]componentBundle{}}
		fail := func(phase string) { task.Phase = phase; task.Result = "failed"; a.finishBatchTarget(store, task, "") }
		name, err := cache.buildAll(ctx, p.Directory, m.Components, task.Platform, built.packages, envRedact, record)
		if err != nil {
			idx := slices.IndexFunc(task.Components, func(v localstate.ComponentVersion) bool { return v.Name == name })
			componentState(ctx, store, &task, idx, "build-failed")
			record(name + " · " + err.Error())
			fail("building")
			return
		}
		if len(m.Builds) > 0 {
			if err := buildImages(ctx, p.Directory, m, task, targets[i].Check.reused, r.imageBuildCommand(store, task.ID)); err != nil {
				componentState(ctx, store, &task, m.DockerIndex, "build-failed")
				fail("building")
				return
			}
			if !imagesHaveHealthChecks(ctx, task.Images) {
				componentState(ctx, store, &task, m.DockerIndex, "build-failed")
				fail("batch-health")
				return
			}
			file, err := exportImages(ctx, task.Images)
			if err != nil {
				fail("exporting")
				return
			}
			defer discardUnusedExport(store, file)
			digest, err := archiveDigest(file)
			if err != nil {
				fail("exporting")
				return
			}
			built.docker = localstate.BatchArchive{Path: file, Digest: digest}
			built.imageIDs = make(map[string]string)
			ids, err := releaseArchiveImageIDs(file, task.Images)
			if err != nil {
				fail("archive-changed")
				return
			}
			for _, image := range task.Images {
				out, err := dockerOutput(ctx, "", imageTagQuery(image)...)
				id := strings.TrimSpace(string(out))
				if err != nil || !slices.Contains(ids[image], id) {
					fail("local-image-changed")
					return
				}
				built.imageIDs[image] = id
			}
		}
		builds[task.Platform] = built
		if store.ReadyAfterBuild(ctx, task.ID) != nil {
			_ = store.CancelBatchBuild(context.WithoutCancel(ctx), task.ID)
			return
		}
		task.Phase, task.Result = "queued", "pending"
		tasks[i] = task
		mygo.RunOnMain(func() { a.replaceReleaseTask(task) })
	}
	complete := runBatchWaves(ctx, len(tasks), r.parallelism, func(offset, size int) bool {
		return a.awaitBatchProgress(ctx, store, id, offset+1, size, size, nil, nil)
	}, func(i int) bool {
		task := tasks[i]
		target := targets[i]

		task.Phase, task.Result = "connecting", "running"
		if len(task.Components) == 0 {
			task.Components = plannedVersions(m)
		}
		built := builds[task.Platform]
		if store.SaveComponents(ctx, task) != nil {
			task.Result = "failed"
			a.finishBatchTarget(store, task, "")
			return false
		}
		a.showBuild(task)
		review := *r
		review.host = target.Host
		review.check = target.Check
		// 构建完成后用归档对应的镜像 ID 复查本地标签。部署仍按预检时的复用清单执行。
		review.check.reused = built.imageIDs
		if _, issue := refreshBuildInputs(ctx, store, p, &review); issue != "" {
			task.Phase, task.Result = issue, "failed"
			a.finishBatchTarget(store, task, "")
			return false
		}
		a.deployApplications(ctx, store, &task, target, m, built, auto)
		return a.finishBatchTarget(store, task, "")
	})
	if complete && len(tasks) > 1 {
		if state, err := store.BatchProgress(ctx, id); err == nil && !state.Failed && !state.Unknown && state.UndoUntilMS > time.Now().UnixMilli() {
			a.awaitBatchProgress(ctx, store, id, 0, 0, 0, nil, nil)
		}
	}
}

// 混合批次在导出后可能被终止，多个目标还可能共用同一归档。
// 只回收本次导出、且批次结束后仍无任务引用的文件。数据库不可用时保留。
func discardUnusedExport(store *localstate.Store, file string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	used, err := store.ArchiveUsedByAnotherRelease(ctx, file, 0)
	if err == nil && !used {
		_ = os.Remove(file)
	}
}

func plannedVersions(m projectconfig.Manifest) []localstate.ComponentVersion {
	var rows []localstate.ComponentVersion
	for _, c := range m.Components {
		rows = append(rows, localstate.ComponentVersion{Name: c.Name, Kind: c.Kind, Directory: c.Directory, Unit: c.Unit, Health: c.Health, Timeout: c.Seconds(), Version: strings.ToLower(rand.Text()), State: "queued"})
	}
	if len(m.Builds) > 0 {
		rows = slices.Insert(rows, m.DockerIndex, localstate.ComponentVersion{Name: "compose", Kind: "compose", State: "queued"})
	}
	return rows
}

func componentState(ctx context.Context, store *localstate.Store, t *localstate.ReleaseTask, index int, state string) bool {
	t.Components = slices.Clone(t.Components)
	t.Components[index].State = state
	_ = store.AppendDockerBuildEvent(ctx, t.ID, t.Components[index].Name+" · "+state)
	return store.SaveComponents(ctx, *t) == nil
}

var (
	errPreviousCurrentInvalid = errors.New("invalid current link")
	errPreviousHistoryRead    = errors.New("cannot read component history")
	errPreviousModified       = errors.New("active version files changed")
	errPreviousConfigMismatch = errors.New("active version config mismatch")
	errPreviousUnknownHistory = errors.New("active version not in local history")
)

func resolvePreviousApplication(ctx context.Context, client *ssh.Client, store *localstate.Store, t localstate.ReleaseTask, v localstate.ComponentVersion) (localstate.ComponentVersion, string, error) {
	previous, err := currentVersion(client, v.Directory)
	if err != nil {
		return localstate.ComponentVersion{}, "", fmt.Errorf("%w: %v", errPreviousCurrentInvalid, err)
	}
	if previous == "" {
		return localstate.ComponentVersion{}, "", nil
	}
	history, err := store.ComponentHistory(ctx, t.ProjectID, t.HostID, v.Name)
	if err != nil {
		return localstate.ComponentVersion{}, previous, fmt.Errorf("%w: %v", errPreviousHistoryRead, err)
	}
	modified := false
	mismatch := false
	for _, task := range history {
		if task.ID == t.ID || task.ComponentHostKey != t.ComponentHostKey {
			continue
		}
		for _, old := range task.Components {
			if old.Name != v.Name || old.Version != previous {
				continue
			}
			if old.Unit != v.Unit || old.Directory != v.Directory {
				mismatch = true
				continue
			}
			if componentIntact(client, old) {
				return old, previous, nil
			}
			modified = true
		}
	}
	switch {
	case modified:
		return localstate.ComponentVersion{}, previous, fmt.Errorf("%w: %s", errPreviousModified, v.Name)
	case mismatch:
		return localstate.ComponentVersion{}, previous, fmt.Errorf("%w: %s", errPreviousConfigMismatch, v.Name)
	default:
		return localstate.ComponentVersion{}, previous, fmt.Errorf("%w: %s", errPreviousUnknownHistory, v.Name)
	}
}

func previousApplication(ctx context.Context, client *ssh.Client, store *localstate.Store, t localstate.ReleaseTask, v localstate.ComponentVersion) (localstate.ComponentVersion, error) {
	old, _, err := resolvePreviousApplication(ctx, client, store, t, v)
	return old, err
}

func (a *App) previousConflictDetail(err error, continuing bool) string {
	if continuing {
		switch {
		case errors.Is(err, errPreviousModified):
			return a.t(
				"远端旧版本目录的文件已有改动（例如程序直接向 current/app 写入了运行文件，建议将可变目录加入持久化目录 persist），将继续发布新版本；本次失败时不会自动回滚到该旧版本。",
				"Files in the previous remote release were modified (add mutable paths to persist to keep releases intact); proceeding with the new release without automatic rollback to that version.",
			)
		case errors.Is(err, errPreviousUnknownHistory):
			return a.t(
				"远端旧版本不在当前项目分组与主机的本机发布历史中（可能重加了主机、更换/移出过主机分组或换机未迁移历史），将继续发布新版本；本次失败时不会自动回滚到该旧版本。",
				"The previous remote release is not in local history for this project group and host; proceeding with the new release without automatic rollback to that version.",
			)
		}
	}
	switch {
	case errors.Is(err, errPreviousModified):
		return a.t(
			"远端当前版本目录的文件已被改动（例如程序直接向 current/app 写入了日志或数据，未加入持久化目录 persist），无法核对摘要。",
			"Files in the current remote release were modified and failed integrity verification.",
		)
	case errors.Is(err, errPreviousConfigMismatch):
		return a.t(
			"远端当前版本的服务名或部署目录与当前配置不一致，请核对组件配置或清理旧版本目录。",
			"The current remote release unit or directory does not match this component configuration.",
		)
	case errors.Is(err, errPreviousUnknownHistory):
		return a.t(
			"远端已存在旧版本，但不在当前项目分组与主机的本机发布历史中（可能重加了主机、更换/移出过主机分组或换机未迁移历史）；确认无需保留后请先清理远端 current 与 releases 目录。",
			"The current remote release is not recorded in local history for this project group and host.",
		)
	case errors.Is(err, errPreviousCurrentInvalid):
		return a.t(
			"无法读取或核对远端 current 链接，请检查部署目录权限与软链状态。",
			"Could not read or verify the remote current symlink.",
		)
	case errors.Is(err, errPreviousHistoryRead):
		return a.t(
			"无法读取本机发布历史记录，请稍后重试。",
			"Could not read local release history.",
		)
	default:
		return a.t(
			"无法核对远端原版本，请检查部署目录和本机发布历史。",
			"Could not verify the previous remote release.",
		)
	}
}

func previousDocker(ctx context.Context, store *localstate.Store, client *ssh.Client, t localstate.ReleaseTask, composeAPI hostcheck.ComposeAPI) (rollbackPlan, bool) {
	source, err := store.PreviousCompose(ctx, t.ProjectID, t.HostID, t.ID)
	if err != nil {
		return rollbackPlan{}, false
	}
	e, err := store.ReleaseEvidence(ctx, source.ID)
	if err != nil || e.Fingerprint != t.ComponentHostKey || checkDeploymentEvidence(client, e) != "healthy" {
		return rollbackPlan{}, false
	}
	files, err := store.ReleaseMaterials(ctx, source.ID)
	digest, digestErr := archiveDigest(source.Archive)
	if err != nil || digestErr != nil || digest != files.ArchiveDigest {
		return rollbackPlan{}, false
	}
	plan := rollbackPlan{evidence: e, materials: files}
	if validateRollbackRemote(client, &plan, source) != nil {
		return rollbackPlan{}, false
	}
	if composeAPI.Maximum != "" {
		plan.compose = slices.Insert(plan.compose, slices.Index(plan.compose, "docker"), "DOCKER_API_VERSION="+composeAPI.Maximum)
	}
	return plan, true
}

func (a *App) deployApplications(ctx context.Context, store *localstate.Store, task *localstate.ReleaseTask, target batchTarget, m projectconfig.Manifest, built builtApplications, auto bool) {
	h, check := target.Host, target.Check
	fail := func(phase, result string) { task.Phase, task.Result = phase, result }
	auth, err := hostAuth(h, "", hostKey{})
	if err != nil {
		fail("credentials", "failed")
		return
	}
	client, disconnect, _, err := connectSSHRoute(ctx, h, h.Fingerprint, auth, check.jumpHosts)
	if err != nil || client == nil {
		fail("connection", "failed")
		return
	}
	defer disconnect()
	if linuxPlatform(client) != task.Platform || !check.targetMatches(ctx, store, h) {
		fail("host-changed", "failed")
		return
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		fail("connection", "failed")
		return
	}
	defer files.Close()
	task.Phase = "uploading"
	if store.UpdateReleaseTask(ctx, task) != nil {
		fail("uploading", "unknown")
		return
	}
	a.showBuild(*task)
	defer a.clearUploadProgress(task.ID)
	old := make([]localstate.ComponentVersion, len(task.Components))
	var dockerOld rollbackPlan
	var hasDockerOld bool
	for index, v := range task.Components {
		if v.Kind == "compose" {
			if auto {
				dockerOld, hasDockerOld = previousDocker(ctx, store, client, *task, check.composeAPI)
			}
			continue
		}
		var previous string
		old[index], previous, err = resolvePreviousApplication(ctx, client, store, *task, v)
		if err != nil {
			if previous != "" && (errors.Is(err, errPreviousModified) || errors.Is(err, errPreviousUnknownHistory)) {
				// 归属核对仍由 checkRemoteComponent 与 switchComponent 执行；标记 unhealthy 防止失败时自动回滚到不可信旧版本。
				old[index] = localstate.ComponentVersion{Name: v.Name, Kind: v.Kind, Directory: v.Directory, Unit: v.Unit, Version: previous, State: "unhealthy"}
				_ = store.AppendDockerBuildEvent(ctx, task.ID, v.Name+" · "+a.previousConflictDetail(err, true))
			} else {
				_ = store.AppendDockerBuildEvent(ctx, task.ID, v.Name+" · "+a.previousConflictDetail(err, false))
				componentState(ctx, store, task, index, "conflict")
				fail("uploading", "failed")
				return
			}
		}
		if auto && old[index].Version != "" && (old[index].State != "healthy" || checkApplication(client, old[index]) != nil) {
			// 允许更新首次启动失败的版本，但不能把它作为自动恢复目标。
			old[index].State = "unhealthy"
		}
		c := m.Components[slices.IndexFunc(m.Components, func(c projectconfig.Component) bool { return c.Name == v.Name })]
		bundle := built.packages[v.Name]
		v.Digest = bundle.digest
		if err := uploadComponent(client, files, c, bundle, &v, check.environment, func(percent int) { a.setUploadProgress(task.ID, percent) }); err != nil {
			componentState(ctx, store, task, index, "upload-failed")
			fail("uploading", uploadOutcome(ctx, err))
			return
		}
		task.Components = slices.Clone(task.Components)
		task.Components[index] = v
		if !componentState(ctx, store, task, index, "staged") {
			fail("uploading", "failed")
			return
		}
	}
	// Compose 和普通组件都完成传输后，才按用户指定顺序逐个激活。
	var changed []int
	activate := func(t *localstate.ReleaseTask, from, to int) string {
		for i := from; i < to; i++ {
			v := t.Components[i]
			if !componentState(ctx, store, t, i, "activating") {
				return "unknown"
			}
			a.showBuild(*t)
			err := switchComponent(client, v, old[i].Version)
			if err == nil {
				changed = append(changed, i)
				err = waitForApplication(ctx, client, v)
			} else {
				now, readErr := currentVersion(client, v.Directory)
				if readErr != nil || now != v.Version && now != old[i].Version {
					componentState(ctx, store, t, i, "unknown")
					return "unknown"
				}
				if now == v.Version {
					changed = append(changed, i)
				}
			}
			if err != nil {
				result := remoteOutcome(ctx, err)
				componentState(ctx, store, t, i, result)
				return result
			}
			if !componentState(ctx, store, t, i, "healthy") {
				return "unknown"
			}
		}
		return ""
	}
	start := 0
	if len(m.Builds) > 0 {
		check.beforeCompose = func(t *localstate.ReleaseTask) string {
			if result := activate(t, 0, m.DockerIndex); result != "" {
				return result
			}
			if !componentState(ctx, store, t, m.DockerIndex, "activating") {
				return "unknown"
			}
			changed = append(changed, m.DockerIndex)
			return ""
		}
		// Docker 独立校验自己的归档和远端材料，原有部署链路仍负责镜像加载和健康检查。
		task.Phase = "connecting"
		if store.UpdateReleaseTask(ctx, task) != nil {
			fail("uploading", "unknown")
			return
		}
		task.Archive = built.docker.Path
		a.deployArchive(ctx, store, *task, h, m, check, built.docker.Digest, func(t localstate.ReleaseTask, reason string) {
			*task = t
			if reason != "" {
				fail("deploying", "unknown")
			}
		})
		if task.Components[m.DockerIndex].State == "activating" {
			if !componentState(ctx, store, task, m.DockerIndex, task.Result) {
				fail("deploying", "unknown")
			}
		} else if task.Result != "healthy" && task.Components[m.DockerIndex].State == "queued" {
			priorFailed := slices.ContainsFunc(task.Components[:m.DockerIndex], func(v localstate.ComponentVersion) bool {
				return slices.Contains([]string{"failed", "build-failed", "upload-failed", "conflict", "unknown", "restore-failed"}, v.State)
			})
			if !priorFailed {
				state := "failed"
				switch task.Phase {
				case "uploading", "loading", "archive-changed", "remote-image", "remote-tag-check", "connection", "credentials", "host-changed", "docker-changed":
					state = "upload-failed"
				}
				if !componentState(ctx, store, task, m.DockerIndex, state) {
					fail("deploying", "unknown")
				}
			}
		}
		start = m.DockerIndex + 1
	} else {
		task.Result = "healthy"
	}
	if task.Result == "healthy" {
		task.Phase, task.Result = "deploying", "running"
		if store.UpdateReleaseTask(ctx, task) != nil {
			fail("deploying", "unknown")
			return
		}
		result := activate(task, start, len(task.Components))
		if result == "" {
			fail("verifying", "healthy")
		} else {
			fail("deploying", result)
		}
	}
	restoreChangedComponents(ctx, store, task, auto, changed, old, hasDockerOld, func(i int) bool {
		v := task.Components[i]
		if v.Kind == "compose" {
			_, err := remoteCommand(client, append(slices.Clone(dockerOld.compose), "up", "-d", "--no-build", "--pull", "never", "--wait", "--wait-timeout", "60")...)
			return err == nil && checkDeploymentEvidence(client, dockerOld.evidence) == "healthy"
		}
		return switchComponent(client, old[i], v.Version) == nil && waitForApplication(ctx, client, old[i]) == nil
	})
	if task.Result == "failed" && !slices.ContainsFunc(task.Components, func(v localstate.ComponentVersion) bool { return v.Kind == "compose" && v.State == "healthy" }) {
		task.Archive = ""
	}
}

// 仅处理本机已切换的项。某项恢复失败时仍继续恢复先前的组件，整机留待核实。
func restoreChangedComponents(ctx context.Context, store *localstate.Store, task *localstate.ReleaseTask,
	auto bool, changed []int, old []localstate.ComponentVersion, hasDockerOld bool, restore func(int) bool) {
	if !auto || task.Result != "failed" {
		return
	}
	for _, i := range slices.Backward(changed) {
		compose := task.Components[i].Kind == "compose"
		state := "no-previous"
		if compose && hasDockerOld || !compose && old[i].Version != "" && old[i].State == "healthy" {
			state = "restore-failed"
			if restore(i) {
				state = "restored"
			}
		} else if task.Components[i].State == "healthy" {
			_ = store.AppendDockerBuildEvent(ctx, task.ID, task.Components[i].Name+" · no-previous")
			continue
		}
		if !componentState(ctx, store, task, i, state) || state == "restore-failed" {
			task.Phase, task.Result = "deploying", "unknown"
		}
	}
}

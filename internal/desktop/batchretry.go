package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func canRetryBatchTarget(task localstate.ReleaseTask) bool {
	// 组件重发需重新确认本机构建命令。
	if len(task.Components) > 0 {
		return false
	}
	switch task.Phase {
	case "connection", "credentials", "host-changed", "docker-changed":
		return true
	case "health-check", "network-cleanup", "network-pool", "deploying", "verifying":
		return task.HasMaterials
	default:
		return false
	}
}

func (a *App) requestBatchRetry(task localstate.ReleaseTask) {
	retries := a.release.batchRetry.Get()
	if retries == nil || a.release.batchWaiting.Get() != task.BatchID || task.Result != "failed" ||
		a.release.batchRetrying.Get() || a.release.stoppingBatch.Get() || !canRetryBatchTarget(task) {
		return
	}
	select {
	case retries <- task:
		a.release.batchRetrying.Set(true)
		a.release.message.Set("")
	default:
	}
}

func (a *App) retryBatchTarget(parent context.Context, store *localstate.Store, task localstate.ReleaseTask,
	target batchTarget, manifest projectconfig.Manifest, archive localstate.BatchArchive,
	finish func(localstate.ReleaseTask, string) bool) bool {
	if !canRetryBatchTarget(task) || target.Host.ID != task.HostID {
		return true
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	report := func(reason string) {
		mygo.RunOnMain(func() { a.release.message.Set(reason) })
	}
	superseded, err := store.BatchTargetSuperseded(ctx, task)
	if err != nil {
		report("database")
		return true
	}
	if superseded {
		report("retry-version")
		return true
	}
	claim := func(phase string) bool {
		if err := store.ClaimBatchRetry(ctx, task, phase); err != nil {
			if !errors.Is(err, localstate.ErrBatchRetryUnavailable) {
				report("database")
			}
			return false
		}
		task.Phase, task.Result, task.FinishedMS = phase, "running", 0
		task.ComposeFailure = ""
		a.showBuild(task)
		return true
	}
	if !task.HasMaterials {
		// 这些失败发生在写入远端版本记录和上传材料之前。
		if !claim("connecting") {
			return true
		}
		task.Archive = archive.Path
		finished := false
		a.deployArchive(ctx, store, task, target.Host, manifest, target.Check, archive.Digest, func(task localstate.ReleaseTask, reason string) {
			finished = finish(task, reason)
		})
		return finished
	}

	plan, issue := prepareRollback(ctx, store, task, []localstate.Host{target.Host})
	if issue != "" {
		report(issue)
		return true
	}
	if !target.Check.targetMatches(ctx, store, target.Host) {
		report("host-changed")
		return true
	}
	client, disconnect, issue := connectRollback(ctx, store, &plan, task)
	if issue != "" {
		report(issue)
		return true
	}
	defer disconnect()
	if !matchesReleaseDocker(client, target.Check) {
		report("docker-changed")
		return true
	}
	directories, err := remoteCommand(client, "docker", "ps", "-a", "--filter",
		"label=com.docker.compose.project="+plan.evidence.ProjectKey,
		"--format", `{{.ID}} {{.Label "com.docker.compose.project.working_dir"}}`)
	if err != nil || (strings.TrimSpace(string(directories)) != "" &&
		slices.ContainsFunc(strings.Split(strings.TrimSpace(string(directories)), "\n"), func(dir string) bool {
			_, directory, _ := strings.Cut(dir, " ")
			return strings.TrimSpace(directory) != plan.evidence.Directory
		})) {
		report("retry-version")
		return true
	}
	if !claim("deploying") {
		return true
	}
	up := append(slices.Clone(plan.compose), "up", "-d", "--force-recreate", "--no-build", "--pull", "never", "--wait", "--wait-timeout", "60")
	diagnostic := composeDiagnostic{Step: "up", redactor: plan.redactor}
	err = releaseComposeUp(ctx, func(args ...string) ([]byte, error) {
		return runRemoteCommand(client, &diagnostic, args...)
	}, target.Check.dockerID, up)
	if err != nil {
		task.Phase, task.Result = composeUpFailure(ctx, err, func() bool {
			diagnostic.captureStatus(ctx, client, plan.compose)
			return checkDeploymentEvidence(client, plan.evidence) == "unhealthy"
		})
		diagnostic.save(ctx, store, &task, err)
		return finish(task, "")
	}
	task.Phase, task.Result = deploymentResult("verifying", checkDeploymentEvidence(client, plan.evidence))
	if task.Result == "failed" || task.Result == "unknown" {
		diagnostic.Step = "verify"
		diagnostic.captureStatus(ctx, client, plan.compose)
		diagnostic.save(ctx, store, &task, nil)
	}
	return finish(task, "")
}

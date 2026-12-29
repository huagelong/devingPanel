package desktop

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (a *App) startLocalBuild() {
	review := a.release.review.Get()
	project := a.release.project.Get()
	if a.releaseWorkInProgress() || !releaseApproved(review) {
		return
	}
	if a.releaseProjectDirty(project.ID) {
		a.release.message.Set("draft")
		return
	}
	hosts := a.hosts.entries.Get()
	if !slices.Contains(hosts, review.host) || slices.ContainsFunc(review.batch, func(target batchTarget) bool {
		return !slices.Contains(hosts, target.Host)
	}) {
		a.finishReleaseReview(nil, "host-changed")
		return
	}
	a.release.busy.Set(true)
	a.release.starting.Set(true)
	a.release.message.Set("")
	store := a.store
	if len(review.components) > 0 {
		go a.runApplications(store, project.Project, review, review.autoRollback.Get())
		return
	}
	if len(review.batch) > 1 {
		go a.runBatch(store, project.Project, review)
		return
	}
	go a.runLocalBuild(store, project.Project, review)
}

func (a *App) runLocalBuild(store *localstate.Store, project localstate.Project, review *releaseReview) {
	manifest, phase := refreshBuildInputs(a.ctx, store, project, review)
	if phase != "" {
		a.finishReleaseReview(nil, phase)
		return
	}
	task := localstate.ReleaseTask{
		MCPRequestID: review.mcpRequestID,
		ProjectID:    project.ID, Project: manifest.Name, HostID: review.host.ID, Host: environmentHostLabel(review.host),
		Tag: review.tag, Platform: review.check.platform, Images: review.check.images,
		OmittedHosts: review.omittedHosts,
		RegistryRef:  review.registry.CredentialRef,
		CreatedAt:    time.Now().Format(time.DateTime), Phase: "building", Result: "running",
	}
	if len(review.check.reused) == len(task.Images) {
		task.Phase = "exporting"
	}
	task, err := store.CreateReleaseTask(a.ctx, task)
	if err != nil {
		a.finishBuild(nil, "database")
		return
	}
	a.showBuild(task)
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
	defer cancel()
	if err := buildImages(ctx, project.Directory, manifest, task, review.check.reused, review.imageBuildCommand(store, task.ID)); err != nil {
		task.Result = outcome(ctx)
		a.persistBuildResult(store, task)
		return
	}
	if task.Phase != "exporting" {
		task.Phase = "exporting"
		if err := store.UpdateReleaseTask(a.ctx, &task); err != nil {
			task.Result = "unknown"
			a.finishBuild(&task, "database")
			return
		}
		a.showBuild(task)
	}
	task.Archive, err = exportImages(ctx, task.Images)
	if err != nil {
		task.Result = outcome(ctx)
		a.persistBuildResult(store, task)
		return
	}
	digest, err := archiveDigest(task.Archive)
	if err != nil {
		task.Result = outcome(ctx)
		a.persistBuildResult(store, task)
		return
	}
	if review.mcpCheck != nil && !review.mcpCheck(ctx) {
		task.Phase, task.Result = "manifest-changed", "failed"
		a.persistBuildResult(store, task)
		return
	}
	if task.RegistryRef != "" {
		if !a.remotePhase(ctx, store, &task, "registry-push") {
			return
		}
		if err := pushRegistryImages(ctx, store, review.registry, task.Images); err != nil {
			task.Phase, task.Result = registryPushOutcome(err)
			a.persistBuildResult(store, task)
			return
		}
	}
	if !a.remotePhase(ctx, store, &task, "connecting") {
		return
	}
	a.deployArchive(ctx, store, task, review.host, manifest, review.check, digest, func(task localstate.ReleaseTask, reason string) {
		if reason != "" {
			a.finishBuild(&task, reason)
			return
		}
		a.persistBuildResult(store, task)
	})
}

func refreshBuildInputs(parent context.Context, store *localstate.Store, project localstate.Project, review *releaseReview) (projectconfig.Manifest, string) {
	ctx, cancel := context.WithTimeout(parent, 40*time.Second)
	defer cancel()
	registry, err := store.RegistrySettings(ctx)
	if len(review.components) == 0 && (err != nil || (registry.Enabled && registry != review.registry) || (!registry.Enabled && review.registry.Enabled)) {
		return projectconfig.Manifest{}, "registry-settings"
	}
	if needsReview, err := store.ProjectNeedsReview(ctx, project.ID); err != nil || needsReview {
		return projectconfig.Manifest{}, "backup-review"
	}
	targets, err := store.ProjectTargets(ctx, project.ID)
	if err != nil || !slices.Contains(targets, review.host.ID) || review.boundIDs != nil && !slices.Equal(targets, review.boundIDs) {
		return projectconfig.Manifest{}, "target"
	}
	manifest, source, err := projectconfig.LoadFile(project.Directory, project.ManifestFile())
	if err != nil || !bytes.Equal(source, review.source) {
		return projectconfig.Manifest{}, "manifest-changed"
	}
	manifest = manifest.Selected(review.skip)
	if review.commit != "" {
		commit, err := projectconfig.GitHead(project.Directory)
		if err != nil || commit != review.commit {
			return projectconfig.Manifest{}, "git-head-changed"
		}
	}
	if !review.check.targetMatches(ctx, store, review.host) {
		return projectconfig.Manifest{}, "host-changed"
	}
	check := checkRelease(ctx, store, project, manifest, review.host, review.tag, review.mixed)
	if check.status == hostcheck.ComposeIncompatible {
		return projectconfig.Manifest{}, string(check.status)
	}
	if check.phase != "ready" {
		return projectconfig.Manifest{}, check.phase
	}
	if check.composeAPI != review.check.composeAPI {
		return projectconfig.Manifest{}, "docker-changed"
	}
	if !slices.EqualFunc(check.jumpHosts, review.check.jumpHosts, sameConnection) {
		return projectconfig.Manifest{}, "host-changed"
	}
	if !maps.Equal(check.environment, review.check.environment) {
		return projectconfig.Manifest{}, "environment-changed"
	}
	if check.platform != review.check.platform || check.dockerID != review.check.dockerID || !slices.Equal(check.images, review.check.images) ||
		check.composeProject != review.check.composeProject || !slices.Equal(check.containerNames, review.check.containerNames) ||
		!slices.EqualFunc(check.sources, review.check.sources, func(a, b projectconfig.ComposeSource) bool {
			return a.Path == b.Path && bytes.Equal(a.Data, b.Data)
		}) {
		return projectconfig.Manifest{}, "manifest-changed"
	}
	if phase := checkReleaseTags(ctx, store, review.host, &check); phase != "ready" {
		return projectconfig.Manifest{}, phase
	}
	if !maps.Equal(check.reused, review.check.reused) {
		return projectconfig.Manifest{}, "local-image-changed"
	}
	if review.mcpCheck != nil && !review.mcpCheck(ctx) {
		return projectconfig.Manifest{}, "manifest-changed"
	}
	return manifest, ""
}

// 混合发布时，前面的应用构建可能改写后续 Dockerfile。每次启动 buildx 前再次核对授权。
func (r *releaseReview) imageBuildCommand(store *localstate.Store, taskID int64) func(context.Context, string, ...string) ([]byte, error) {
	run := releaseBuildCommand(store, taskID)
	if r.mcpCheck == nil {
		return run
	}
	return func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if len(args) >= 2 && args[0] == "buildx" && args[1] == "build" && !r.mcpCheck(ctx) {
			return nil, errMCPChanged
		}
		return run(ctx, dir, args...)
	}
}

func buildImages(ctx context.Context, directory string, manifest projectconfig.Manifest, task localstate.ReleaseTask,
	reused map[string]string, run func(context.Context, string, ...string) ([]byte, error)) error {
	for index, build := range manifest.Builds {
		image := task.Images[index]
		if reused[image] != "" {
			continue
		}
		found, err := run(ctx, "", imageTagQuery(image)...)
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(found)) != "" {
			return fmt.Errorf("image tag %s appeared after preflight", image)
		}
		args := []string{"buildx", "build", "--load", "--platform", task.Platform, "--tag", task.Images[index], "--file", filepath.FromSlash(build.Dockerfile)}
		for name, value := range build.Args {
			args = append(args, "--build-arg", name+"="+value)
		}
		args = append(args, ".")
		if _, err := run(ctx, directory, args...); err != nil {
			return err
		}
		platform, err := run(ctx, "", "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", "--", task.Images[index])
		if err != nil || strings.TrimSpace(string(platform)) != task.Platform {
			return fmt.Errorf("built image platform does not match %s", task.Platform)
		}
	}
	return nil
}

func archiveMatchesReuse(archiveIDs map[string][]string, reused map[string]string) bool {
	for image, id := range reused {
		if !slices.Contains(archiveIDs[image], id) {
			return false
		}
	}
	return true
}

func exportImages(ctx context.Context, images []string) (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, "release-*.tar")
	if err != nil {
		return "", err
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	args := append([]string{"image", "save", "--output", name}, images...)
	if _, err := dockerOutput(ctx, "", args...); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}

func dockerOutput(ctx context.Context, dir string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "docker", args...)
	configureBackgroundCommand(command)
	command.Dir = dir
	if len(args) > 1 && (args[0] == "buildx" || args[1] == "save") {
		// 构建日志由 releaseBuildCommand 解析并脱敏，其他调用不收集命令输出。
		return nil, command.Run()
	}
	return command.Output()
}

func outcome(ctx context.Context) string {
	if ctx.Err() != nil {
		return "unknown"
	}
	return "failed"
}

func (a *App) persistBuildResult(store *localstate.Store, task localstate.ReleaseTask) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		task.Result = "unknown"
		a.finishBuild(&task, "database")
		return
	}
	a.finishBuild(&task, "")
}

func (a *App) showBuild(task localstate.ReleaseTask) {
	mygo.RunOnMain(func() {
		a.release.starting.Set(false)
		a.updateReleaseTask(task)
		a.release.step.Set(releaseResultStep)
	})
}

func (a *App) finishBuild(task *localstate.ReleaseTask, phase string) {
	mygo.RunOnMain(func() {
		if task != nil {
			a.updateReleaseTask(*task)
			if phase == "" {
				a.notifyReleaseResult([]localstate.ReleaseTask{*task})
			}
		}
		a.release.message.Set(phase)
		a.release.starting.Set(false)
		a.release.busy.Set(false)
	})
}

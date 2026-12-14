package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func verifyReleaseCleanup(ctx context.Context, store *localstate.Store, task localstate.ReleaseTask, hosts []localstate.Host, resume bool) string {
	evidence, err := store.ReleaseEvidence(ctx, task.ID)
	if err != nil || evidence.DockerID == "" || !path.IsAbs(evidence.Directory) || len(task.Images) == 0 {
		return "missing"
	}
	index := slices.IndexFunc(hosts, func(host localstate.Host) bool {
		return host.ID == evidence.HostID && host.Fingerprint == evidence.Fingerprint
	})
	if index < 0 {
		return "connection"
	}
	host := hosts[index]
	auth, err := hostAuth(host, "", hostKey{})
	if err != nil {
		return "connection"
	}
	client, disconnect, _, err := connectSSHHost(ctx, store, host, evidence.Fingerprint, auth)
	if err != nil || client == nil {
		return "connection"
	}
	defer disconnect()
	if resume {
		shared, err := store.ReleaseImagesShared(ctx, task.ID, evidence.DockerID)
		if err != nil {
			return "database"
		}
		if shared {
			return "cleanup-protected"
		}
		if issue := resumeReleaseCleanup(ctx, store, task, evidence, client); issue != "" {
			return issue
		}
	}
	if issue := checkCleanupDocker(evidence, task.Images, func(args ...string) ([]byte, error) {
		return remoteCommand(client, args...)
	}); issue != "" {
		return issue
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		return "cleanup-unknown"
	}
	defer files.Close()
	if _, err := files.Lstat(evidence.Directory); err == nil {
		return "cleanup-incomplete"
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "cleanup-unknown"
	}
	if task.Archive != "" {
		shared, err := store.ArchiveUsedByAnotherRelease(ctx, task.Archive, task.ID)
		if err != nil {
			return "database"
		}
		if !shared {
			if _, err := os.Lstat(task.Archive); err == nil {
				return "cleanup-incomplete"
			} else if !errors.Is(err, fs.ErrNotExist) {
				return "cleanup-unknown"
			}
		}
	}
	if err := store.FinishCleanup(ctx, task.ID); err != nil {
		return "database"
	}
	return "cleaned"
}

func checkCleanupDocker(evidence localstate.ReleaseEvidence, tags []string, run func(...string) ([]byte, error)) string {
	identity, err := run("docker", "info", "--format", "{{.ID}}")
	if err != nil || strings.TrimSpace(string(identity)) != evidence.DockerID {
		return "cleanup-unknown"
	}
	containers, err := run("docker", "ps", "-aq", "--filter",
		"label=com.docker.compose.project.working_dir="+evidence.Directory)
	if err != nil {
		return "cleanup-unknown"
	}
	if strings.TrimSpace(string(containers)) != "" {
		return "cleanup-unknown"
	}
	for _, tag := range tags {
		matches, err := run("docker", "image", "ls", "-q", "--filter", "reference="+tag)
		if err != nil {
			return "cleanup-unknown"
		}
		if strings.TrimSpace(string(matches)) != "" {
			return "cleanup-incomplete"
		}
	}
	return ""
}

type retentionState struct {
	count     *ui.Signal[string]
	message   *ui.Signal[string]
	automatic *ui.Signal[bool]
	schedule  *ui.Signal[localstate.CleanupSchedule]
}

func (a *App) retentionPanel() {
	ui.Column().Style(panel, s.Gap(16), s.Padding(24)).Children(func() {
		ui.Text(func() string { return a.t("发布保留策略", "Release retention") }).Style(section)
		ui.Text(func() string {
			return a.t("按项目和主机保留已完成版本。当前运行版本和可回滚版本受保护。", "Keep completed versions per project and host. Running versions and rollback materials are protected.")
		}).Style(muted, settingsDivider)
		ui.Dynamic(func() {
			custom := a.t("自定义", "Custom")
			options := []string{"1", "2", "3", "5", "10", custom}
			configured := a.retention.count.Get()
			choice := custom
			draft := ui.NewSignal(configured)
			if slices.Contains(options[:len(options)-1], configured) {
				choice = configured
			}
			selected := ui.NewSignal(choice)
			label := a.t("已完成版本保留数", "Completed versions to retain")
			ui.Text(label)
			ui.Select(selected, options).Label(label).Disabled(a.retentionLocked).Style(s.MaxWidth(340)).
				OnChange(func() {
					if value := selected.Peek(); value != custom {
						if !a.saveRetention(value) {
							previous := a.retention.count.Peek()
							if slices.Contains(options[:len(options)-1], previous) {
								selected.Set(previous)
							} else {
								selected.Set(custom)
							}
						}
					}
				})
			ui.Show(func() bool { return selected.Get() == custom }, func() {
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.TextInput(draft).OnSubmit(func() { a.saveRetention(draft.Peek()) }).
						Label(a.t("自定义数量", "Custom count")).Disabled(a.retentionLocked).Style(s.MaxWidth(160))
					ui.Button(func() string { return a.t("应用", "Apply") }).Disabled(a.retentionLocked).
						OnClick(func() { a.saveRetention(draft.Peek()) })
				})
			})
		})
		ui.Show(func() bool { return strings.TrimSpace(a.retention.count.Get()) == "1" }, func() {
			ui.Text(func() string {
				return a.t("仅保留一个版本时，上一版可能无法回滚。", "Keeping one version can make the previous version unavailable for rollback.")
			})
		})
		ui.Dynamic(func() {
			ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
			ui.Checkbox(a.retention.automatic, a.t("自动清理", "Automatic cleanup")).Disabled(a.retentionLocked).
				OnChange(func() {
					if !a.saveRetention(a.retention.count.Peek()) {
						a.retention.automatic.Set(a.retention.schedule.Peek().Enabled)
					}
				})
		})
		ui.Text(func() string {
			return a.t("客户端运行时按日检查可清理的版本。", "Checks for eligible versions daily while the app is running.")
		}).Style(muted)
		ui.Show(func() bool { return a.retention.schedule.Get().Enabled }, func() {
			ui.Text(a.automaticCleanupTimes).Style(muted)
		})
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Button(func() string { return a.t("预览可清理的历史镜像", "Preview historical images to clean up") }).
				Disabled(a.retentionLocked).OnClick(a.previewCleanup)
		})
		ui.Text(a.retention.message).Style(muted)
	})
}

func (a *App) retentionLocked() bool {
	return a.releaseWorkInProgress() || a.dataStatus.Get() == "loading" || a.dataStatus.Get() == "error"
}

func (a *App) saveRetention(value string) bool {
	if a.retentionLocked() {
		return false
	}
	count, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || count < 1 {
		a.retention.message.Set(a.t("请输入大于等于 1 的整数。", "Enter a whole number of at least 1."))
		return false
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	defer cancel()
	schedule := a.retention.schedule.Get()
	if enabled := a.retention.automatic.Get(); enabled != schedule.Enabled {
		schedule.Enabled = enabled
		schedule.Next = time.Time{}
		if enabled {
			schedule.Next = time.Now().Add(24 * time.Hour)
		}
	}
	if err := a.store.SaveRetentionPolicy(ctx, count, schedule); err != nil {
		a.retention.message.Set(a.t("保留策略保存失败。", "Could not save the retention policy."))
		return false
	}
	a.retention.schedule.Set(schedule)
	a.retention.count.Set(strconv.Itoa(count))
	a.retention.message.Set(a.t("保留策略已保存。", "Retention policy saved."))
	return true
}

func (a *App) previewCleanup() {
	if a.retentionLocked() || a.projects.busy.Get() {
		return
	}
	a.release.busy.Set(true)
	a.retention.message.Set(a.t("正在检查保留版本", "Checking retained versions"))
	store, hosts, window := a.store, a.hosts.entries.Get(), a.window
	title := a.t("确认清理历史版本", "Confirm version cleanup")
	question := a.t("清理以下版本的部署材料？", "Remove the deployment files for these versions?")
	buttons := []string{a.t("取消", "Cancel"), a.t("确认清理", "Confirm cleanup")}
	noTargets := a.t("暂无可清理版本。", "No versions qualify for cleanup.")
	readFailure := a.t("无法读取保留策略或发布历史。", "Could not load the retention policy or release history.")
	report := a.t("已清理 %d 个版本，跳过或待核对 %d 个。", "Cleaned %d versions. Skipped or awaiting verification: %d.")
	previewCount := a.t("本次预览 %d 个版本，已保护或跳过 %d 个。", "%d candidates shown. %d protected or skipped.")
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		count, err := store.RetentionCount(ctx)
		versions, versionsErr := store.RetentionVersions(ctx)
		if err != nil || versionsErr != nil || count < 1 {
			a.finishCleanupPreview(nil, readFailure)
			return
		}
		var candidates []localstate.RetentionVersion
		var details []string
		protected := 0
		for _, version := range versions {
			if version.Rank <= count || !version.HasMaterials || version.Cleanup != "" {
				protected++
				continue
			}
			if !previewReleaseVersion(ctx, store, version, hosts) {
				protected++
				continue
			}
			candidates = append(candidates, version)
			details = append(details, version.Project+" · "+version.Host+" · "+version.Tag)
			if len(candidates) == 10 {
				break
			}
		}
		if len(candidates) == 0 {
			a.finishCleanupPreview(nil, noTargets)
			return
		}
		details = append(details, fmt.Sprintf(previewCount, len(candidates), protected))
		reply, err := a.confirmAction(mygo.MessageOptions{Parent: window, Title: title, Message: question, Detail: strings.Join(details, "\n"),
			Buttons: buttons, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1}})
		if err != nil || reply.Button != 1 {
			a.finishCleanupPreview(nil, "")
			return
		}
		runCtx, stop := context.WithTimeout(a.ctx, 3*time.Minute)
		defer stop()
		cleaned := 0
		for _, version := range candidates {
			if cleanReleaseVersion(runCtx, store, version, hosts) == cleanupComplete {
				cleaned++
			}
		}
		tasks, _ := store.ReadReleaseTasks(runCtx)
		a.finishCleanupPreview(tasks, fmt.Sprintf(report, cleaned, len(candidates)-cleaned))
	}()
}

func (a *App) finishCleanupPreview(tasks []localstate.ReleaseTask, message string) {
	mygo.RunOnMain(func() {
		if tasks != nil {
			for _, task := range tasks {
				a.replaceReleaseTask(task)
			}
		}
		a.retention.message.Set(message)
		a.release.busy.Set(false)
	})
}

func previewReleaseVersion(ctx context.Context, store *localstate.Store, version localstate.RetentionVersion, hosts []localstate.Host) bool {
	plan, issue := prepareRollback(ctx, store, version.ReleaseTask, hosts)
	if issue != "" {
		return false
	}
	client, disconnect, issue := connectRollback(ctx, store, &plan, version.ReleaseTask)
	if issue != "" {
		return false
	}
	defer disconnect()
	return checkCleanupReferences(client, plan)
}

type cleanupOutcome uint8

const (
	cleanupSkipped cleanupOutcome = iota
	cleanupRetry
	cleanupPending
	cleanupComplete
)

func cleanReleaseVersion(ctx context.Context, store *localstate.Store, version localstate.RetentionVersion, hosts []localstate.Host) cleanupOutcome {
	count, err := store.RetentionCount(ctx)
	if err != nil {
		return cleanupRetry
	}
	if count < 1 || version.Rank <= count || version.Cleanup != "" || !version.HasMaterials {
		return cleanupSkipped
	}
	source := version.ReleaseTask
	plan, issue := prepareRollback(ctx, store, source, hosts)
	if issue != "" {
		if issue == "database" {
			return cleanupRetry
		}
		return cleanupSkipped
	}
	sharedImages, err := store.ReleaseImagesShared(ctx, source.ID, plan.evidence.DockerID)
	if err != nil {
		return cleanupRetry
	}
	if sharedImages {
		return cleanupSkipped
	}
	client, disconnect, issue := connectRollback(ctx, store, &plan, source)
	if issue != "" {
		if issue == "credentials" || issue == "fingerprint" || ctx.Err() != nil {
			return cleanupRetry
		}
		return cleanupSkipped
	}
	defer disconnect()
	if !checkCleanupReferences(client, plan) {
		return cleanupSkipped
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		return cleanupRetry
	}
	defer files.Close()
	run := func(args ...string) ([]byte, error) { return remoteCommand(client, args...) }
	paths, dirs, issue := inspectCleanupTree(files, plan.evidence, plan.materials, true, run)
	dataDirectory, dirErr := mygo.App.Path(mygo.PathUserData)
	if issue != "" || dirErr != nil || filepath.Dir(source.Archive) != dataDirectory ||
		!strings.HasPrefix(filepath.Base(source.Archive), "release-") || filepath.Ext(source.Archive) != ".tar" {
		return cleanupSkipped
	}
	if err := store.BeginCleanup(ctx, source.ID); err != nil {
		return cleanupRetry
	}
	for _, tag := range source.Images {
		if _, err := remoteCommand(client, "docker", "image", "rm", "--", tag); err != nil {
			return cleanupPending
		}
	}
	for _, name := range paths {
		if err := files.Remove(name); err != nil {
			return cleanupPending
		}
	}
	for _, name := range dirs {
		if err := files.RemoveDirectory(name); err != nil {
			return cleanupPending
		}
	}
	shared, err := store.ArchiveUsedByAnotherRelease(ctx, source.Archive, source.ID)
	if err != nil {
		return cleanupPending
	}
	if !shared {
		if err := os.Remove(source.Archive); err != nil {
			return cleanupPending
		}
	}
	if err := store.FinishCleanup(ctx, source.ID); err != nil {
		return cleanupPending
	}
	return cleanupComplete
}

func checkCleanupReferences(client *ssh.Client, plan rollbackPlan) bool {
	directories, err := remoteCommand(client, "docker", "ps", "-a", "--filter",
		"label=com.docker.compose.project="+plan.evidence.ProjectKey, "--format", `{{.Label "com.docker.compose.project.working_dir"}}`)
	if err != nil || len(strings.Fields(string(directories))) == 0 {
		return false
	}
	for _, directory := range strings.Split(strings.TrimSpace(string(directories)), "\n") {
		if strings.TrimSpace(directory) == plan.evidence.Directory {
			return false
		}
	}
	for _, imageID := range plan.evidence.ServiceImages {
		containers, err := remoteCommand(client, "docker", "ps", "-aq", "--filter", "ancestor="+imageID)
		if err != nil || len(strings.TrimSpace(string(containers))) != 0 {
			return false
		}
		tags, err := remoteCommand(client, "docker", "image", "inspect", "--format", "{{len .RepoTags}}", "--", imageID)
		if err != nil || strings.TrimSpace(string(tags)) != "1" {
			return false
		}
	}
	return true
}

func remainingCleanupTree(files *sftp.Client, plan rollbackPlan) ([]string, []string, bool, bool) {
	root := plan.evidence.Directory
	expectedFiles := map[string]bool{path.Join(root, "images.tar"): true}
	expectedDirs := map[string]bool{root: true}
	for _, file := range plan.materials.Files {
		if !fs.ValidPath(file.Name) || file.Name == "." {
			return nil, nil, false, false
		}
		name := path.Join(root, file.Name)
		expectedFiles[name] = true
		for parent := path.Dir(name); strings.HasPrefix(parent, root+"/"); parent = path.Dir(parent) {
			expectedDirs[parent] = true
		}
	}
	var targets, dirs []string
	walker := files.Walk(root)
	for walker.Step() {
		if walker.Err() != nil {
			return nil, nil, false, walker.Path() == root && errors.Is(walker.Err(), fs.ErrNotExist)
		}
		name, info := walker.Path(), walker.Stat()
		switch {
		case info.IsDir() && expectedDirs[name]:
			dirs = append(dirs, name)
		case info.Mode().IsRegular() && expectedFiles[name]:
			targets = append(targets, name)
		default:
			return nil, nil, false, false
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	return targets, dirs, len(targets) == len(expectedFiles) && len(dirs) == len(expectedDirs), true
}

package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func releaseMaterials(archive, digest, environment string, sources []projectconfig.ComposeSource) (localstate.ReleaseMaterials, error) {
	if digest == "" {
		var err error
		digest, err = archiveDigest(archive)
		if err != nil {
			return localstate.ReleaseMaterials{}, err
		}
	}
	files := []localstate.ReleaseFile{{Name: ".env", Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(environment)))}}
	for _, source := range sources {
		files = append(files, localstate.ReleaseFile{Name: source.Path, Digest: fmt.Sprintf("%x", sha256.Sum256(source.Data))})
	}
	return localstate.ReleaseMaterials{Files: files, ArchiveDigest: digest}, nil
}

func archiveDigest(archive string) (string, error) {
	file, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

type rollbackPlan struct {
	untagged  bool
	redactor  *strings.Replacer
	host      localstate.Host
	evidence  localstate.ReleaseEvidence
	materials localstate.ReleaseMaterials
	compose   []string
}

func prepareRollback(ctx context.Context, store *localstate.Store, source localstate.ReleaseTask, hosts []localstate.Host) (rollbackPlan, string) {
	return prepareReleasePlan(ctx, store, source, hosts, false)
}

func prepareReleasePlan(ctx context.Context, store *localstate.Store, source localstate.ReleaseTask, hosts []localstate.Host, untagged bool) (rollbackPlan, string) {
	evidence, err := store.ReleaseEvidence(ctx, source.ID)
	if err != nil {
		return rollbackPlan{}, "rollback-materials"
	}
	loadMaterials := store.ReleaseMaterials
	if untagged {
		loadMaterials = store.UntaggedReleaseMaterials
	}
	materials, err := loadMaterials(ctx, source.ID)
	if err != nil || len(materials.Files) < 2 {
		return rollbackPlan{}, "rollback-materials"
	}
	digest, err := archiveDigest(source.Archive)
	if err != nil || digest != materials.ArchiveDigest {
		return rollbackPlan{}, "rollback-materials"
	}
	index := slices.IndexFunc(hosts, func(host localstate.Host) bool {
		return host.ID == evidence.HostID && host.Fingerprint == evidence.Fingerprint
	})
	if index < 0 {
		return rollbackPlan{}, "fingerprint"
	}
	pending, err := store.PendingDeployment(ctx, source.ProjectID, evidence.HostID)
	if err != nil {
		return rollbackPlan{}, "database"
	}
	if pending {
		return rollbackPlan{}, "rollback-pending"
	}
	return rollbackPlan{host: hosts[index], evidence: evidence, materials: materials, untagged: untagged}, ""
}

func connectRollback(ctx context.Context, store *localstate.Store, plan *rollbackPlan, source localstate.ReleaseTask) (*ssh.Client, func(), string) {
	client, disconnect, issue := connectReleaseMaterials(ctx, store, plan, source)
	if issue != "" {
		return nil, nil, issue
	}
	api, status := hostcheck.ProbeCompose(client)
	if status != hostcheck.Ready {
		disconnect()
		return nil, nil, string(status)
	}
	if api.Maximum != "" {
		plan.compose = slices.Insert(plan.compose, slices.Index(plan.compose, "docker"), "DOCKER_API_VERSION="+api.Maximum)
	}
	return client, disconnect, ""
}

func connectReleaseMaterials(ctx context.Context, store *localstate.Store, plan *rollbackPlan, source localstate.ReleaseTask) (*ssh.Client, func(), string) {
	auth, err := hostAuth(plan.host, "", hostKey{})
	if err != nil {
		return nil, nil, "credentials"
	}
	client, disconnect, _, err := connectSSHHost(ctx, store, plan.host, plan.evidence.Fingerprint, auth)
	if err != nil || client == nil {
		return nil, nil, "fingerprint"
	}
	if err := validateRollbackRemote(client, plan, source); err != nil {
		disconnect()
		return nil, nil, "rollback-materials"
	}
	return client, disconnect, ""
}

func validateRollbackRemote(client *ssh.Client, plan *rollbackPlan, source localstate.ReleaseTask) error {
	evidence := plan.evidence
	identity, err := remoteCommand(client, "docker", "info", "--format", "{{.ID}}")
	if err != nil || strings.TrimSpace(string(identity)) != evidence.DockerID {
		return errors.New("Docker instance changed")
	}
	home := path.Dir(path.Dir(path.Dir(path.Dir(evidence.Directory))))
	compose := remoteComposeCommand(home, evidence.Directory, evidence.ProjectKey, hostcheck.ComposeAPI{})
	for _, file := range plan.materials.Files {
		name := path.Join(evidence.Directory, file.Name)
		data, err := remoteCommand(client, "sha256sum", "--", name)
		if err != nil || !strings.HasPrefix(string(data), file.Digest+" ") {
			return errors.New("release material was changed or removed")
		}
		if file.Name != ".env" {
			compose = append(compose, "-f", name)
		}
	}
	var model struct {
		Services map[string]struct {
			Image string
			Build json.RawMessage
		}
	}
	data, err := remoteCommand(client, append(slices.Clone(compose), "config", "--format", "json")...)
	if err != nil || json.Unmarshal(data, &model) != nil || len(evidence.ServiceImages) == 0 {
		return errors.New("release Compose configuration unavailable")
	}
	for _, service := range model.Services {
		if len(service.Build) != 0 {
			return errors.New("rollback requires prebuilt images")
		}
	}
	for service, id := range evidence.ServiceImages {
		image := model.Services[service].Image
		if !slices.Contains(source.Images, image) {
			return errors.New("release Compose image changed")
		}
		if plan.untagged {
			matches, err := remoteCommand(client, append([]string{"docker"}, imageTagQuery(image)...)...)
			if err != nil {
				return err
			}
			if len(strings.Fields(string(matches))) == 0 {
				continue
			}
		}
		actual, err := remoteCommand(client, "docker", "image", "inspect", "--format", "{{.Id}}", "--", image)
		if err != nil || strings.TrimSpace(string(actual)) != id {
			return errors.New("release image was changed or removed")
		}
	}
	plan.compose = compose
	plan.redactor = composeRedactor(data, nil, nil)
	return nil
}

func (a *App) requestRollback(source localstate.ReleaseTask) {
	if a.releaseWorkInProgress() || source.RollbackOf != 0 || !source.HasMaterials || source.Cleanup != "" {
		return
	}
	a.release.busy.Set(true)
	a.release.rollbackMessage.Set("")
	store, hosts, window := a.store, a.hosts.entries.Get(), a.window
	options := mygo.MessageOptions{
		Parent: window, Title: a.t("确认回滚", "Confirm rollback"),
		Detail:        a.t("目标主机将使用该版本重新启动服务。", "Services on the target host will restart using this version."),
		Buttons:       []string{a.t("取消", "Cancel"), a.t("确认回滚", "Roll back")},
		DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
	}
	if len(source.Components) > 0 {
		options.Detail = a.t("只回滚 Docker Compose，其他组件保持当前版本。", "Roll back Docker Compose only. Other components keep their current versions.")
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		plan, issue := prepareRollback(ctx, store, source, hosts)
		if issue == "" {
			_, disconnect, connectIssue := connectRollback(ctx, store, &plan, source)
			issue = connectIssue
			if disconnect != nil {
				disconnect()
			}
		}
		cancel()
		if issue != "" {
			a.finishRollbackRequest(issue)
			return
		}
		options.Message = source.Project + "\n" + environmentHostLabel(plan.host) + "\n" + source.Tag
		reply, err := a.confirmAction(options, "undo")
		if err != nil || reply.Button != 1 {
			a.finishRollbackRequest("")
			return
		}
		a.executeRollback(store, source, hosts, "")
	}()
}

func (a *App) finishRollbackRequest(issue string) {
	mygo.RunOnMain(func() {
		a.release.rollbackMessage.Set(issue)
		a.release.busy.Set(false)
	})
}

func (a *App) executeRollback(store *localstate.Store, source localstate.ReleaseTask, hosts []localstate.Host, requestID string) {
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	plan, issue := prepareRollback(ctx, store, source, hosts)
	if issue != "" {
		a.finishRollbackRequest(issue)
		return
	}
	client, disconnect, issue := connectRollback(ctx, store, &plan, source)
	if issue != "" {
		a.finishRollbackRequest(issue)
		return
	}
	defer disconnect()
	task, err := store.CreateRollbackTask(ctx, localstate.ReleaseTask{
		MCPRequestID: requestID,
		ProjectID:    source.ProjectID, RollbackOf: source.ID,
		Project: source.Project, Host: source.Host, Tag: source.Tag,
		Platform: source.Platform, Images: source.Images, Archive: source.Archive,
		CreatedAt: time.Now().Format(time.DateTime), Phase: "rollback", Result: "running",
	}, plan.evidence)
	if err != nil {
		a.finishRollbackRequest("database")
		return
	}
	a.showBuild(task)
	diagnostic := composeDiagnostic{Step: "rollback", redactor: plan.redactor}
	_, err = runRemoteCommand(client, &diagnostic, append(slices.Clone(plan.compose), "up", "-d", "--no-build", "--pull", "never", "--wait", "--wait-timeout", "60")...)
	if err != nil {
		result := remoteOutcome(ctx, err)
		if result == "failed" {
			diagnostic.captureStatus(ctx, client, plan.compose)
		}
		diagnostic.save(ctx, store, &task, err)
		a.finishRemoteTask(store, task, "rollback", result)
		return
	}
	phase, result := deploymentResult("rollback", checkDeploymentEvidence(client, plan.evidence))
	if result == "failed" || result == "unknown" {
		diagnostic.Step = "verify"
		diagnostic.captureStatus(ctx, client, plan.compose)
		diagnostic.save(ctx, store, &task, nil)
	}
	a.finishRemoteTask(store, task, phase, result)
}

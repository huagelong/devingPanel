package desktop

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func saveDeploymentEvidence(ctx context.Context, store *localstate.Store, client *ssh.Client, task localstate.ReleaseTask,
	host localstate.Host, key, dir string, manifest projectconfig.Manifest, archiveIDs map[string][]string) (localstate.ReleaseEvidence, error) {
	identity, err := remoteCommand(client, "docker", "info", "--format", "{{.ID}}")
	if err != nil || strings.TrimSpace(string(identity)) == "" {
		return localstate.ReleaseEvidence{}, errors.New("Docker instance identity could not be read")
	}
	evidence := localstate.ReleaseEvidence{
		HostID: host.ID, Fingerprint: host.Fingerprint, DockerID: strings.TrimSpace(string(identity)),
		ProjectKey: key, Directory: dir, ServiceImages: make(map[string]string, len(task.Images)),
	}
	for index, image := range task.Images {
		remoteID, remoteErr := remoteCommand(client, "docker", "image", "inspect", "--format", "{{.Id}}", "--", image)
		identity := strings.TrimSpace(string(remoteID))
		if remoteErr != nil || !slices.Contains(archiveIDs[image], identity) {
			return localstate.ReleaseEvidence{}, errors.New("remote image ID does not match the release archive")
		}
		evidence.ServiceImages[manifest.Builds[index].Service] = identity
	}
	err = store.SaveReleaseEvidence(ctx, task.ID, evidence.DockerID, evidence.ServiceImages)
	return evidence, err
}

// Docker's containerd image store reports the OCI descriptor digest.
// The classic image store reports the image config digest.
func releaseArchiveImageIDs(name string, images []string) (map[string][]string, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var manifest []struct {
		Config   string
		RepoTags []string
	}
	var index struct {
		Manifests []struct {
			Digest      string
			Annotations map[string]string
		}
	}
	result := make(map[string][]string, len(images))
	reader := tar.NewReader(file)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch header.Name {
		case "manifest.json":
			err = json.NewDecoder(io.LimitReader(reader, 1<<20)).Decode(&manifest)
		case "index.json":
			err = json.NewDecoder(io.LimitReader(reader, 1<<20)).Decode(&index)
		}
		if err != nil {
			return nil, err
		}
	}
	for _, image := range images {
		for _, entry := range index.Manifests {
			if entry.Annotations["io.containerd.image.name"] != canonicalArchiveTag(image) {
				continue
			}
			digest, ok := strings.CutPrefix(entry.Digest, "sha256:")
			if _, err := hex.DecodeString(digest); ok && len(digest) == 64 && err == nil {
				result[image] = append(result[image], entry.Digest)
			}
		}
	}
	configs := make(map[string][]string, len(images))
	for _, entry := range manifest {
		for _, image := range images {
			if slices.ContainsFunc(entry.RepoTags, func(tag string) bool {
				return canonicalArchiveTag(tag) == canonicalArchiveTag(image)
			}) {
				configs[entry.Config] = append(configs[entry.Config], image)
			}
		}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	reader = tar.NewReader(file)
	for len(configs) > 0 {
		header, err := reader.Next()
		if err != nil {
			return nil, err
		}
		if tags := configs[header.Name]; len(tags) > 0 {
			hash := sha256.New()
			if _, err := io.Copy(hash, reader); err != nil {
				return nil, err
			}
			for _, tag := range tags {
				result[tag] = append(result[tag], fmt.Sprintf("sha256:%x", hash.Sum(nil)))
			}
			delete(configs, header.Name)
		}
	}
	for _, image := range images {
		if len(result[image]) == 0 {
			return nil, fmt.Errorf("release archive has no image digest for %q", image)
		}
	}
	return result, nil
}

func canonicalArchiveTag(image string) string {
	domain, path, hasPath := strings.Cut(image, "/")
	if !hasPath {
		return "docker.io/library/" + image
	}
	if domain == "docker.io" || domain == "index.docker.io" {
		if !strings.Contains(path, "/") {
			path = "library/" + path
		}
		return "docker.io/" + path
	}
	if domain == "localhost" || strings.ContainsAny(domain, ".:") {
		return image
	}
	return "docker.io/" + image
}

func checkDeploymentEvidence(client *ssh.Client, evidence localstate.ReleaseEvidence) string {
	identity, err := remoteCommand(client, "docker", "info", "--format", "{{.ID}}")
	if err != nil || evidence.DockerID == "" || strings.TrimSpace(string(identity)) != evidence.DockerID || len(evidence.ServiceImages) == 0 {
		return "unknown"
	}
	ids, err := remoteCommand(client, "docker", "ps", "-aq", "--filter", "label=com.docker.compose.project="+evidence.ProjectKey)
	containers := strings.Fields(string(ids))
	if err != nil || len(containers) == 0 {
		return "unknown"
	}
	data, err := remoteCommand(client, append([]string{"docker", "container", "inspect", "--"}, containers...)...)
	if err != nil {
		return "unknown"
	}
	return verifyContainerEvidence(data, evidence)
}

func verifyContainerEvidence(data []byte, evidence localstate.ReleaseEvidence) string {
	var containers []struct {
		Image  string
		Config struct{ Labels map[string]string }
		State  struct {
			Status string
			Health *struct{ Status string }
		}
	}
	if err := json.Unmarshal(data, &containers); err != nil || len(containers) == 0 {
		return "unknown"
	}
	found := make(map[string]bool, len(evidence.ServiceImages))
	result := "healthy"
	unhealthy := false
	for _, container := range containers {
		labels := container.Config.Labels
		if labels["com.docker.compose.project"] != evidence.ProjectKey ||
			labels["com.docker.compose.project.working_dir"] != evidence.Directory ||
			container.State.Status != "running" {
			return "unknown"
		}
		service := labels["com.docker.compose.service"]
		if expected, ok := evidence.ServiceImages[service]; ok {
			if expected != container.Image {
				return "unknown"
			}
			found[service] = true
		}
		switch {
		case container.State.Health == nil:
			result = "started"
		case container.State.Health.Status == "unhealthy":
			unhealthy = true
		case container.State.Health.Status != "healthy":
			return "unknown"
		}
	}
	if len(found) != len(evidence.ServiceImages) {
		return "unknown"
	}
	if unhealthy {
		return "unhealthy"
	}
	return result
}

func deploymentResult(phase, observed string) (string, string) {
	if observed == "unhealthy" {
		return "health-check", "failed"
	}
	return phase, observed
}

func (a *App) releaseVerificationAvailable(task localstate.ReleaseTask) bool {
	if a.release.verifying.Get() != 0 || a.containerBusy.Get() || a.maintenanceBusy.Get() || a.backupRestoring.Get() {
		return false
	}
	return !a.release.busy.Get() || (task.BatchID != "" && task.Cleanup != "unknown" &&
		task.Result == "unknown" && task.BatchID == a.release.batchVerifying.Get())
}

func (a *App) verifyReleaseTask(task localstate.ReleaseTask, resume bool) {
	cleanup := task.Cleanup == "unknown"
	if !a.releaseVerificationAvailable(task) || a.store == nil || (!cleanup && (resume || task.Result != "unknown")) {
		return
	}
	var confirmation mygo.MessageOptions
	if resume {
		confirmation = mygo.MessageOptions{
			Parent: a.window, Title: a.t("继续清理版本材料", "Continue version cleanup"),
			Message:       task.Project + "\n" + task.Host + "\n" + task.Tag,
			Detail:        a.t("确认删除该版本剩余的清理材料？", "Remove the remaining files and image tags for this version?"),
			Buttons:       []string{a.t("取消", "Cancel"), a.t("确认清理", "Confirm cleanup")},
			DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
		}
	}
	a.release.verifying.Set(task.ID)
	if !resume {
		a.release.verifyFeedback.Set("")
	}
	store := a.store
	hosts := a.hosts.entries.Get()
	go func() {
		timeout := 30 * time.Second
		if resume {
			reply, err := a.confirmAction(confirmation, "clean")
			if err != nil || reply.Button != 1 {
				mygo.RunOnMain(func() { a.release.verifying.Set(0) })
				return
			}
			timeout = 3 * time.Minute
		}
		ctx, cancel := context.WithTimeout(a.ctx, timeout)
		defer cancel()
		var result string
		if cleanup {
			result = verifyReleaseCleanup(ctx, store, task, hosts, resume)
			if result == "cleaned" {
				task.Cleanup, task.Archive, task.HasMaterials = "cleaned", "", false
			}
		} else {
			result = verifySavedRelease(ctx, store, &task, hosts)
		}
		mygo.RunOnMain(func() {
			a.release.verifying.Set(0)
			a.release.verifiedTask.Set(task.ID)
			a.release.verifyFeedback.Set(result)
			if result == "cleaned" || (!cleanup && task.Result != "unknown") {
				a.replaceReleaseTask(task)
				if cleanup {
					a.notify(a.t("版本材料已清理。", "Version files cleaned up."), true)
				} else {
					a.notifyReleaseResult([]localstate.ReleaseTask{task})
				}
			} else {
				a.notify(a.verifyFeedbackLabel(), false)
			}
		})
	}()
}

func verifySavedRelease(ctx context.Context, store *localstate.Store, task *localstate.ReleaseTask, hosts []localstate.Host) string {
	if len(task.Components) > 0 {
		return verifyApplications(ctx, store, task, hosts)
	}
	evidence, err := store.ReleaseEvidence(ctx, task.ID)
	if err != nil {
		return "missing"
	}
	for _, host := range hosts {
		if host.ID != evidence.HostID {
			continue
		}
		if host.Fingerprint != evidence.Fingerprint {
			return "connection"
		}
		auth, err := hostAuth(host, "", hostKey{})
		if err != nil {
			return "connection"
		}
		client, disconnect, _, err := connectSSHHost(ctx, store, host, evidence.Fingerprint, auth)
		if err != nil || client == nil {
			return "connection"
		}
		defer disconnect()
		if task.Phase == "uploading" || task.Phase == "loading" {
			// 进入启动阶段前会先保存新阶段。容器检查只判断这次发布是否启动了容器。
			identity, err := remoteCommand(client, "docker", "info", "--format", "{{.ID}}")
			if err != nil || evidence.DockerID == "" || strings.TrimSpace(string(identity)) != evidence.DockerID || evidence.Directory == "" {
				return "unknown"
			}
			containers, err := remoteCommand(client, "docker", "ps", "-aq", "--filter",
				"label=com.docker.compose.project.working_dir="+evidence.Directory)
			if err != nil || strings.TrimSpace(string(containers)) != "" {
				return "unknown"
			}
			if err := store.ResolveInterruptedTransfer(ctx, task); err != nil {
				return "database"
			}
			return "failed"
		}
		result := checkDeploymentEvidence(client, evidence)
		if result == "unknown" || (task.BatchID != "" && result == "started") {
			return "unknown"
		}
		phase, outcome := deploymentResult("verified", result)
		if err := store.ResolveReleaseTask(ctx, task, phase, outcome); err != nil {
			return "database"
		}
		return outcome
	}
	return "missing"
}

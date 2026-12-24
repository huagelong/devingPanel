package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (a *App) deployArchive(ctx context.Context, store *localstate.Store, task localstate.ReleaseTask,
	host localstate.Host, manifest projectconfig.Manifest, check releaseCheck, expectedArchiveDigest string, finish func(localstate.ReleaseTask, string)) {
	sources := check.sources
	var (
		sshClient    *ssh.Client
		existingTags map[string]bool
		loadedImages bool
	)
	complete := func(task localstate.ReleaseTask, phase, result string) {
		task.Phase, task.Result = phase, result
		if ctx.Err() == nil && sshClient != nil && check.dockerID != "" {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			run := func(args ...string) ([]byte, error) { return remoteCommand(sshClient, args...) }
			refs := func() (map[string]bool, error) {
				return store.ProtectedImageReferences(cleanupCtx, check.dockerID, task.ID)
			}
			if result == "failed" && loadedImages {
				var newlyAdded []string
				for _, tag := range task.Images {
					if !existingTags[tag] {
						newlyAdded = append(newlyAdded, tag)
					}
				}
				cleanupUnreferencedReleaseTags(newlyAdded, nil, refs, run)
			} else if result == "healthy" || result == "started" {
				if failedTags, err := store.FailedReleaseTags(cleanupCtx, task.ProjectID, host.ID, check.dockerID); err == nil && len(failedTags) > 0 {
					exclude := make(map[string]bool)
					for _, tag := range task.Images {
						for _, alias := range imageTagAliases(tag) {
							exclude[alias] = true
						}
					}
					cleanupUnreferencedReleaseTags(failedTags, exclude, refs, run)
				}
			}
		}
		finish(task, "")
	}
	if !check.targetMatches(ctx, store, host) {
		complete(task, "host-changed", "failed")
		return
	}
	auth, err := hostAuth(host, "", hostKey{})
	if err != nil {
		complete(task, "credentials", "failed")
		return
	}
	client, disconnect, _, err := connectSSHRoute(ctx, host, host.Fingerprint, auth, check.jumpHosts)
	if err != nil || client == nil {
		complete(task, "connection", "failed")
		return
	}
	sshClient = client
	defer disconnect()
	if task.RegistryRef != "" {
		cleanupExpiredRegistryAuth(ctx, store, client, host)
	}
	if !matchesReleaseDocker(client, check) {
		complete(task, "docker-changed", "failed")
		return
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		complete(task, "uploading", "failed")
		return
	}
	defer files.Close()
	home, err := files.Getwd()
	if err != nil || !path.IsAbs(home) {
		complete(task, "uploading", "failed")
		return
	}
	key, err := store.DeploymentProjectKey(ctx, task.ProjectID)
	if err != nil {
		finish(task, "database")
		return
	}
	dir := path.Join(home, ".devingpanel", "releases", key, strings.ToLower(rand.Text()))
	if err := store.BeginReleaseUpload(ctx, &task, host, key, dir, check.dockerID); err != nil {
		finish(task, "database")
		return
	}
	a.showBuild(task)
	archiveIDs, err := releaseArchiveImageIDs(task.Archive, task.Images)
	if err != nil || !archiveMatchesReuse(archiveIDs, check.reused) {
		complete(task, "archive-changed", "failed")
		return
	}
	acceptImage := func(image, id string) bool { return slices.Contains(archiveIDs[image], id) }
	conflict, err := remoteImageConflict(client, task.Images, acceptImage)
	if err != nil {
		complete(task, "remote-tag-check", "failed")
		return
	}
	if conflict {
		complete(task, "remote-image", "failed")
		return
	}
	environment, err := releaseEnvironment(task, manifest, check.environment)
	if err != nil {
		complete(task, "remote-compose", "failed")
		return
	}
	defer a.clearUploadProgress(task.ID)
	if err := uploadRelease(files, dir, task, environment, sources, expectedArchiveDigest, func(percent int) {
		a.setUploadProgress(task.ID, percent)
	}); err != nil {
		if errors.Is(err, errReleaseArchiveChanged) {
			complete(task, "archive-changed", "failed")
			return
		}
		complete(task, "uploading", uploadOutcome(ctx, err))
		return
	}
	compose := remoteComposeCommand(home, dir, key, check.composeAPI)
	for _, source := range sources {
		compose = append(compose, "-f", path.Join(dir, source.Path))
	}
	// The uploaded files have already passed path and env-file validation.
	// Compose v2.26 cannot parse the newer no-env-resolution flag.
	data, err := remoteCommand(client, append(slices.Clone(compose), "config", "--format", "json")...)
	if err == nil {
		_, err = checkComposeModel(data, manifest, task.Images)
	}
	if err != nil {
		complete(task, "remote-compose", "failed")
		return
	}
	loadPhase := "loading"
	if task.RegistryRef != "" {
		loadPhase = "registry-pull"
	}
	if !a.deployPhase(ctx, store, &task, finish, loadPhase) {
		return
	}
	existingTags, conflict, err = remoteImageStatus(client, task.Images, acceptImage)
	if err != nil {
		complete(task, "remote-tag-check", "failed")
		return
	}
	if conflict {
		complete(task, "remote-image", "failed")
		return
	}
	if task.RegistryRef != "" {
		config, err := store.RegistrySettings(ctx)
		if err != nil || config.CredentialRef != task.RegistryRef {
			complete(task, "registry-settings", "failed")
			return
		}
		loadedImages = true
		if err := pullRegistryImages(ctx, store, client, host, task, config); err != nil {
			complete(task, "registry-pull", "unknown")
			return
		}
	} else {
		loadedImages = true
		if _, err := remoteCommand(client, "docker", "image", "load", "--input", path.Join(dir, "images.tar")); err != nil {
			complete(task, "loading", remoteOutcome(ctx, err))
			return
		}
	}
	evidence, err := saveDeploymentEvidence(ctx, store, client, task, host, key, dir, manifest, archiveIDs)
	if err != nil {
		complete(task, "evidence", "failed")
		return
	}
	materials, err := releaseMaterials(task.Archive, expectedArchiveDigest, environment, sources)
	if err != nil || store.SaveReleaseMaterials(ctx, task.ID, materials) != nil {
		complete(task, "evidence", "failed")
		return
	}
	task.HasMaterials = true
	if !a.deployPhase(ctx, store, &task, finish, "deploying") {
		return
	}
	// 混合发布必须等全部归档和 Compose 材料就绪后才切换第一项。
	if check.beforeCompose != nil {
		if result := check.beforeCompose(&task); result != "" {
			complete(task, "deploying", result)
			return
		}
	}
	ps := append(slices.Clone(compose), "ps", "--all", "--format", "json")
	up := append(slices.Clone(compose), "up", "-d", "--no-build", "--pull", "never", "--wait", "--wait-timeout", "60")
	if len(check.reused) > 0 {
		up = append(up, "--force-recreate")
	}
	report := composeDiagnostic{Step: "up", redactor: composeRedactor(data, check.environment, manifest.Builds)}
	if err := releaseComposeUp(ctx, func(args ...string) ([]byte, error) {
		return runRemoteCommand(client, &report, args...)
	}, check.dockerID, up); err != nil {
		phase, result := composeUpFailure(ctx, err, func() bool {
			return releaseHasUnhealthyContainer(report.captureStatus(ctx, client, compose), manifest, task.Images)
		})
		report.save(ctx, store, &task, err)
		complete(task, phase, result)
		return
	}
	if !a.deployPhase(ctx, store, &task, finish, "verifying") {
		return
	}
	report = composeDiagnostic{Step: "ps", redactor: report.redactor}
	data, err = runRemoteCommand(client, &report, ps...)
	if err != nil {
		report.collectContainerLogs(ctx, client, compose)
		report.save(ctx, store, &task, err)
		complete(task, "verifying", "unknown")
		return
	}
	result := verifyServices(data, manifest, task.Images)
	phase := "verifying"
	if result == "failed" && releaseHasUnhealthyContainer(data, manifest, task.Images) {
		phase = "health-check"
	}
	if result == "healthy" || result == "started" {
		phase, result = deploymentResult(phase, checkDeploymentEvidence(client, evidence))
	}
	// 已核对当前容器和镜像，但容器没有健康检查时，混合发布不能继续切换。
	if len(manifest.Components) > 0 && result == "started" {
		phase, result = "batch-health", "failed"
	}
	if result == "failed" || result == "unknown" {
		report.Step = "verify"
		report.readStatus(data)
		report.collectContainerLogs(ctx, client, compose)
		report.inspect(ctx, client)
		report.save(ctx, store, &task, nil)
	}
	complete(task, phase, result)
}

func matchesReleaseDocker(client *ssh.Client, check releaseCheck) bool {
	identity, err := remoteCommand(client, "docker", "info", "--format", "{{.ID}} {{.Architecture}}")
	fields := strings.Fields(string(identity))
	return err == nil && len(fields) == 2 && fields[0] == check.dockerID && releasePlatform(fields[1]) == check.platform
}

func imageTagQuery(image string) []string {
	return []string{"image", "ls", "--no-trunc", "--filter", "reference=" + image, "--format", "{{.ID}}"}
}

func remoteImageStatus(client *ssh.Client, images []string, accepts func(string, string) bool) (map[string]bool, bool, error) {
	existing := make(map[string]bool)
	for _, image := range images {
		found, err := remoteCommand(client, append([]string{"docker"}, imageTagQuery(image)...)...)
		if err != nil {
			return nil, false, err
		}
		if id := strings.TrimSpace(string(found)); id != "" {
			if !accepts(image, id) {
				return nil, true, nil
			}
			existing[image] = true
		}
	}
	return existing, false, nil
}

func remoteImageConflict(client *ssh.Client, images []string, accepts func(string, string) bool) (bool, error) {
	_, conflict, err := remoteImageStatus(client, images, accepts)
	return conflict, err
}

func cleanupUnreferencedReleaseTags(tags []string, exclude map[string]bool, references func() (map[string]bool, error), run func(...string) ([]byte, error)) {
	if len(tags) == 0 {
		return
	}
	output, err := run("docker", "image", "ls", "--no-trunc", "--format", "{{.Repository}}:{{.Tag}}\t{{.ID}}")
	if err != nil {
		return
	}
	present := make(map[string]dockerImage)
	for line := range strings.SplitSeq(strings.TrimSpace(string(output)), "\n") {
		repoTag, id, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || !validImageID(id) {
			continue
		}
		separator := strings.LastIndexByte(repoTag, ':')
		if separator <= strings.LastIndexByte(repoTag, '/') || separator == len(repoTag)-1 {
			continue
		}
		repo, tagPart := repoTag[:separator], repoTag[separator+1:]
		if repo == "" || tagPart == "" || repo == "<none>" || tagPart == "<none>" {
			continue
		}
		present[canonicalArchiveTag(repoTag)] = dockerImage{ID: id, Repository: repo, Tag: tagPart}
	}
	if len(present) == 0 {
		return
	}
	for _, tag := range tags {
		if tag == "" || protectedImageTag(exclude, tag) {
			continue
		}
		key := canonicalArchiveTag(tag)
		image, ok := present[key]
		if !ok {
			continue
		}
		delete(present, key)
		deleteImageTag(image, references, run)
	}
}

var errReleaseArchiveChanged = errors.New("image archive changed")

func uploadRelease(files *sftp.Client, dir string, task localstate.ReleaseTask, environment string, sources []projectconfig.ComposeSource, expectedDigest string, report func(int)) error {
	archive, err := os.Open(task.Archive)
	if err != nil {
		return errors.Join(errReleaseArchiveChanged, err)
	}
	defer archive.Close()
	info, err := archive.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.Join(errReleaseArchiveChanged, err)
	}
	if err := files.MkdirAll(path.Dir(dir)); err != nil {
		return err
	}
	if err := files.Mkdir(dir); err != nil {
		return err
	}
	if err := files.Chmod(dir, 0700); err != nil {
		return err
	}
	if task.RegistryRef == "" {
		progress := archiveUploadProgress{size: info.Size(), report: report}
		report(0)
		digest := sha256.New()
		var source io.Reader = archive
		if expectedDigest != "" {
			source = io.TeeReader(archive, digest)
		}
		if err := uploadFile(files, path.Join(dir, "images.tar"), source, &progress); err != nil {
			return err
		}
		if progress.written != progress.size || (expectedDigest != "" && fmt.Sprintf("%x", digest.Sum(nil)) != expectedDigest) {
			return errReleaseArchiveChanged
		}
		report(100)
	} else if expectedDigest != "" {
		digest := sha256.New()
		if _, err := io.Copy(digest, archive); err != nil || fmt.Sprintf("%x", digest.Sum(nil)) != expectedDigest {
			return errReleaseArchiveChanged
		}
	}
	if err := uploadFile(files, path.Join(dir, ".env"), strings.NewReader(environment), nil); err != nil {
		return err
	}
	for _, source := range sources {
		destination := path.Join(dir, source.Path)
		if err := files.MkdirAll(path.Dir(destination)); err != nil {
			return err
		}
		if err := uploadFile(files, destination, bytes.NewReader(source.Data), nil); err != nil {
			return err
		}
	}
	return nil
}

func releaseEnvironment(task localstate.ReleaseTask, manifest projectconfig.Manifest, variables map[string]string) (string, error) {
	var env strings.Builder
	for i, build := range manifest.Builds {
		image := task.Images[i]
		if strings.ContainsAny(image, "'\r\n\x00") {
			return "", errors.New("invalid release image reference")
		}
		env.WriteString(projectconfig.ImageVariable(build.Service) + "='" + image + "'\n")
	}
	for _, key := range slices.Sorted(maps.Keys(variables)) {
		value := variables[key]
		if !validEnvironmentName(key) || strings.ContainsAny(value, "\x00\r\n") {
			return "", errors.New("invalid release environment variable")
		}
		env.WriteString(key + "=\"" + dotenvValue.Replace(value) + "\"\n")
	}
	return env.String(), nil
}

// Compose expands an unset variable's default once, preserving the literal
// dollar without introducing an extra key in the env file.
var dotenvValue = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\t", `\t`, "$", "${DEVINGPANEL_DOLLAR:-$}")

func uploadFile(files *sftp.Client, name string, source io.Reader, progress *archiveUploadProgress) error {
	file, err := files.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	var destination io.Writer = file
	if progress != nil {
		progress.destination = file
		destination = progress
	}
	_, copyErr := io.Copy(destination, source)
	return errors.Join(copyErr, file.Close())
}

func remoteComposeCommand(home, directory, project string, api hostcheck.ComposeAPI) []string {
	args := []string{"env", "-i", hostcheck.DockerPath, "HOME=" + home}
	if api.Maximum != "" {
		args = append(args, "DOCKER_API_VERSION="+api.Maximum)
	}
	return append(args, "docker", "compose", "--project-directory", directory, "--project-name", project, "--env-file", path.Join(directory, ".env"))
}

func remoteShellCommand(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
	}
	return strings.Join(quoted, " ")
}

func remoteCommand(client *ssh.Client, args ...string) ([]byte, error) {
	return runRemoteCommand(client, nil, args...)
}

func runRemoteCommand(client *ssh.Client, report *composeDiagnostic, args ...string) ([]byte, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()
	var diagnostic containerLogTail
	session.Stderr = &diagnostic
	output, err := session.Output(remoteShellCommand(args))
	if err != nil && report != nil {
		if len(diagnostic.data) < containerLogMaxBytes {
			report.classify(string(diagnostic.data))
		}
	}
	if err != nil && bytes.Contains(diagnostic.data, []byte("non-overlapping IPv4 address pool")) {
		return output, errors.Join(err, errRemoteNetworkPool)
	}
	return output, err
}

var errRemoteNetworkPool = errors.New("Docker default IPv4 address pool exhausted")

type composeContainer struct {
	ID       string
	Name     string
	ExitCode json.RawMessage
	Service  string
	State    string
	Health   string
	Image    string
}

func decodeComposeContainers(data []byte) ([]composeContainer, error) {
	var containers []composeContainer
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		err := json.Unmarshal(data, &containers)
		return containers, err
	}
	// Older Compose versions emit one JSON object per line.
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		var container composeContainer
		if err := decoder.Decode(&container); errors.Is(err, io.EOF) {
			return containers, nil
		} else if err != nil {
			return nil, err
		}
		containers = append(containers, container)
	}
}

func releaseHasUnhealthyContainer(data []byte, manifest projectconfig.Manifest, images []string) bool {
	containers, err := decodeComposeContainers(data)
	if err != nil || len(manifest.Builds) != len(images) {
		return false
	}
	for _, container := range containers {
		if container.State != "running" || container.Health != "unhealthy" {
			continue
		}
		for index, build := range manifest.Builds {
			if build.Service == container.Service && images[index] == container.Image {
				return true
			}
		}
	}
	return false
}

func verifyServices(data []byte, manifest projectconfig.Manifest, images []string) string {
	containers, err := decodeComposeContainers(data)
	if err != nil {
		return "unknown"
	}
	healthy := len(containers) > 0
	for _, container := range containers {
		if container.State != "running" || container.Health == "unhealthy" {
			return "failed"
		}
		if container.Health == "starting" {
			return "unknown"
		}
		if container.Health != "healthy" {
			healthy = false
		}
	}
	for i, build := range manifest.Builds {
		found := false
		for _, container := range containers {
			if container.Service == build.Service {
				if container.Image != images[i] {
					return "unknown"
				}
				found = true
			}
		}
		if !found {
			return "unknown"
		}
	}
	if healthy {
		return "healthy"
	}
	return "started"
}

func remoteOutcome(ctx context.Context, err error) string {
	if errors.Is(err, errComponentChanged) {
		return "failed"
	}
	var exit *ssh.ExitError
	if ctx.Err() != nil || !errors.As(err, &exit) {
		return "unknown"
	}
	return "failed"
}

func composeUpFailure(ctx context.Context, err error, unhealthy func() bool) (phase, result string) {
	if errors.Is(err, errReleaseComposeCleanup) {
		return "network-cleanup", "failed"
	}
	result = remoteOutcome(ctx, err)
	if result != "failed" {
		return "deploying", result
	}
	if errors.Is(err, errRemoteNetworkPool) {
		return "network-pool", result
	}
	if unhealthy() {
		return "health-check", result
	}
	return "deploying", result
}

func uploadOutcome(ctx context.Context, err error) string {
	if errors.Is(err, sftp.ErrSSHFxConnectionLost) || errors.Is(err, sftp.ErrSSHFxNoConnection) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.ErrClosedPipe) {
		return "unknown"
	}
	var status *sftp.StatusError
	if errors.As(err, &status) {
		switch status.FxCode() {
		case sftp.ErrSSHFxConnectionLost, sftp.ErrSSHFxNoConnection:
			return "unknown"
		}
	}
	return outcome(ctx)
}

func (a *App) remotePhase(ctx context.Context, store *localstate.Store, task *localstate.ReleaseTask, phase string) bool {
	return a.deployPhase(ctx, store, task, func(task localstate.ReleaseTask, reason string) { a.finishBuild(&task, reason) }, phase)
}

func (a *App) deployPhase(ctx context.Context, store *localstate.Store, task *localstate.ReleaseTask, finish func(localstate.ReleaseTask, string), phase string) bool {
	task.Phase = phase
	if err := store.UpdateReleaseTask(ctx, task); err != nil {
		task.Result = "unknown"
		finish(*task, "database")
		return false
	}
	a.showBuild(*task)
	return true
}

func (a *App) finishRemoteTask(store *localstate.Store, task localstate.ReleaseTask, phase, result string) {
	task.Phase, task.Result = phase, result
	a.persistBuildResult(store, task)
}

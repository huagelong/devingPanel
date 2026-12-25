package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func runPreflightStage(ctx context.Context, batch []batchTarget, stage string, inspect func(context.Context, batchTarget) releaseCheck, report func(int, bool)) {
	type outcome struct {
		index int
		check releaseCheck
	}
	results := make(chan outcome, 4)
	active := 0
	receive := func() {
		result := <-results
		batch[result.index].Check = result.check
		active--
		report(result.index, false)
	}
	for index, target := range batch {
		if stage != "environment" && target.Check.phase != "ready" {
			continue
		}
		if active == cap(results) {
			receive()
		}
		if ctx.Err() != nil {
			break
		}
		active++
		report(index, true)
		go func() {
			request, cancel := context.WithTimeout(ctx, 40*time.Second)
			defer cancel()
			results <- outcome{index, inspect(request, target)}
		}()
	}
	for active > 0 {
		receive()
	}
}

type releaseCheck struct {
	beforeCompose  func(*localstate.ReleaseTask) string
	problem        string
	phase          string
	status         hostcheck.Status
	composeAPI     hostcheck.ComposeAPI
	platform       string
	images         []string
	reused         map[string]string
	services       []string
	composeProject string
	containerNames []string
	sources        []projectconfig.ComposeSource
	dockerID       string
	localDocker    dockerStatus
	environment    map[string]string
	jumpHosts      []localstate.Host
}

func sameConnection(previous, current localstate.Host) bool {
	previous.Name, previous.Group, previous.Note = current.Name, current.Group, current.Note
	return previous == current
}

func (check releaseCheck) targetMatches(ctx context.Context, store *localstate.Store, host localstate.Host) bool {
	hosts, err := store.Hosts(ctx)
	if err != nil || !slices.ContainsFunc(hosts, func(current localstate.Host) bool { return sameConnection(host, current) }) {
		return false
	}
	chain, ok := orderedJumpHosts(host, hosts)
	return ok && slices.EqualFunc(chain, check.jumpHosts, sameConnection)
}

func checkReleaseTags(ctx context.Context, store *localstate.Store, host localstate.Host, check *releaseCheck) string {
	if check.phase != "ready" {
		return check.phase
	}
	check.problem = ""
	if !check.targetMatches(ctx, store, host) {
		return "host-changed"
	}
	if len(check.images) == 0 {
		return "ready"
	}
	auth, err := hostAuth(host, "", hostKey{})
	if err != nil {
		return "credentials"
	}
	client, disconnect, _, err := connectSSHRoute(ctx, host, host.Fingerprint, auth, check.jumpHosts)
	var fingerprint *hostcheck.FingerprintRequired
	if errors.As(err, &fingerprint) {
		return "fingerprint"
	}
	if err != nil || client == nil {
		return "remote-tag-check"
	}
	defer disconnect()
	if !matchesReleaseDocker(client, *check) {
		return "docker-changed"
	}
	check.reused = make(map[string]string)
	for _, image := range check.images {
		found, err := dockerOutput(ctx, "", imageTagQuery(image)...)
		if err != nil {
			check.localDocker = detectDocker(ctx)
			return "docker"
		}
		if id := strings.TrimSpace(string(found)); id != "" {
			metadata, err := dockerOutput(ctx, "", "image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", "--", image)
			if err != nil || strings.TrimSpace(string(metadata)) != id+" "+check.platform {
				return "local-image-platform"
			}
			check.reused[image] = id
		}
	}
	conflict, err := remoteImageConflict(client, check.images, func(image, id string) bool { return check.reused[image] == id })
	if err != nil {
		return "remote-tag-check"
	}
	if conflict {
		return "remote-image"
	}
	if len(check.containerNames) > 0 && check.composeProject != "" {
		names, err := remoteContainerNameConflict(client, check.composeProject, check.containerNames)
		if err != nil {
			return "remote-container-check"
		}
		if names != "" {
			check.problem = names
			return "container-name"
		}
	}
	if len(check.reused) < len(check.images) && !builderSupports(ctx, check.platform) {
		return "builder"
	}
	return "ready"
}

func checkRelease(ctx context.Context, store *localstate.Store, project localstate.Project, manifest projectconfig.Manifest, host localstate.Host, tag string, mixed bool) releaseCheck {
	if len(manifest.Components) > 0 {
		return checkApplications(ctx, store, project, manifest, host, tag, mixed)
	}
	if pending, err := store.PendingMixedCompose(ctx, project.ID, host.ID); err != nil {
		return releaseCheck{phase: "database"}
	} else if pending {
		return releaseCheck{phase: "component-pending"}
	}
	return checkDockerRelease(ctx, store, project, manifest, host, tag, mixed)
}

func checkDockerRelease(ctx context.Context, store *localstate.Store, project localstate.Project, manifest projectconfig.Manifest, host localstate.Host, tag string, mixed bool) releaseCheck {
	localDocker := detectDocker(ctx)
	if localDocker.version == "" {
		return releaseCheck{phase: "docker", localDocker: localDocker}
	}
	if host.Fingerprint == "" {
		return releaseCheck{phase: "fingerprint", localDocker: localDocker}
	}
	auth, err := hostAuth(host, "", hostKey{})
	if err != nil {
		return releaseCheck{phase: "credentials", localDocker: localDocker}
	}
	chain, ok := readJumpHosts(ctx, store, host)
	if !ok {
		return releaseCheck{phase: "remote", status: hostcheck.JumpUnavailable, localDocker: localDocker}
	}
	remote, err := checkSSHRoute(ctx, host, auth, "", chain)
	if err != nil {
		return releaseCheck{phase: "fingerprint", localDocker: localDocker}
	}
	if remote.Status != hostcheck.Ready {
		return releaseCheck{phase: "remote", status: remote.Status, composeAPI: remote.ComposeAPI, localDocker: localDocker}
	}
	platform := releasePlatform(remote.Architecture)
	if platform == "" {
		return releaseCheck{phase: "platform", localDocker: localDocker}
	}
	for _, build := range manifest.Builds {
		if build.Platform != "auto" && build.Platform != platform {
			return releaseCheck{phase: "platform", platform: platform, localDocker: localDocker}
		}
	}
	sources, err := manifest.ComposeSources(project.Directory)
	if err != nil {
		return releaseCheck{phase: "compose", platform: platform, localDocker: localDocker}
	}
	if mixed {
		tag, err = projectconfig.PlatformTag(tag, platform)
		if err != nil {
			return releaseCheck{phase: "tag", platform: platform, localDocker: localDocker}
		}
	}
	environment, err := effectiveProjectEnvironment(ctx, store, project.ID, host.ID)
	if err != nil {
		return releaseCheck{phase: "environment", platform: platform, localDocker: localDocker}
	}
	inspection, err := inspectCompose(ctx, manifest, sources, tag, environment)
	if errors.Is(err, errDisabledComposeHealth) {
		return releaseCheck{phase: "compose", platform: platform, problem: "Compose healthcheck", localDocker: localDocker}
	}
	if err != nil {
		return releaseCheck{phase: "compose", platform: platform, localDocker: localDocker}
	}
	return releaseCheck{
		phase: "ready", platform: platform, images: inspection.images, services: inspection.services,
		composeProject: inspection.project, containerNames: inspection.containerNames,
		sources: sources, dockerID: remote.DockerID, localDocker: localDocker,
		composeAPI: remote.ComposeAPI, environment: environment, jumpHosts: chain,
	}
}

func releasePlatform(architecture string) string {
	switch architecture {
	case "x86_64", "amd64":
		return "linux/amd64"
	case "aarch64", "arm64":
		return "linux/arm64"
	default:
		return ""
	}
}

func builderSupports(ctx context.Context, platform string) bool {
	command := exec.CommandContext(ctx, "docker", "buildx", "ls", "--format", "{{json .}}")
	configureBackgroundCommand(command)
	data, err := command.Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		var builder struct {
			Current bool
			Nodes   []struct {
				Platforms []string
				Status    string
			}
		}
		if json.Unmarshal([]byte(line), &builder) != nil || !builder.Current {
			continue
		}
		for _, node := range builder.Nodes {
			if node.Status == "running" && slices.Contains(node.Platforms, platform) {
				return true
			}
		}
	}
	return false
}

type composeInspection struct {
	images         []string
	services       []string
	project        string
	containerNames []string
}

func composeTopLevelName(sources []projectconfig.ComposeSource) string {
	var name string
	for _, source := range sources {
		var doc struct {
			Name string `yaml:"name"`
		}
		if yaml.Unmarshal(source.Data, &doc) == nil {
			if trimmed := strings.TrimSpace(doc.Name); trimmed != "" {
				name = trimmed
			}
		}
	}
	return name
}

func normalizeComposeProjectName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	var b strings.Builder
	prevDash := false
	for _, r := range trimmed {
		switch {
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
			prevDash = false
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	normalized := strings.Trim(b.String(), "-_")
	sum := sha256.Sum256([]byte(trimmed))
	if normalized == "" {
		return fmt.Sprintf("dp-%x", sum[:6])
	}
	if len(normalized) > 63 {
		prefix := strings.TrimRight(normalized[:50], "-_")
		if prefix == "" {
			return fmt.Sprintf("dp-%x", sum[:6])
		}
		return fmt.Sprintf("%s-%x", prefix, sum[:6])
	}
	return normalized
}

func composeProjectKey(manifest projectconfig.Manifest, sources []projectconfig.ComposeSource) string {
	if top := composeTopLevelName(sources); top != "" {
		return normalizeComposeProjectName(top)
	}
	return normalizeComposeProjectName(manifest.Name)
}

func resolveInspectedComposeProject(manifest projectconfig.Manifest, hasTopName bool, modelName, tempDir string) string {
	if hasTopName && modelName != "" && modelName != strings.ToLower(filepath.Base(tempDir)) {
		return normalizeComposeProjectName(modelName)
	}
	return normalizeComposeProjectName(manifest.Name)
}

func composeModelDetails(data []byte) (string, []string) {
	var model struct {
		Name     string `json:"name"`
		Services map[string]struct {
			ContainerName string `json:"container_name"`
		} `json:"services"`
	}
	if json.Unmarshal(data, &model) != nil {
		return "", nil
	}
	var names []string
	for _, service := range model.Services {
		name := strings.TrimPrefix(strings.TrimSpace(service.ContainerName), "/")
		if name != "" && composeObjectName.MatchString(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return strings.TrimSpace(model.Name), slices.Compact(names)
}

func findContainerNameConflicts(output []byte, project string, containerNames []string) []string {
	if len(containerNames) == 0 {
		return nil
	}
	wanted := make(map[string]bool, len(containerNames))
	for _, name := range containerNames {
		if trimmed := strings.TrimPrefix(strings.TrimSpace(name), "/"); trimmed != "" {
			wanted[trimmed] = true
		}
	}
	var conflicts []string
	for line := range strings.Lines(string(output)) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		rawNames, ownerProject, _ := strings.Cut(line, "\t")
		ownerProject = strings.TrimSpace(ownerProject)
		if ownerProject == project {
			continue
		}
		for _, rawName := range strings.Split(rawNames, ",") {
			name := strings.TrimPrefix(strings.TrimSpace(rawName), "/")
			if !wanted[name] {
				continue
			}
			label := name
			if ownerProject != "" {
				label = name + " (" + ownerProject + ")"
			}
			conflicts = append(conflicts, label)
		}
	}
	slices.Sort(conflicts)
	return slices.Compact(conflicts)
}

func remoteContainerNameConflict(client *ssh.Client, project string, containerNames []string) (string, error) {
	data, err := remoteCommand(client, "docker", "container", "ls", "--all", "--format", "{{.Names}}\t{{.Label \"com.docker.compose.project\"}}")
	if err != nil {
		return "", err
	}
	return strings.Join(findContainerNameConflicts(data, project, containerNames), ", "), nil
}

func inspectCompose(ctx context.Context, manifest projectconfig.Manifest, sources []projectconfig.ComposeSource, tag string, environment map[string]string) (composeInspection, error) {
	directory, err := os.MkdirTemp("", "devingpanel-preflight-")
	if err != nil {
		return composeInspection{}, err
	}
	defer os.RemoveAll(directory)
	envFile := filepath.Join(directory, ".env")
	if err := os.WriteFile(envFile, nil, 0600); err != nil {
		return composeInspection{}, err
	}
	hasTopName := composeTopLevelName(sources) != ""
	args := []string{"compose", "--project-directory", directory}
	if !hasTopName {
		args = append(args, "--project-name", "devingpanel-preflight")
	}
	args = append(args, "--env-file", envFile)
	for _, source := range sources {
		destination := filepath.Join(directory, filepath.FromSlash(source.Path))
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return composeInspection{}, err
		}
		if err := os.WriteFile(destination, source.Data, 0600); err != nil {
			return composeInspection{}, err
		}
		args = append(args, "-f", destination)
	}
	args = append(args, "config", "--format", "json", "--no-env-resolution", "--no-path-resolution")
	command := exec.CommandContext(ctx, "docker", args...)
	configureBackgroundCommand(command)
	command.Dir = directory
	for _, key := range []string{
		"PATH", "SystemRoot", "WINDIR", "ProgramFiles", "ProgramData",
		"USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA",
		"XDG_CONFIG_HOME", "DOCKER_CONFIG", "DOCKER_CLI_PLUGIN_EXTRA_DIRS",
	} {
		if value, ok := os.LookupEnv(key); ok {
			command.Env = append(command.Env, key+"="+value)
		}
	}
	for key, value := range environment {
		command.Env = append(command.Env, key+"="+value)
	}
	images := make([]string, 0, len(manifest.Builds))
	for _, build := range manifest.Builds {
		reference := build.Image + ":" + tag
		images = append(images, reference)
		command.Env = append(command.Env, projectconfig.ImageVariable(build.Service)+"="+reference)
	}
	var diagnostic strings.Builder
	command.Stderr = &diagnostic
	data, err := command.Output()
	if err != nil || strings.Contains(strings.ToLower(diagnostic.String()), "variable is not set") {
		return composeInspection{}, fmt.Errorf("compose configuration failed")
	}
	services, err := checkComposeModel(data, manifest, images)
	if err != nil {
		return composeInspection{}, err
	}
	modelName, containerNames := composeModelDetails(data)
	project := resolveInspectedComposeProject(manifest, hasTopName, modelName, directory)
	return composeInspection{images: images, services: services, project: project, containerNames: containerNames}, nil
}

var errDisabledComposeHealth = errors.New("mixed release requires Compose health checks")

func checkComposeModel(data []byte, manifest projectconfig.Manifest, images []string) ([]string, error) {
	var model struct {
		Services map[string]struct {
			Image       string
			Build       json.RawMessage
			Healthcheck struct {
				Disable bool
				Test    []string
			}
			Volumes []struct {
				Type   string
				Source string
			}
		}
	}
	if err := json.Unmarshal(data, &model); err != nil {
		return nil, fmt.Errorf("invalid Compose model")
	}
	for _, service := range model.Services {
		// Compose 可覆盖镜像中的 HEALTHCHECK，按合并后的配置检查所有服务。
		health := service.Healthcheck
		if len(manifest.Components) > 0 && (health.Disable || len(health.Test) > 0 && health.Test[0] == "NONE") {
			return nil, errDisabledComposeHealth
		}
		if len(service.Build) != 0 {
			return nil, fmt.Errorf("Compose includes a remote build")
		}
		for _, mount := range service.Volumes {
			if mount.Type == "bind" && !strings.HasPrefix(mount.Source, "/") {
				return nil, fmt.Errorf("Compose bind mount requires a remote absolute path")
			}
		}
	}
	for index, build := range manifest.Builds {
		if model.Services[build.Service].Image != images[index] {
			return nil, fmt.Errorf("Compose image does not match the release")
		}
	}
	return slices.Sorted(maps.Keys(model.Services)), nil
}

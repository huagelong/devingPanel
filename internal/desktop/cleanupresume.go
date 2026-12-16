package desktop

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func resumeReleaseCleanup(ctx context.Context, store *localstate.Store, task localstate.ReleaseTask, evidence localstate.ReleaseEvidence, client *ssh.Client) string {
	count, err := store.RetentionCount(ctx)
	versions, versionsErr := store.RetentionVersions(ctx)
	if err != nil || versionsErr != nil {
		return "database"
	}
	if count < 1 || !slices.ContainsFunc(versions, func(version localstate.RetentionVersion) bool {
		return version.ID == task.ID && version.Cleanup == "unknown" && version.Rank > count
	}) {
		return "cleanup-protected"
	}
	pending, err := store.PendingDeployment(ctx, task.ProjectID, evidence.HostID)
	if err != nil {
		return "database"
	}
	if pending {
		return "cleanup-protected"
	}
	materials, err := store.PendingCleanupMaterials(ctx, task.ID)
	if err != nil {
		return "cleanup-protected"
	}
	run := func(args ...string) ([]byte, error) { return remoteCommand(client, args...) }
	if issue := checkCleanupDocker(evidence, nil, run); issue != "" {
		return issue
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		return "cleanup-unknown"
	}
	defer files.Close()
	targets, dirs, issue := inspectCleanupTree(files, evidence, materials, false, run)
	if issue != "" {
		return issue
	}
	removeArchive, issue := remainingCleanupArchive(ctx, store, task, materials.ArchiveDigest)
	if issue != "" {
		return issue
	}
	protected, err := store.ProtectedImageReferences(ctx, evidence.DockerID, task.ID)
	if err != nil {
		return "database"
	}
	tags, issue := remainingCleanupTags(task.Images, evidence, protected, run)
	if issue != "" {
		return issue
	}
	if !removeReleaseTags(ctx, store, evidence.DockerID, task.ID, tags, run) {
		return "cleanup-unknown"
	}
	for _, target := range targets {
		if err := files.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "cleanup-unknown"
		}
	}
	for _, dir := range dirs {
		if err := files.RemoveDirectory(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "cleanup-unknown"
		}
	}
	if removeArchive {
		if err := os.Remove(task.Archive); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "cleanup-unknown"
		}
	}
	return ""
}

func removeReleaseTags(ctx context.Context, store *localstate.Store, dockerID string, taskID int64, tags []dockerImage, run func(...string) ([]byte, error)) bool {
	references := func() (map[string]bool, error) { return store.ProtectedImageReferences(ctx, dockerID, taskID) }
	for _, image := range tags {
		if deleteImageTag(image, references, run) != "success" {
			return false
		}
		if err := store.RecordRemovedImageTag(ctx, dockerID, imageTagAliases(image.reference())); err != nil {
			return false
		}
	}
	return true
}

func remainingCleanupTags(tags []string, evidence localstate.ReleaseEvidence, protected map[string]bool, run func(...string) ([]byte, error)) ([]dockerImage, string) {
	imageIDs := slices.Collect(maps.Values(evidence.ServiceImages))
	var remaining []dockerImage
	for _, tag := range tags {
		matches, err := run("docker", "image", "ls", "-q", "--filter", "reference="+tag)
		if err != nil {
			return nil, "cleanup-unknown"
		}
		if strings.TrimSpace(string(matches)) == "" {
			continue
		}
		identity, err := run("docker", "image", "inspect", "--format", "{{.Id}} {{len .RepoTags}}", "--", tag)
		if err != nil {
			return nil, "cleanup-unknown"
		}
		id, tagCount, valid := strings.Cut(strings.TrimSpace(string(identity)), " ")
		count, err := strconv.Atoi(tagCount)
		separator := strings.LastIndexByte(tag, ':')
		if !valid || err != nil || count < 1 || !slices.Contains(imageIDs, id) || separator <= strings.LastIndexByte(tag, '/') || separator == len(tag)-1 {
			return nil, "cleanup-protected"
		}
		allowed, err := canRemoveImageTag(protected, id, tag, run)
		if err != nil {
			return nil, "cleanup-unknown"
		}
		if !allowed {
			return nil, "cleanup-protected"
		}
		containers, err := run("docker", "ps", "-aq", "--filter", "ancestor="+id)
		if err != nil {
			return nil, "cleanup-unknown"
		}
		if strings.TrimSpace(string(containers)) != "" {
			return nil, "cleanup-protected"
		}
		remaining = append(remaining, dockerImage{ID: id, Repository: tag[:separator], Tag: tag[separator+1:]})
	}
	return remaining, ""
}

func inspectCleanupTree(files *sftp.Client, evidence localstate.ReleaseEvidence, materials localstate.ReleaseMaterials, requireComplete bool, run func(...string) ([]byte, error)) ([]string, []string, string) {
	home, err := files.Getwd()
	if err != nil {
		return nil, nil, "cleanup-unknown"
	}
	root := evidence.Directory
	if evidence.ProjectKey == "" || path.Dir(root) != path.Join(home, ".devingpanel", "releases", evidence.ProjectKey) {
		return nil, nil, "cleanup-protected"
	}
	info, err := files.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		if requireComplete {
			return nil, nil, "cleanup-protected"
		}
		return nil, nil, ""
	}
	if err != nil {
		return nil, nil, "cleanup-unknown"
	}
	canonical, err := files.RealPath(root)
	if err != nil || canonical != root || !info.IsDir() {
		return nil, nil, "cleanup-protected"
	}
	targets, dirs, complete, valid := remainingCleanupTree(files, rollbackPlan{evidence: evidence, materials: materials})
	if !valid || requireComplete && !complete {
		return nil, nil, "cleanup-protected"
	}
	digests := map[string]string{path.Join(root, "images.tar"): materials.ArchiveDigest}
	for _, file := range materials.Files {
		digests[path.Join(root, file.Name)] = file.Digest
	}
	for _, target := range targets {
		data, err := run("sha256sum", "--", target)
		if err != nil || digests[target] == "" || !strings.HasPrefix(string(data), digests[target]+" ") {
			return nil, nil, "cleanup-protected"
		}
	}
	return targets, dirs, ""
}

func remainingCleanupArchive(ctx context.Context, store *localstate.Store, task localstate.ReleaseTask, digest string) (bool, string) {
	if task.Archive == "" {
		return false, ""
	}
	shared, err := store.ArchiveUsedByAnotherRelease(ctx, task.Archive, task.ID)
	if err != nil {
		return false, "database"
	}
	if shared {
		return false, ""
	}
	info, err := os.Lstat(task.Archive)
	if errors.Is(err, fs.ErrNotExist) {
		return false, ""
	}
	if err != nil {
		return false, "cleanup-unknown"
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || !info.Mode().IsRegular() || filepath.Dir(task.Archive) != dir ||
		!strings.HasPrefix(filepath.Base(task.Archive), "release-") || filepath.Ext(task.Archive) != ".tar" {
		return false, "cleanup-protected"
	}
	actual, err := archiveDigest(task.Archive)
	if err != nil || actual != digest {
		return false, "cleanup-protected"
	}
	return true, ""
}

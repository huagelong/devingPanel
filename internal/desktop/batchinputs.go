package desktop

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"

	"github.com/egoist/mygo"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

const batchInputKeyRef = "batch-input-verification"

func batchInputKey() ([]byte, error) {
	key, err := mygo.Secrets.Get(batchInputKeyRef)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		key = make([]byte, sha256.Size)
		rand.Read(key)
		err = mygo.Secrets.Set(batchInputKeyRef, key)
	}
	if err != nil || len(key) != sha256.Size {
		clear(key)
		return nil, errors.New("batch input verification key is unavailable")
	}
	return key, nil
}

func batchInputDigest(key []byte, project localstate.Project, task localstate.ReleaseTask, source []byte, commit string,
	ids []int64, target batchTarget) ([]byte, error) {
	payload := struct {
		Project                         localstate.Project
		BatchID                         string
		TaskID, Position                int64
		Tag, Commit, DockerID, Platform string
		Source                          []byte
		Targets                         []int64
		Host                            localstate.Host
		Jumps                           []localstate.Host
		Compose                         []projectconfig.ComposeSource
		Images                          []string
		Environment                     map[string]string
	}{
		Project: project, BatchID: task.BatchID, TaskID: task.ID, Position: task.Position,
		Tag: task.Tag, Commit: commit, DockerID: target.Check.dockerID, Platform: target.Check.platform,
		Source: source, Targets: ids, Host: target.Host, Jumps: target.Check.jumpHosts,
		Compose: target.Check.sources, Images: target.Check.images, Environment: target.Check.environment,
	}
	digest := hmac.New(sha256.New, key)
	if err := json.NewEncoder(digest).Encode(payload); err != nil {
		return nil, err
	}
	return digest.Sum(nil), nil
}

func batchInputsMatch(ctx context.Context, store *localstate.Store, key []byte, project localstate.Project,
	task localstate.ReleaseTask, original batchTarget) bool {
	expected, commit, err := store.BatchInputs(ctx, task.ID)
	if err != nil {
		return false
	}
	manifest, source, err := projectconfig.LoadFile(project.Directory, project.ManifestFile())
	if err != nil {
		return false
	}
	if commit != "" {
		current, err := projectconfig.GitHead(project.Directory)
		if err != nil || current != commit {
			return false
		}
	}
	ids, err := store.ProjectTargets(ctx, project.ID)
	if err != nil || !slices.Contains(ids, task.HostID) {
		return false
	}
	hosts, err := store.Hosts(ctx)
	if err != nil {
		return false
	}
	index := slices.IndexFunc(hosts, func(host localstate.Host) bool { return host.ID == task.HostID })
	if index < 0 {
		return false
	}
	current := batchTarget{Host: hosts[index], Check: original.Check}
	chain, ok := orderedJumpHosts(current.Host, hosts)
	if !ok {
		return false
	}
	current.Check.jumpHosts = chain
	current.Check.sources, err = manifest.ComposeSources(project.Directory)
	if err != nil {
		return false
	}
	current.Check.environment, err = effectiveProjectEnvironment(ctx, store, project.ID, task.HostID)
	if err != nil {
		return false
	}
	actual, err := batchInputDigest(key, project, task, source, commit, ids, current)
	return err == nil && hmac.Equal(expected, actual)
}

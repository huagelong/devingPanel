package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

const (
	mcpRead int64 = 1 << iota
	mcpDeploy
	mcpRollback
	mcpService
)

var (
	errMCPDenied      = errors.New("Access denied. Check the project, bound host and permissions in Settings > MCP.")
	errMCPChanged     = errors.New("Configuration changed. Review the project and authorize it again in Settings > MCP.")
	errMCPUnavailable = errors.New("Configuration unavailable. Check project files, variables and host settings, then retry.")
	errMCPBusy        = errors.New("Panel is busy or has unsaved changes. Retry later.")
	errMCPStorage     = errors.New("Panel data unavailable.")
)

type mcpTarget struct {
	ProjectID int64 `json:"project_id"`
	HostID    int64 `json:"host_id"`
}

type mcpSnapshot struct {
	project            localstate.Project
	host               localstate.Host
	bindings           []int64
	manifest           projectconfig.Manifest
	source             []byte
	registry           localstate.RegistrySettings
	digest             string
	invalidEnvironment bool
}

func readMCPSnapshot(ctx context.Context, store *localstate.Store, target mcpTarget) (mcpSnapshot, error) {
	var v mcpSnapshot
	projects, err := store.Projects(ctx)
	if err != nil {
		return v, err
	}
	for _, p := range projects {
		if p.ID == target.ProjectID {
			v.project = p
		}
	}
	hosts, err := store.Hosts(ctx)
	if err != nil {
		return v, err
	}
	for _, h := range hosts {
		if h.ID == target.HostID {
			v.host = h
		}
	}
	chain, ok := orderedJumpHosts(v.host, hosts)
	if v.project.ID == 0 || v.host.Fingerprint == "" || !ok || slices.ContainsFunc(chain, func(h localstate.Host) bool { return h.Fingerprint == "" }) {
		return v, errMCPDenied
	}
	review, err := store.ProjectNeedsReview(ctx, target.ProjectID)
	if err != nil {
		return v, err
	}
	if review {
		return v, errMCPDenied
	}
	v.bindings, err = store.ProjectTargets(ctx, target.ProjectID)
	if err != nil {
		return v, err
	}
	if !slices.Contains(v.bindings, target.HostID) {
		return v, errMCPDenied
	}
	dir := v.project.Directory
	v.manifest, v.source, err = projectconfig.LoadFile(dir, v.project.ManifestFile())
	if err != nil {
		return v, err
	}
	env, err := effectiveProjectEnvironment(ctx, store, target.ProjectID, target.HostID)
	if err != nil {
		return v, err
	}
	// 用计算授权摘要的同一份变量检查映射，不在快照里保留变量值。
	for _, c := range v.manifest.Components {
		if _, err := applicationEnvironment(c, env); err != nil {
			v.invalidEnvironment = true
			break
		}
	}
	if len(v.manifest.Components) == 0 {
		registry, err := store.RegistrySettings(ctx)
		if err != nil {
			return v, err
		}
		if registry.Enabled {
			v.registry = registry
		}
	}
	// 对实际参与发布的配置做摘要，不包含 Git 提交号或业务源码。
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	if err := enc.Encode([]any{v.project, v.host, chain, v.bindings, v.source, env, v.registry}); err != nil {
		return v, err
	}
	if len(v.manifest.Builds) > 0 {
		sources, err := v.manifest.ComposeSources(dir)
		if err != nil {
			return v, err
		}
		if err = enc.Encode(sources); err != nil {
			return v, err
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			return v, err
		}
		defer root.Close()
		for _, build := range v.manifest.Builds {
			f, err := root.Open(build.Dockerfile)
			if err != nil {
				return v, err
			}
			fileHash := sha256.New()
			_, err = io.Copy(fileHash, f)
			f.Close()
			if err != nil {
				return v, err
			}
			hash.Write(fileHash.Sum(nil))
		}
	}
	v.digest = fmt.Sprintf("%x", hash.Sum(nil))
	return v, nil
}

func mcpGrantFor(grants []localstate.MCPGrant, t mcpTarget) localstate.MCPGrant {
	for _, g := range grants {
		if g.ProjectID == t.ProjectID && g.HostID == t.HostID {
			return g
		}
	}
	return localstate.MCPGrant{ProjectID: t.ProjectID, HostID: t.HostID}
}

// 暂时读不到配置只阻止本次访问。已确认的身份、绑定或配置变化会使原授权持续失效。
func checkMCPGrant(ctx context.Context, store *localstate.Store, g localstate.MCPGrant, v mcpSnapshot, readErr error) error {
	if readErr != nil && !errors.Is(readErr, errMCPDenied) {
		return errMCPUnavailable
	}
	if g.Digest == "" {
		return errMCPChanged
	}
	if readErr == nil && g.Digest == v.digest {
		return nil
	}
	if err := store.InvalidateMCPGrant(ctx, g); err != nil {
		return errMCPStorage
	}
	return errMCPChanged
}

func authorizeMCP(ctx context.Context, store *localstate.Store, t mcpTarget, permission int64) (mcpSnapshot, error) {
	grants, err := store.MCPGrants(ctx)
	if err != nil {
		return mcpSnapshot{}, errMCPStorage
	}
	g := mcpGrantFor(grants, t)
	if permission == 0 || g.Permissions&permission == 0 {
		return mcpSnapshot{}, errMCPDenied
	}
	v, readErr := readMCPSnapshot(ctx, store, t)
	if err := checkMCPGrant(ctx, store, g, v, readErr); err != nil {
		return mcpSnapshot{}, err
	}
	return v, nil
}

func (v mcpSnapshot) component(name string) (projectconfig.Component, bool) {
	for _, c := range v.manifest.Components {
		if c.Name == name {
			return c, true
		}
	}
	return projectconfig.Component{}, false
}

package desktop

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (p *panelMCP) run(r localstate.MCPRequest, v mcpSnapshot, sourceID int64, component string) {
	defer p.releaseSlot()
	ctx, cancel := context.WithTimeout(p.app.ctx, 2*time.Minute)
	defer cancel()
	target := mcpTarget{r.ProjectID, r.HostID}
	check := func(ctx context.Context) bool {
		latest, err := authorizeMCP(ctx, p.store, target, operationPermission(r.Operation))
		return err == nil && latest.digest == v.digest
	}
	result := "failed"
	if check(ctx) {
		switch r.Operation {
		case "deploy":
			result = p.deploy(ctx, v, r.ID, check)
		case "rollback":
			result = p.rollback(ctx, v, sourceID, component, r.ID)
		default:
			c, ok := v.component(component)
			if ok && p.controlService(ctx, v, c, r.Operation) == nil {
				result = "completed"
			}
		}
	} else {
		result = "configuration-changed"
	}
	finish, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if p.store.FinishMCPRequest(finish, r.ID, result) != nil {
		log.Print("could not record MCP request outcome")
	}
}

func (p *panelMCP) deploy(ctx context.Context, v mcpSnapshot, requestID string, check func(context.Context) bool) string {
	m := v.manifest
	tag, commit, err := m.ReleaseTag(v.project.Directory, time.Now())
	if err != nil {
		return "tag"
	}
	review := &releaseReview{mcpRequestID: requestID, projectName: m.Name, host: v.host, components: m.Components, dockerIndex: m.DockerIndex,
		source: v.source, tag: tag, commit: commit, boundIDs: v.bindings, parallelism: 1, registry: v.registry, mcpCheck: check}
	review.check = checkRelease(ctx, p.store, v.project, m, v.host, tag, false)
	review.check.phase = checkReleaseTags(ctx, p.store, v.host, &review.check)
	if !reviewReady(review) {
		return review.check.phase
	}
	// 人工发布可另行确认复用旧镜像，MCP 授权不包含这项决定。
	if len(review.check.reused) != 0 {
		return "image-tag-in-use"
	}
	if v.registry.Enabled {
		if phase := preflightRegistry(ctx, p.store, v.registry, review.check.images); phase != "" {
			return phase
		}
	}
	if !check(ctx) {
		return "configuration-changed"
	}
	if len(m.Components) > 0 {
		p.app.runApplications(p.store, v.project, review, true)
	} else {
		p.app.runLocalBuild(p.store, v.project, review)
	}
	return "failed"
}

func (p *panelMCP) rollback(ctx context.Context, v mcpSnapshot, id int64, name, requestID string) string {
	tasks, err := p.store.ReadReleaseDetails(ctx, id)
	if err != nil {
		return "failed"
	}
	for _, source := range tasks {
		// ReadReleaseDetails 还会返回同一批次的其他主机，必须精确匹配原任务。
		if source.ID != id || source.ProjectID != v.project.ID || source.HostID != v.host.ID || source.RollbackOf != 0 || source.Cleanup != "" || source.Result == "unknown" {
			continue
		}
		if name == "compose" && source.HasMaterials && len(v.manifest.Builds) > 0 && composeRollbackEligible(source) {
			p.app.executeRollback(p.store, source, []localstate.Host{v.host}, requestID)
			return "failed"
		}
		c, ok := v.component(name)
		if !ok || source.ComponentHostKey != v.host.Fingerprint {
			continue
		}
		for _, old := range source.Components {
			if old.Name == name && old.Kind == c.Kind && old.Unit == c.Unit && old.Directory == c.Directory && old.State == "healthy" {
				p.app.executeComponentRollback(p.store, source, old, v.host, requestID)
				return "failed"
			}
		}
	}
	return "invalid-release"
}

func (p *panelMCP) controlService(ctx context.Context, v mcpSnapshot, c projectconfig.Component, action string) error {
	if !c.Service() || !serviceFile.MatchString(c.Unit+".service") || !slices.Contains([]string{"stop", "start", "restart"}, action) {
		return errMCPDenied
	}
	if pending, err := p.store.PendingDeployment(ctx, v.project.ID, v.host.ID); err != nil || pending {
		return errMCPBusy
	}
	auth, err := hostAuth(v.host, "", hostKey{})
	if err != nil {
		return errMCPDenied
	}
	client, disconnect, _, err := connectSSHHost(ctx, p.store, v.host, v.host.Fingerprint, auth)
	if err != nil || client == nil {
		return errServiceSSH
	}
	defer disconnect()
	// 核对项目历史中的当前版本、文件摘要和实际安装的 unit，不能凭服务名操作同机其他项目。
	task := localstate.ReleaseTask{ProjectID: v.project.ID, HostID: v.host.ID, ComponentHostKey: v.host.Fingerprint}
	old, err := previousApplication(ctx, client, p.store, task, localstate.ComponentVersion{Name: c.Name, Directory: c.Directory, Unit: c.Unit})
	if err != nil || old.Version == "" || old.Kind != c.Kind || checkRemoteComponent(client, c) != "" {
		return errMCPDenied
	}
	unit, err := remoteCommand(client, "cat", "/etc/systemd/system/"+c.Unit+".service")
	if err != nil || string(unit) != systemdUnit(c) {
		return errMCPDenied
	}
	_, err = runServiceCommand(client, c.Unit+".service", action)
	return err
}

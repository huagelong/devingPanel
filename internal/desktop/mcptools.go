package desktop

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpWrite struct {
	mcpTarget
	RequestID string `json:"request_id" jsonschema:"Unique request ID (8-80 letters digits underscores or hyphens). Reuse only when retrying the same request."`
}

type mcpRollbackInput struct {
	mcpWrite
	TaskID    int64  `json:"task_id"`
	Component string `json:"component" jsonschema:"Component name or compose for Docker Compose"`
}

type mcpServiceInput struct {
	mcpWrite
	Component string `json:"component" jsonschema:"Managed service component name"`
	Action    string `json:"action" jsonschema:"start or stop or restart"`
}

type mcpOutput map[string]any

func addPanelTool[T any](s *mcp.Server, name, description string, fn func(context.Context, T) (mcpOutput, error)) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, _ *mcp.CallToolRequest, input T) (*mcp.CallToolResult, mcpOutput, error) {
		result, err := fn(ctx, input)
		return nil, result, err
	})
}

func (p *panelMCP) registerTools(s *mcp.Server) {
	addPanelTool(s, "list_targets", "List projects and bound hosts with read permission.", p.listTargets)
	addPanelTool(s, "check_config", "Check authorization, local release tag and component variable mappings. Returns component summaries or a problem code. No remote checks.", p.checkConfig)
	addPanelTool(s, "list_releases", "Read the last 20 release records on one host.", p.history)
	addPanelTool(s, "deploy", "Build and deploy all configured components to one bound host. Poll request_status for completion.", func(ctx context.Context, in mcpWrite) (mcpOutput, error) {
		return p.submit(ctx, in, "deploy", 0, "")
	})
	addPanelTool(s, "rollback", "Roll back one component to a verified release on this host. Poll request_status.", func(ctx context.Context, in mcpRollbackInput) (mcpOutput, error) {
		if in.TaskID <= 0 {
			return nil, errMCPDenied
		}
		return p.submit(ctx, in.mcpWrite, "rollback", in.TaskID, in.Component)
	})
	addPanelTool(s, "control_service", "Start, stop or restart one project-managed systemd service. Poll request_status.", func(ctx context.Context, in mcpServiceInput) (mcpOutput, error) {
		if !slices.Contains([]string{"start", "stop", "restart"}, in.Action) {
			return nil, errMCPDenied
		}
		return p.submit(ctx, in.mcpWrite, in.Action, 0, in.Component)
	})
	addPanelTool(s, "request_status", "Check a previously submitted write using the same project, host and request ID.", p.requestStatus)
}

func (p *panelMCP) listTargets(ctx context.Context, _ struct{}) (mcpOutput, error) {
	grants, err := p.store.MCPGrants(ctx)
	if err != nil {
		return nil, errMCPStorage
	}
	targets := []mcpOutput{}
	for _, g := range grants {
		if g.Permissions&mcpRead == 0 {
			continue
		}
		v, readErr := readMCPSnapshot(ctx, p.store, mcpTarget{g.ProjectID, g.HostID})
		if err := checkMCPGrant(ctx, p.store, g, v, readErr); err != nil {
			if err == errMCPStorage {
				return nil, err
			}
			continue
		}
		targets = append(targets, mcpOutput{"project_id": g.ProjectID, "project": v.manifest.Name, "host_id": g.HostID, "host": v.host.Name, "deploy": g.Permissions&mcpDeploy != 0, "rollback": g.Permissions&mcpRollback != 0, "service": g.Permissions&mcpService != 0})
	}
	return mcpOutput{"targets": targets}, nil
}

func (p *panelMCP) checkConfig(ctx context.Context, t mcpTarget) (mcpOutput, error) {
	v, err := authorizeMCP(ctx, p.store, t, mcpRead)
	if err != nil {
		return nil, err
	}
	if _, _, err := v.manifest.ReleaseTag(v.project.Directory, time.Now()); err != nil {
		return mcpOutput{"valid": false, "problem": "tag"}, nil
	}
	if v.invalidEnvironment {
		return mcpOutput{"valid": false, "problem": "environment"}, nil
	}
	components := []mcpOutput{}
	for _, c := range v.manifest.Components {
		components = append(components, mcpOutput{"name": c.Name, "kind": c.Kind, "service": c.Service()})
	}
	if len(v.manifest.Builds) > 0 {
		components = append(components, mcpOutput{"name": "compose", "kind": "compose", "service": false})
	}
	return mcpOutput{"valid": true, "components": components}, nil
}

func (p *panelMCP) history(ctx context.Context, t mcpTarget) (mcpOutput, error) {
	if _, err := authorizeMCP(ctx, p.store, t, mcpRead); err != nil {
		return nil, err
	}
	tasks, err := p.store.MCPHistory(ctx, t.ProjectID, t.HostID)
	if err != nil {
		return nil, errMCPStorage
	}
	rows := []mcpOutput{}
	for _, task := range tasks {
		components := []mcpOutput{}
		for _, c := range task.Components {
			components = append(components, mcpOutput{"name": c.Name, "state": c.State})
		}
		rows = append(rows, mcpOutput{"task_id": task.ID, "tag": task.Tag, "created_at": task.CreatedAt, "phase": task.Phase, "result": task.Result, "components": components, "rollback_of": task.RollbackOf})
	}
	return mcpOutput{"releases": rows}, nil
}

func operationPermission(op string) int64 {
	switch op {
	case "deploy":
		return mcpDeploy
	case "rollback":
		return mcpRollback
	case "start", "stop", "restart":
		return mcpService
	}
	return 0
}

var mcpIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,80}$`)

func mcpStatus(r localstate.MCPRequest) mcpOutput {
	return mcpOutput{"request_id": r.ID, "result": r.Result, "task_id": r.TaskID}
}

func (p *panelMCP) requestStatus(ctx context.Context, in mcpWrite) (mcpOutput, error) {
	r, err := p.store.MCPRequest(ctx, in.RequestID)
	if err != nil || r.ID == "" || r.ProjectID != in.ProjectID || r.HostID != in.HostID {
		return nil, errMCPDenied
	}
	if _, err = authorizeMCP(ctx, p.store, in.mcpTarget, operationPermission(r.Operation)); err != nil {
		return nil, err
	}
	return mcpStatus(r), nil
}

func (p *panelMCP) submit(ctx context.Context, in mcpWrite, operation string, taskID int64, component string) (mcpOutput, error) {
	if !mcpIDPattern.MatchString(in.RequestID) {
		return nil, errors.New("Use an 8-80 character request_id containing letters, digits, hyphens or underscores.")
	}
	v, err := authorizeMCP(ctx, p.store, in.mcpTarget, operationPermission(operation))
	if err != nil {
		return nil, err
	}
	c, ok := v.component(component)
	switch operation {
	case "deploy":
	case "rollback":
		if !ok && (component != "compose" || len(v.manifest.Builds) == 0) {
			return nil, errMCPDenied
		}
	default:
		if !ok || !c.Service() {
			return nil, errMCPDenied
		}
	}
	r := localstate.MCPRequest{ID: in.RequestID, ProjectID: in.ProjectID, HostID: in.HostID, Operation: operation, Arguments: fmt.Sprintf("%d/%s", taskID, component), Result: "running"}
	prior, err := p.store.MCPRequest(ctx, r.ID)
	if err != nil {
		return nil, errMCPStorage
	}
	if prior.ID != "" {
		if prior.ProjectID != r.ProjectID || prior.HostID != r.HostID || prior.Operation != operation || prior.Arguments != r.Arguments {
			return nil, errMCPDenied
		}
		return mcpStatus(prior), nil
	}
	if err = p.allowed(ctx, true); err != nil {
		return nil, err
	}
	if err = p.store.BeginMCPRequest(ctx, r); err != nil {
		p.releaseSlot()
		return nil, errMCPStorage
	}
	// 受理后由面板托管，客户端断线不会中断 SSH 切换或导致重发。
	go p.run(r, v, taskID, component)
	return mcpStatus(r), nil
}

func (p *panelMCP) releaseSlot() {
	p.onMain(func() {
		p.app.release.busy.Set(false)
		p.app.mcp.working.Set(false)
	})
}

package localstate

import (
	"context"
	"errors"
)

type MCPGrant struct {
	ProjectID, HostID int64
	Digest            string
	Permissions       int64
}

func (s *Store) MCPTokenRef(ctx context.Context) (string, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key='mcp-token-ref'")
	if err != nil || len(rows.Values) == 0 {
		return "", err
	}
	return rows.Values[0][0].(string), nil
}

func (s *Store) SetMCPTokenRef(ctx context.Context, ref string) error {
	_, err := s.db.Execute(ctx, `INSERT INTO settings(key,value) VALUES('mcp-token-ref',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, ref)
	return err
}

func (s *Store) MCPGrants(ctx context.Context) ([]MCPGrant, error) {
	rows, err := s.db.Query(ctx, "SELECT project_id,host_id,digest,permissions FROM mcp_grants ORDER BY project_id,host_id")
	if err != nil {
		return nil, err
	}
	var grants []MCPGrant
	for _, r := range rows.Values {
		grants = append(grants, MCPGrant{r[0].(int64), r[1].(int64), r[2].(string), r[3].(int64)})
	}
	return grants, nil
}

func (s *Store) InvalidateMCPGrant(ctx context.Context, g MCPGrant) error {
	_, err := s.db.Execute(ctx, `UPDATE mcp_grants SET digest='' WHERE project_id=? AND host_id=? AND digest=? AND permissions=?`, g.ProjectID, g.HostID, g.Digest, g.Permissions)
	return err
}

func (s *Store) SaveMCPGrant(ctx context.Context, g MCPGrant) error {
	if g.Permissions == 0 {
		_, err := s.db.Execute(ctx, "DELETE FROM mcp_grants WHERE project_id=? AND host_id=?", g.ProjectID, g.HostID)
		return err
	}
	result, err := s.db.Execute(ctx, `INSERT INTO mcp_grants(project_id,host_id,digest,permissions)
   SELECT project_id,host_id,?,? FROM project_targets WHERE project_id=? AND host_id=?
   ON CONFLICT(project_id,host_id) DO UPDATE SET digest=excluded.digest, permissions=excluded.permissions`, g.Digest, g.Permissions, g.ProjectID, g.HostID)
	if err == nil && result.Changes != 1 {
		return errors.New("unbound MCP target")
	}
	return err
}

// 写入请求记录后才允许执行。请求号跨重启去重，不记录命令、令牌或变量值。
type MCPRequest struct {
	ID                           string
	ProjectID, HostID            int64
	Operation, Arguments, Result string
	TaskID                       int64
}

func (s *Store) MCPRequest(ctx context.Context, id string) (MCPRequest, error) {
	// 核实可能发生在请求结束或面板重启后。状态查询和重复提交都读同一任务的最新结果。
	rows, err := s.db.Query(ctx, `SELECT r.project_id,r.host_id,r.operation,r.arguments,coalesce(t.result,r.result),r.task_id
		FROM mcp_requests r LEFT JOIN release_tasks t ON r.task_id=t.id AND r.project_id=t.project_id AND r.host_id=t.host_id
		AND r.result='unknown' AND t.result NOT IN ('pending','running') WHERE r.request_id=?`, id)
	if err != nil || len(rows.Values) == 0 {
		return MCPRequest{}, err
	}
	r := rows.Values[0]
	return MCPRequest{id, r[0].(int64), r[1].(int64), r[2].(string), r[3].(string), r[4].(string), r[5].(int64)}, nil
}

func (s *Store) BeginMCPRequest(ctx context.Context, r MCPRequest) error {
	_, err := s.db.Execute(ctx, `INSERT INTO mcp_requests(request_id,project_id,host_id,operation,arguments) VALUES(?,?,?,?,?)`, r.ID, r.ProjectID, r.HostID, r.Operation, r.Arguments)
	return err
}

func (s *Store) FinishMCPRequest(ctx context.Context, id, result string) error {
	// 没有任务的请求保留预检或服务控制结果。
	_, err := s.db.Execute(ctx, `UPDATE mcp_requests SET result=CASE WHEN task_id=0 THEN ? ELSE coalesce(
		(SELECT result FROM release_tasks WHERE id=mcp_requests.task_id AND project_id=mcp_requests.project_id
		AND host_id=mcp_requests.host_id AND result NOT IN ('pending','running')), 'unknown') END WHERE request_id=?`, result, id)
	return err
}

func (s *Store) InterruptMCPRequests(ctx context.Context) error {
	_, err := s.db.Execute(ctx, "UPDATE mcp_requests SET result='unknown' WHERE result='running'")
	return err
}

func (s *Store) MCPHistory(ctx context.Context, projectID, hostID int64) ([]ReleaseTask, error) {
	return s.readReleaseTasks(ctx, "", `WHERE release_tasks.project_id=? AND coalesce(release_batch_targets.host_id,nullif(release_tasks.host_id,0),(SELECT host_id FROM release_remote WHERE task_id=release_tasks.id))=?
 ORDER BY release_tasks.id DESC LIMIT 20`, projectID, hostID)
}

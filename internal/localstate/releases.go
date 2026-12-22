package localstate

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

var ErrBatchTargetCanceled = errors.New("batch target was canceled")

type ReleaseTask struct {
	MCPRequestID                      string `json:"-"`
	Components                        []ComponentVersion
	ComponentHostKey                  string
	ID, ProjectID                     int64
	HostID                            int64
	RollbackOf                        int64
	Project, Host, Tag, Platform      string
	Images                            []string
	OmittedHosts                      []string
	CreatedAt, Phase, Result, Archive string
	HasMaterials                      bool
	Cleanup                           string
	BatchID                           string
	Position                          int64
	Parallelism                       int64
	StartedMS, FinishedMS             int64
	SkipUntilMS                       int64
	CanResumeBatch                    bool
	RegistryRef                       string
	ComposeFailure                    string `json:"-"`
}

func (s *Store) DeploymentProjectKey(ctx context.Context, projectID int64) (string, error) {
	_, err := s.db.Execute(ctx, "INSERT INTO settings (key,value) VALUES ('deployment-id', ?) ON CONFLICT(key) DO NOTHING", rand.Text())
	if err != nil {
		return "", err
	}
	rows, err := s.db.Query(ctx, "SELECT lower(value) FROM settings WHERE key='deployment-id'")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("dp-%s-%d", rows.Values[0][0].(string), projectID), nil
}

func (s *Store) SetReleaseRemote(ctx context.Context, taskID int64, host Host, projectKey, directory string) error {
	insert := releaseRemoteInsert(taskID, host, projectKey, directory)
	result, err := s.db.Execute(ctx, insert.SQL, insert.Args...)
	if err == nil && result.Changes != 1 {
		return fmt.Errorf("release task %d belongs to a different host", taskID)
	}
	return err
}

func releaseRemoteInsert(taskID int64, host Host, projectKey, directory string) sqlite.Statement {
	return sqlite.Statement{SQL: `INSERT INTO release_remote (task_id,host_id,fingerprint,project_key,directory)
		SELECT ?,?,?,?,? WHERE EXISTS (
			SELECT 1 FROM release_tasks WHERE id=? AND host_id IN (0,?)
		) AND NOT EXISTS (
			SELECT 1 FROM release_batch_targets WHERE task_id=? AND host_id<>?
		)`, Args: []any{taskID, host.ID, host.Fingerprint, projectKey, directory, taskID, host.ID, taskID, host.ID}}
}

func (s *Store) BeginReleaseUpload(ctx context.Context, task *ReleaseTask, host Host, key, dir, dockerID string) error {
	insert := releaseRemoteInsert(task.ID, host, key, dir)
	insert.SQL += " AND EXISTS (SELECT 1 FROM release_tasks WHERE id=? AND phase='connecting' AND result='running')"
	insert.Args = append(insert.Args, task.ID)
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		insert,
		{SQL: `INSERT INTO release_evidence (task_id,docker_id,images) SELECT ?,?,'null' WHERE changes()=1`,
			Args: []any{task.ID, dockerID}},
		{SQL: "UPDATE release_tasks SET phase='uploading',archive=? WHERE id=? AND changes()=1",
			Args: []any{task.Archive, task.ID}},
	})
	if err != nil {
		return err
	}
	if results[2].Changes != 1 {
		return fmt.Errorf("release task %d cannot start uploading to this host", task.ID)
	}
	task.Phase = "uploading"
	return nil
}

func releaseInserts(task ReleaseTask) ([]sqlite.Statement, error) {
	images, err := json.Marshal(task.Images)
	if err != nil {
		return nil, err
	}
	omitted, err := json.Marshal(task.OmittedHosts)
	if err != nil {
		return nil, err
	}
	projectID := "?"
	args := []any{task.ProjectID}
	if task.MCPRequestID != "" {
		operation := "deploy"
		if task.RollbackOf != 0 {
			operation = "rollback"
		}
		// 请求必须属于同一项目和主机，且只能关联一次。未匹配时让非空约束回滚整个事务。
		projectID = `(SELECT project_id FROM mcp_requests WHERE project_id=? AND host_id=?
			AND request_id=? AND operation=? AND result='running' AND task_id=0)`
		args = append(args, task.HostID, task.MCPRequestID, operation)
	}
	insert := sqlite.Statement{SQL: `INSERT INTO release_tasks
		(project_id, project_name, host, host_id, tag, platform, images, created_at, phase, result, started_ms, omitted_hosts, registry_ref)
		VALUES (` + projectID + `, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, Args: append(args, task.Project, task.Host, task.HostID,
		task.Tag, task.Platform, string(images), task.CreatedAt, task.Phase, task.Result, task.StartedMS, string(omitted), task.RegistryRef)}
	if task.MCPRequestID == "" {
		return []sqlite.Statement{insert}, nil
	}
	return []sqlite.Statement{insert, {
		SQL: "UPDATE mcp_requests SET task_id=last_insert_rowid() WHERE request_id=?", Args: []any{task.MCPRequestID},
	}}, nil
}

func (s *Store) CreateReleaseTask(ctx context.Context, task ReleaseTask) (ReleaseTask, error) {
	task.StartedMS = time.Now().UnixMilli()
	statements, err := releaseInserts(task)
	if err != nil {
		return task, err
	}
	results, err := s.db.Transaction(ctx, statements)
	if err != nil {
		return task, err
	}
	task.ID = results[0].LastInsertID
	return task, nil
}

func (s *Store) CreateBatchTasks(ctx context.Context, batchID string, parallelism int, tasks []ReleaseTask) error {
	return s.createBatchTasks(ctx, batchID, parallelism, tasks, nil)
}

func (s *Store) CreateReviewedBatch(ctx context.Context, batchID string, parallelism int, tasks []ReleaseTask, bindings []int64) error {
	if len(tasks) == 0 || len(bindings) == 0 {
		return errors.New("empty release plan")
	}
	next := 0
	for _, id := range bindings {
		if next < len(tasks) && tasks[next].HostID == id && tasks[next].ProjectID == tasks[0].ProjectID {
			next++
		}
	}
	if next != len(tasks) {
		return errors.New("release order does not match bindings")
	}
	return s.createBatchTasks(ctx, batchID, parallelism, tasks, bindings)
}

func (s *Store) createBatchTasks(ctx context.Context, batchID string, parallelism int, tasks []ReleaseTask, bindings []int64) error {
	started := time.Now().UnixMilli()
	statements := []sqlite.Statement{{SQL: "INSERT INTO release_batches(id,parallelism) VALUES(?,?)", Args: []any{batchID, parallelism}}}
	if bindings != nil {
		ordered, err := json.Marshal(bindings)
		if err != nil {
			return err
		}
		statements[0] = sqlite.Statement{SQL: `INSERT INTO release_batches(id,parallelism)
			VALUES(?, CASE WHEN (SELECT json_group_array(host_id) FROM
			(SELECT host_id FROM project_targets WHERE project_id=? ORDER BY position))=? THEN ? END)`, Args: []any{batchID, tasks[0].ProjectID, string(ordered), parallelism}}
	}
	insertIndexes := make([]int, len(tasks))
	for index, task := range tasks {
		task.StartedMS = started
		inserts, err := releaseInserts(task)
		if err != nil {
			return err
		}
		insertIndexes[index] = len(statements)
		statements = append(statements, inserts...)
		statements = append(statements, sqlite.Statement{SQL: `INSERT INTO release_batch_targets(task_id,batch_id,position,host_id)
			VALUES(last_insert_rowid(),?,?,nullif(?,0))`, Args: []any{batchID, index + 1, task.HostID}})
	}
	results, err := s.db.Transaction(ctx, statements)
	if err != nil {
		return err
	}
	for index := range tasks {
		tasks[index].ID = results[insertIndexes[index]].LastInsertID
		tasks[index].BatchID = batchID
		tasks[index].Position = int64(index + 1)
		tasks[index].Parallelism = int64(parallelism)
		tasks[index].StartedMS = started
	}
	return nil
}

func (s *Store) StartBatchTarget(ctx context.Context, taskID int64, phase string) error {
	r, err := s.db.Execute(ctx, "UPDATE release_tasks SET result='running',phase=? WHERE id=? AND result='pending'", phase, taskID)
	if err == nil && r.Changes != 1 {
		rows, readErr := s.db.Query(ctx, "SELECT result FROM release_tasks WHERE id=?", taskID)
		if readErr == nil && len(rows.Values) == 1 && rows.Values[0][0] == "canceled" {
			return ErrBatchTargetCanceled
		}
		return fmt.Errorf("release task %d is no longer pending", taskID)
	}
	return err
}

type BatchArchive struct {
	Path, Digest string
}

func (s *Store) StageBatchArtifact(ctx context.Context, taskID int64, archive BatchArchive) error {
	if archive.Path == "" || archive.Digest == "" {
		return errors.New("batch archive path and digest are required")
	}
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `INSERT INTO release_batch_artifacts(batch_id,platform,archive,digest)
			SELECT b.batch_id,t.platform,?,? FROM release_tasks t JOIN release_batch_targets b ON b.task_id=t.id
			WHERE t.id=? AND t.result='running' AND t.phase IN ('building','exporting','registry-push')`, Args: []any{archive.Path, archive.Digest, taskID}},
		{SQL: `WITH target AS (
			SELECT b.task_id, s.batch_id IS NOT NULL AS stopped FROM release_batch_targets b
			LEFT JOIN release_batch_stops s ON s.batch_id=b.batch_id WHERE b.task_id=?
		) UPDATE release_tasks SET result=CASE WHEN (SELECT stopped FROM target) THEN 'canceled' ELSE 'pending' END,
			finished_ms=CASE WHEN (SELECT stopped FROM target) THEN ? ELSE 0 END,
			phase='queued',archive=? WHERE id IN (SELECT task_id FROM target) AND result='running' AND phase IN ('building','exporting','registry-push')`,
			Args: []any{taskID, time.Now().UnixMilli(), archive.Path}},
	})
	if err == nil && results[1].Changes != 1 {
		return fmt.Errorf("release task %d is no longer building", taskID)
	}
	return err
}

func (s *Store) BatchArtifact(ctx context.Context, batchID, platform string) (BatchArchive, error) {
	rows, err := s.db.Query(ctx, "SELECT archive,digest FROM release_batch_artifacts WHERE batch_id=? AND platform=?", batchID, platform)
	if err != nil {
		return BatchArchive{}, err
	}
	if len(rows.Values) != 1 {
		return BatchArchive{}, fmt.Errorf("batch %s has no artifact for %s", batchID, platform)
	}
	return BatchArchive{Path: rows.Values[0][0].(string), Digest: rows.Values[0][1].(string)}, nil
}

func (s *Store) CancelBatchBuild(ctx context.Context, taskID int64) error {
	_, err := s.db.Execute(ctx, "UPDATE release_tasks SET result='canceled',finished_ms=? WHERE id=? AND result='running' AND phase IN ('building','exporting')", time.Now().UnixMilli(), taskID)
	return err
}

func (s *Store) CancelUnresumableBatchTargets(ctx context.Context, batchID string) error {
	_, err := s.db.Execute(ctx, `UPDATE release_tasks SET result='canceled',finished_ms=? WHERE result='pending'
		AND id IN (SELECT task_id FROM release_batch_targets WHERE batch_id=?)
		AND id NOT IN (`+resumableBatchTargets+`)`, time.Now().UnixMilli(), batchID)
	return err
}

func (s *Store) StopBatch(ctx context.Context, batchID string) error {
	_, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: "INSERT INTO release_batch_stops(batch_id) VALUES(?) ON CONFLICT(batch_id) DO NOTHING", Args: []any{batchID}},
		{SQL: `UPDATE release_tasks SET result='canceled',finished_ms=? WHERE result='pending'
			AND id IN (SELECT task_id FROM release_batch_targets WHERE batch_id=?)`, Args: []any{time.Now().UnixMilli(), batchID}},
	})
	return err
}

func (s *Store) UpdateReleaseTask(ctx context.Context, task *ReleaseTask) error {
	if task.BatchID != "" && task.Result == "started" {
		task.Result = "unknown"
	}
	var finished int64
	if task.Result != "running" && task.Result != "unknown" {
		finished = time.Now().UnixMilli()
	}
	result, err := s.db.Execute(ctx, "UPDATE release_tasks SET phase=?, result=?, archive=?, finished_ms=? WHERE id=? AND result='running'",
		task.Phase, task.Result, task.Archive, finished, task.ID)
	if err == nil && result.Changes != 1 {
		return fmt.Errorf("release task %d is not running", task.ID)
	}
	if err == nil {
		task.FinishedMS = finished
	}
	return err
}

func (s *Store) LoadReleaseTasks(ctx context.Context) ([]ReleaseTask, error) {
	// 开始上传前会先保存上传阶段，因此这些阶段可以确认尚未开始远端部署。
	finished := time.Now().UnixMilli()
	if _, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `UPDATE release_tasks SET phase='queued',result='pending'
			WHERE result='running' AND phase='connecting'
			AND NOT EXISTS (SELECT 1 FROM release_remote WHERE task_id=release_tasks.id)
			AND id IN (` + resumableBatchTargets + `)`},
		{SQL: `UPDATE release_tasks SET result='canceled',finished_ms=?
			WHERE result IN ('running','unknown') AND phase IN ('building','batch-health','exporting','connecting')`, Args: []any{finished}},
		{SQL: "UPDATE release_tasks SET result='unknown' WHERE result='running'"},
		{SQL: `UPDATE release_tasks SET result='unknown',finished_ms=0 WHERE result='started'
			AND id IN (SELECT task_id FROM release_batch_targets)`},
		{SQL: "UPDATE release_tasks SET result='canceled',finished_ms=? WHERE result='pending' AND id NOT IN (" + resumableBatchTargets + ")", Args: []any{finished}},
	}); err != nil {
		return nil, err
	}
	return s.ReadReleaseTasks(ctx)
}

func (s *Store) ReadReleaseTasks(ctx context.Context) ([]ReleaseTask, error) {
	return s.readReleaseTasks(ctx, "", "ORDER BY release_tasks.id DESC LIMIT 50")
}

func (s *Store) ReadBatchResults(ctx context.Context, batchID string) ([]ReleaseTask, error) {
	return s.readReleaseTasks(ctx, "", `WHERE release_batch_targets.batch_id=? ORDER BY release_batch_targets.position`, batchID)
}

func (s *Store) ReadReleaseHistory(ctx context.Context) ([]ReleaseTask, error) {
	return s.readReleaseTasks(ctx, `WITH history_records AS (
		SELECT max(t.id) AS newest_id,b.batch_id,
			max(t.result IN ('unknown','pending','running') OR coalesce(c.state,'')='unknown') AS unfinished
		FROM release_tasks t LEFT JOIN release_batch_targets b ON b.task_id=t.id
		LEFT JOIN release_cleanup c ON c.task_id=t.id
		GROUP BY b.batch_id,CASE WHEN b.batch_id IS NULL THEN t.id END
	), recent AS (
		SELECT newest_id FROM history_records
		ORDER BY newest_id DESC LIMIT 50
	) `, `WHERE EXISTS (
		SELECT 1 FROM history_records r
		WHERE (r.unfinished OR r.newest_id IN (SELECT newest_id FROM recent))
		AND (r.newest_id=release_tasks.id OR r.batch_id=release_batch_targets.batch_id)
	) ORDER BY release_tasks.id DESC`)
}

func (s *Store) ReadLatestProjectReleases(ctx context.Context) ([]ReleaseTask, error) {
	return s.readReleaseTasks(ctx, `WITH latest AS (
		SELECT project_id,max(id) AS id FROM release_tasks
		WHERE phase<>'cleanup' GROUP BY project_id
	), selected AS (
		SELECT l.project_id,l.id,b.batch_id FROM latest l
		LEFT JOIN release_batch_targets b ON b.task_id=l.id
	) `, `WHERE EXISTS (
		SELECT 1 FROM selected s WHERE s.project_id=release_tasks.project_id
		AND (s.id=release_tasks.id OR s.batch_id=release_batch_targets.batch_id)
	) ORDER BY release_tasks.id DESC`)
}

const projectReleaseRecords = `WITH project_records AS (
	SELECT max(t.id) AS newest_id,b.batch_id
	FROM release_tasks t LEFT JOIN release_batch_targets b ON t.id=b.task_id
	WHERE t.project_id=?
	GROUP BY b.batch_id,CASE WHEN b.batch_id IS NULL THEN t.id END
) `

func (s *Store) ReadProjectReleasePage(ctx context.Context, projectID int64, page, pageSize int) ([]ReleaseTask, int, error) {
	rows, err := s.db.Query(ctx, projectReleaseRecords+"SELECT count(*) FROM project_records", projectID)
	if err != nil {
		return nil, 0, err
	}
	total := int(rows.Values[0][0].(int64))
	if total == 0 {
		return nil, 0, nil
	}
	page = min(page, (total-1)/pageSize)
	tasks, err := s.readReleaseTasks(ctx, projectReleaseRecords+`, project_page AS (
		SELECT newest_id,batch_id FROM project_records ORDER BY newest_id DESC LIMIT ? OFFSET ?
	) `, `WHERE release_tasks.project_id=? AND EXISTS (
		SELECT 1 FROM project_page p WHERE p.newest_id=release_tasks.id OR p.batch_id=release_batch_targets.batch_id
	) ORDER BY release_tasks.id DESC`, projectID, pageSize, page*pageSize, projectID)
	return tasks, total, err
}

func (s *Store) ReadHistoryPage(ctx context.Context, query, result string, page, pageSize int) ([]ReleaseTask, int, error) {
	if pageSize < 1 || page < 0 {
		return nil, 0, errors.New("invalid release page")
	}
	var args []any
	match := "1"
	for _, term := range strings.Fields(query) {
		match += ` AND instr(lower(t.project_name||' '||t.host||' '||t.tag||' '||t.created_at),lower(?))>0`
		args = append(args, term)
	}
	if result != "" {
		match += " AND t.result=?"
		args = append(args, result)
	}
	prefix := `WITH records AS (
		SELECT max(t.id) AS newest_id,b.batch_id,
		max(t.result IN ('unknown','pending','running') OR coalesce(c.state,'')='unknown') AS unfinished
		FROM release_tasks t LEFT JOIN release_batch_targets b ON b.task_id=t.id
		LEFT JOIN release_cleanup c ON c.task_id=t.id
		GROUP BY b.batch_id,CASE WHEN b.batch_id IS NULL THEN t.id END
		HAVING max(` + match + `)) `
	rows, err := s.db.Query(ctx, prefix+"SELECT count(*) FROM records", args...)
	if err != nil {
		return nil, 0, err
	}
	total := int(rows.Values[0][0].(int64))
	if total == 0 {
		return nil, 0, nil
	}
	page = min(page, (total-1)/pageSize)
	tasks, err := s.readReleaseTasks(ctx, prefix+`, visible AS (
		SELECT newest_id,batch_id FROM records ORDER BY unfinished DESC,newest_id DESC LIMIT ? OFFSET ?
	) `, `WHERE EXISTS (SELECT 1 FROM visible v WHERE v.newest_id=release_tasks.id OR v.batch_id=release_batch_targets.batch_id)
	ORDER BY release_tasks.id DESC`, append(args, pageSize, page*pageSize)...)
	return tasks, total, err
}

func (s *Store) ReadReleaseDetails(ctx context.Context, id int64) ([]ReleaseTask, error) {
	return s.readReleaseTasks(ctx, `WITH selected AS (
		SELECT t.id,t.project_id,b.batch_id FROM release_tasks t LEFT JOIN release_batch_targets b ON t.id=b.task_id WHERE t.id=?
	) `, `WHERE EXISTS (
		SELECT 1 FROM selected s WHERE s.project_id=release_tasks.project_id
		AND (s.id=release_tasks.id OR s.batch_id=release_batch_targets.batch_id)
	) ORDER BY release_batch_targets.position`, id)
}

func (s *Store) readReleaseTasks(ctx context.Context, prefix, suffix string, args ...any) ([]ReleaseTask, error) {
	rows, err := s.db.Query(ctx, prefix+`SELECT release_tasks.id, project_id, project_name, host, tag, platform,
		images, created_at, phase, result, archive, coalesce(source_id,0),
		release_materials.task_id IS NOT NULL AND release_cleanup.task_id IS NULL,coalesce(release_cleanup.state,''),
		coalesce(release_batch_targets.batch_id,''),coalesce(release_batch_targets.position,0),coalesce(release_batches.parallelism,1),
		release_tasks.started_ms,release_tasks.finished_ms,
		coalesce(release_batch_targets.host_id,nullif(release_tasks.host_id,0),
			(SELECT host_id FROM release_remote WHERE task_id=release_tasks.id),0),
		coalesce(release_batch_skips.undo_until_ms,0),
		release_tasks.result='pending' AND release_tasks.id IN (`+resumableBatchTargets+`), release_tasks.omitted_hosts, release_tasks.registry_ref,
		CASE WHEN release_tasks.result IN ('failed','unknown') THEN coalesce((
			SELECT CASE WHEN event.phase='compose-failure' THEN event.result ELSE '' END
			FROM release_events event WHERE event.task_id=release_tasks.id AND event.phase NOT IN ('cleanup','docker-build')
			ORDER BY event.id DESC LIMIT 1 OFFSET 1), '') ELSE '' END,coalesce(rc.snapshot,'[]'),coalesce(rc.fingerprint,'')
		FROM release_tasks LEFT JOIN release_components rc ON release_tasks.id=rc.task_id LEFT JOIN release_rollbacks ON release_tasks.id=release_rollbacks.task_id
		LEFT JOIN release_materials ON release_tasks.id=release_materials.task_id
		LEFT JOIN release_cleanup ON release_tasks.id=release_cleanup.task_id
		LEFT JOIN release_batch_targets ON release_tasks.id=release_batch_targets.task_id
		LEFT JOIN release_batch_skips ON release_batch_skips.task_id=release_tasks.id
		LEFT JOIN release_batches ON release_batch_targets.batch_id=release_batches.id `+suffix, args...)
	if err != nil {
		return nil, err
	}
	tasks := make([]ReleaseTask, 0, len(rows.Values))
	for _, row := range rows.Values {
		task := ReleaseTask{
			ID: row[0].(int64), ProjectID: row[1].(int64), Project: row[2].(string), Host: row[3].(string),
			Tag: row[4].(string), Platform: row[5].(string), CreatedAt: row[7].(string),
			Phase: row[8].(string), Result: row[9].(string), Archive: row[10].(string),
			RollbackOf:   row[11].(int64),
			HasMaterials: row[12].(int64) == 1,
			Cleanup:      row[13].(string),
			BatchID:      row[14].(string), Position: row[15].(int64),
			Parallelism: row[16].(int64),
			StartedMS:   row[17].(int64), FinishedMS: row[18].(int64),
			HostID:         row[19].(int64),
			SkipUntilMS:    row[20].(int64),
			CanResumeBatch: row[21].(int64) != 0, RegistryRef: row[23].(string),
			ComposeFailure: row[24].(string),
		}
		task.ComponentHostKey = row[26].(string)
		if err := json.Unmarshal([]byte(row[25].(string)), &task.Components); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(row[6].(string)), &task.Images); err != nil {
			return nil, fmt.Errorf("decode images for release task %d: %w", task.ID, err)
		}
		if err := json.Unmarshal([]byte(row[22].(string)), &task.OmittedHosts); err != nil {
			return nil, fmt.Errorf("decode omitted hosts for release task %d: %w", task.ID, err)
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func (s *Store) CreateRollbackTask(ctx context.Context, task ReleaseTask, evidence ReleaseEvidence) (ReleaseTask, error) {
	task.HostID = evidence.HostID
	task.StartedMS = time.Now().UnixMilli()
	statements, err := releaseInserts(task)
	if err != nil {
		return task, err
	}
	images, err := json.Marshal(evidence.ServiceImages)
	if err != nil {
		return task, err
	}
	// 子表使用任务 ID 作为整数主键，后续插入沿用同一个 rowid。
	statements = append(statements,
		sqlite.Statement{SQL: "INSERT INTO release_rollbacks (task_id,source_id) VALUES (last_insert_rowid(),?)",
			Args: []any{task.RollbackOf}},
		sqlite.Statement{SQL: "INSERT INTO release_remote (task_id,host_id,fingerprint,project_key,directory) VALUES (last_insert_rowid(),?,?,?,?)",
			Args: []any{evidence.HostID, evidence.Fingerprint, evidence.ProjectKey, evidence.Directory}},
		sqlite.Statement{SQL: "INSERT INTO release_evidence (task_id,docker_id,images) VALUES (last_insert_rowid(),?,?)",
			Args: []any{evidence.DockerID, string(images)}},
	)
	// 单组件回滚没有 Docker 证据。任务和组件快照必须同时落库，重启后才能核实。
	if len(task.Components) > 0 {
		if evidence.Fingerprint == "" || len(task.Components) != 1 || evidence.DockerID != "" {
			return task, errors.New("invalid component rollback evidence")
		}
		task.ComponentHostKey = evidence.Fingerprint
		snapshot, err := json.Marshal(task.Components)
		if err != nil {
			return task, err
		}
		statements = append(statements, sqlite.Statement{
			SQL:  "INSERT INTO release_components(task_id,fingerprint,snapshot) VALUES(last_insert_rowid(),?,?)",
			Args: []any{task.ComponentHostKey, string(snapshot)},
		})
	}
	results, err := s.db.Transaction(ctx, statements)
	if err != nil {
		return task, err
	}
	task.ID = results[0].LastInsertID
	return task, nil
}

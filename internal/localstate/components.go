package localstate

import (
	"context"
	"encoding/json"
	"errors"
)

// 仅保存核实远端版本所需的元数据。命令、启动参数及变量值不写入历史。
type ComponentVersion struct {
	Name, Kind, Directory, Unit, Health, Version, Digest, FilesDigest, State string
	Timeout                                                                  int
}

func (s *Store) SaveComponents(ctx context.Context, task ReleaseTask) error {
	if task.ComponentHostKey == "" || len(task.Components) == 0 {
		return errors.New("missing component evidence")
	}
	data, err := json.Marshal(task.Components)
	if err != nil {
		return err
	}
	result, err := s.db.Execute(ctx, `INSERT INTO release_components(task_id,fingerprint,snapshot)
 SELECT id,?,? FROM release_tasks WHERE id=? AND host_id=? AND result IN ('running','unknown')
 ON CONFLICT(task_id) DO UPDATE SET snapshot=excluded.snapshot WHERE fingerprint=excluded.fingerprint`,
		task.ComponentHostKey, string(data), task.ID, task.HostID)
	if err == nil && result.Changes != 1 {
		return errors.New("component release target changed")
	}
	return err
}

// 单独重发 Compose 前，避免覆盖未核实混合发布的容器和版本证据。
func (s *Store) PendingMixedCompose(ctx context.Context, project, host int64) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT 1 FROM release_tasks t JOIN release_components c ON c.task_id=t.id
		WHERE t.project_id=? AND t.host_id=? AND t.result IN ('running','unknown')
		AND EXISTS(SELECT 1 FROM json_each(c.snapshot) j WHERE json_extract(j.value,'$.Kind')='compose')
		LIMIT 1`, project, host)
	if err != nil {
		return false, err
	}
	return len(rows.Values) != 0, nil
}

func (s *Store) ComponentHistory(ctx context.Context, project, host int64, name string) ([]ReleaseTask, error) {
	return s.readReleaseTasks(ctx, "", `WHERE release_tasks.project_id=? AND release_tasks.host_id=?
 AND EXISTS(SELECT 1 FROM json_each(rc.snapshot) j WHERE json_extract(j.value,'$.Name')=?)
 ORDER BY release_tasks.id DESC`, project, host, name)
}

// 混合发布中，后续组件失败或跳过主机时，已通过检查且未回滚的 Compose 仍是有效版本。
// 恢复、保留和镜像保护必须按同一条件识别这些记录。t 为 release_tasks 的别名。
const verifiedComposeResult = `(t.result IN ('healthy','started') OR
	(t.result IN ('failed','skipped') AND EXISTS(
		SELECT 1 FROM release_components rc, json_each(rc.snapshot) j
		WHERE rc.task_id=t.id AND json_extract(j.value,'$.Kind')='compose'
		AND json_extract(j.value,'$.State')='healthy'
	)))`

func (s *Store) PreviousCompose(ctx context.Context, project, host, before int64) (ReleaseTask, error) {
	// 按最后一次生效的 Compose 操作找版本。手动回滚复用源任务的归档，单个应用回滚没有 Docker 实例。
	tasks, err := s.readReleaseTasks(ctx, "", `WHERE release_tasks.id=(
		SELECT coalesce(rb.source_id,t.id) FROM release_tasks t
		JOIN release_evidence e ON e.task_id=t.id AND e.docker_id<>''
		LEFT JOIN release_rollbacks rb ON rb.task_id=t.id
		WHERE t.project_id=? AND t.host_id=? AND t.id<? AND `+verifiedComposeResult+`
		ORDER BY t.id DESC LIMIT 1
	) AND release_materials.task_id IS NOT NULL AND release_cleanup.task_id IS NULL`, project, host, before)
	if err != nil {
		return ReleaseTask{}, err
	}
	if len(tasks) == 0 {
		return ReleaseTask{}, errors.New("no earlier compose release")
	}
	return tasks[0], nil
}

func (s *Store) ReadyAfterBuild(ctx context.Context, id int64) error {
	result, err := s.db.Execute(ctx, `UPDATE release_tasks SET phase='queued',result='pending' WHERE id=? AND result='running' AND phase='building'
 AND NOT EXISTS(SELECT 1 FROM release_batch_stops JOIN release_batch_targets USING(batch_id) WHERE task_id=?)`, id, id)
	if err == nil && result.Changes != 1 {
		return ErrBatchTargetCanceled
	}
	return err
}

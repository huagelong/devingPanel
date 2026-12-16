package localstate

import (
	"context"
	"encoding/hex"
	"errors"
)

const resumableBatchTargets = `SELECT t.id FROM release_tasks t
	JOIN release_batch_targets b ON b.task_id=t.id
	WHERE NOT EXISTS (SELECT 1 FROM release_batch_stops WHERE batch_id=b.batch_id)
	AND NOT EXISTS (
		SELECT 1 FROM release_batch_targets peer JOIN release_tasks pt ON pt.id=peer.task_id
		LEFT JOIN release_batch_inputs i ON i.task_id=peer.task_id
		LEFT JOIN release_batch_artifacts a ON a.batch_id=peer.batch_id AND a.platform=pt.platform
		WHERE peer.batch_id=b.batch_id AND (peer.host_id IS NULL OR i.task_id IS NULL OR coalesce(a.digest,'')='')
	)`

func (s *Store) BatchTargetSuperseded(ctx context.Context, task ReleaseTask) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT 1 FROM release_tasks t JOIN release_remote r ON r.task_id=t.id
		WHERE t.id>? AND t.project_id=? AND r.host_id=? LIMIT 1`, task.ID, task.ProjectID, task.HostID)
	return len(rows.Values) > 0, err
}

func (s *Store) SaveBatchInputs(ctx context.Context, taskID int64, digest []byte, commit string) error {
	if len(digest) != 32 {
		return errors.New("invalid batch input digest")
	}
	_, err := s.db.Execute(ctx, "INSERT INTO release_batch_inputs(task_id,digest,git_commit) VALUES(?,?,?)", taskID, hex.EncodeToString(digest), commit)
	return err
}

func (s *Store) BatchInputs(ctx context.Context, taskID int64) (digest []byte, commit string, err error) {
	rows, err := s.db.Query(ctx, "SELECT digest,git_commit FROM release_batch_inputs WHERE task_id=?", taskID)
	if err != nil {
		return nil, "", err
	}
	if len(rows.Values) != 1 {
		return nil, "", errors.New("batch task has no saved inputs")
	}
	digest, err = hex.DecodeString(rows.Values[0][0].(string))
	return digest, rows.Values[0][1].(string), err
}

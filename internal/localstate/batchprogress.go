package localstate

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

const BatchSkipUndoWindow = 8 * time.Second

var ErrBatchSkipUnavailable = errors.New("skip or undo is no longer available")

var ErrBatchRetryUnavailable = errors.New("retry is no longer available")

func (s *Store) ClaimBatchRetry(ctx context.Context, task ReleaseTask, phase string) error {
	result, err := s.db.Execute(ctx, `UPDATE release_tasks SET result='running',phase=?,finished_ms=0
		WHERE id=? AND phase=? AND result='failed' AND EXISTS (
			SELECT 1 FROM release_batch_targets b WHERE b.task_id=release_tasks.id AND b.batch_id=?
			AND NOT EXISTS (SELECT 1 FROM release_batch_stops WHERE batch_id=b.batch_id)
			AND NOT EXISTS (SELECT 1 FROM release_batch_targets peer JOIN release_tasks pt ON pt.id=peer.task_id
				WHERE peer.batch_id=b.batch_id AND pt.result IN ('unknown','running','started'))
			AND NOT EXISTS (
				SELECT 1 FROM release_tasks newer JOIN release_remote remote ON remote.task_id=newer.id
				WHERE newer.id>release_tasks.id AND newer.project_id=release_tasks.project_id
				AND remote.host_id=coalesce(b.host_id,nullif(release_tasks.host_id,0),
					(SELECT host_id FROM release_remote WHERE task_id=release_tasks.id))
			)
		)`, phase, task.ID, task.Phase, task.BatchID)
	if err == nil && result.Changes != 1 {
		return ErrBatchRetryUnavailable
	}
	return err
}

func (s *Store) SkipBatchTarget(ctx context.Context, batchID string, taskID int64, now time.Time) error {
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `INSERT INTO release_batch_skips(task_id,undo_until_ms)
			SELECT t.id,? FROM release_tasks t JOIN release_batch_targets b ON b.task_id=t.id
			WHERE t.id=? AND b.batch_id=? AND t.result='failed'
			AND NOT EXISTS (SELECT 1 FROM release_batch_stops WHERE batch_id=b.batch_id)
			AND NOT EXISTS (SELECT 1 FROM release_batch_targets peer JOIN release_tasks pt ON pt.id=peer.task_id
				WHERE peer.batch_id=b.batch_id AND pt.result IN ('unknown','running','started'))
			ON CONFLICT(task_id) DO NOTHING`, Args: []any{now.Add(BatchSkipUndoWindow).UnixMilli(), taskID, batchID}},
		{SQL: `UPDATE release_tasks SET result='skipped' WHERE id=? AND result='failed'
			AND changes()=1`, Args: []any{taskID}},
	})
	if err == nil && results[1].Changes != 1 {
		return ErrBatchSkipUnavailable
	}
	return err
}

func (s *Store) UndoBatchSkip(ctx context.Context, batchID string, taskID int64, now time.Time) error {
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `UPDATE release_tasks SET result='failed' WHERE id=? AND result='skipped' AND EXISTS (
			SELECT 1 FROM release_batch_skips k JOIN release_batch_targets b ON b.task_id=k.task_id
			WHERE k.task_id=release_tasks.id AND b.batch_id=? AND k.undo_until_ms>?
			AND NOT EXISTS (SELECT 1 FROM release_batch_stops WHERE batch_id=b.batch_id)
		)`, Args: []any{taskID, batchID, now.UnixMilli()}},
		{SQL: "DELETE FROM release_batch_skips WHERE task_id=? AND changes()=1", Args: []any{taskID}},
	})
	if err == nil && results[0].Changes != 1 {
		return ErrBatchSkipUnavailable
	}
	return err
}

type BatchProgress struct {
	Stopped, Failed, Unknown bool
	UndoUntilMS              int64
}

func (s *Store) BatchProgress(ctx context.Context, batchID string) (BatchProgress, error) {
	rows, err := s.db.Query(ctx, `SELECT EXISTS(SELECT 1 FROM release_batch_stops WHERE batch_id=?),
		coalesce(max(t.result='failed'),0),coalesce(max(t.result IN ('unknown','started')),0),coalesce(max(k.undo_until_ms),0)
		FROM release_batch_targets b JOIN release_tasks t ON t.id=b.task_id
		LEFT JOIN release_batch_skips k ON k.task_id=t.id WHERE b.batch_id=?`, batchID, batchID)
	if err != nil {
		return BatchProgress{}, err
	}
	row := rows.Values[0]
	return BatchProgress{Stopped: row[0].(int64) != 0, Failed: row[1].(int64) != 0, Unknown: row[2].(int64) != 0, UndoUntilMS: row[3].(int64)}, nil
}

func (s *Store) ClaimBatchWave(ctx context.Context, batchID string, first, size, pending int) (bool, error) {
	result, err := s.db.Execute(ctx, `WITH wave AS MATERIALIZED (
		SELECT b.task_id FROM release_batch_targets b JOIN release_tasks t ON t.id=b.task_id
		WHERE b.batch_id=? AND b.position>=? AND b.position<? AND t.result='pending'
		AND NOT EXISTS (SELECT 1 FROM release_batch_stops WHERE batch_id=b.batch_id)
		AND NOT EXISTS (SELECT 1 FROM release_batch_targets peer JOIN release_tasks pt ON pt.id=peer.task_id
			WHERE peer.batch_id=b.batch_id AND pt.result IN ('failed','unknown','running','started'))
	) UPDATE release_tasks SET phase='connecting',result='running'
	WHERE id IN (SELECT task_id FROM wave) AND (SELECT count(*) FROM wave)=?`,
		batchID, first, first+size, pending)
	return err == nil && result.Changes == int64(pending), err
}

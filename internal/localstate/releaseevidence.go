package localstate

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type ReleaseEvidence struct {
	HostID                                       int64
	Fingerprint, ProjectKey, Directory, DockerID string
	ServiceImages                                map[string]string
}

type ReleaseFile struct {
	Name, Digest string
}

type ReleaseMaterials struct {
	Files         []ReleaseFile
	ArchiveDigest string
}

func (s *Store) SaveReleaseMaterials(ctx context.Context, taskID int64, materials ReleaseMaterials) error {
	data, err := json.Marshal(materials.Files)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(ctx, "INSERT INTO release_materials (task_id,files,archive_digest) VALUES (?,?,?)",
		taskID, string(data), materials.ArchiveDigest)
	return err
}

func (s *Store) ReleaseMaterials(ctx context.Context, taskID int64) (ReleaseMaterials, error) {
	return s.releaseMaterials(ctx, taskID, "")
}

func (s *Store) PendingCleanupMaterials(ctx context.Context, taskID int64) (ReleaseMaterials, error) {
	return s.releaseMaterials(ctx, taskID, "unknown")
}

func (s *Store) UntaggedReleaseMaterials(ctx context.Context, taskID int64) (ReleaseMaterials, error) {
	return s.releaseMaterials(ctx, taskID, "untagged")
}

func (s *Store) releaseMaterials(ctx context.Context, taskID int64, cleanup string) (ReleaseMaterials, error) {
	rows, err := s.db.Query(ctx, `SELECT files,archive_digest FROM release_materials
		LEFT JOIN release_cleanup USING (task_id) WHERE task_id=? AND coalesce(state,'')=?`, taskID, cleanup)
	if err != nil {
		return ReleaseMaterials{}, err
	}
	if len(rows.Values) != 1 {
		return ReleaseMaterials{}, errors.New("release has no material digests")
	}
	materials := ReleaseMaterials{ArchiveDigest: rows.Values[0][1].(string)}
	err = json.Unmarshal([]byte(rows.Values[0][0].(string)), &materials.Files)
	return materials, err
}

func (s *Store) PendingDeployment(ctx context.Context, projectID, hostID int64) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT 1 FROM release_tasks t LEFT JOIN release_remote r ON t.id=r.task_id LEFT JOIN release_components c ON t.id=c.task_id
		WHERE t.project_id=? AND coalesce(r.host_id,t.host_id)=? AND (r.task_id IS NOT NULL OR c.task_id IS NOT NULL) AND t.result IN ('unknown','running') LIMIT 1`, projectID, hostID)
	if err != nil {
		return false, err
	}
	return len(rows.Values) != 0, nil
}

func (s *Store) SaveReleaseEvidence(ctx context.Context, taskID int64, dockerID string, images map[string]string) error {
	data, err := json.Marshal(images)
	if err != nil {
		return err
	}
	result, err := s.db.Execute(ctx, `INSERT INTO release_evidence (task_id,docker_id,images) VALUES (?,?,?)
		ON CONFLICT(task_id) DO UPDATE SET images=excluded.images
		WHERE docker_id=excluded.docker_id AND images='null'`, taskID, dockerID, string(data))
	if err == nil && result.Changes != 1 {
		return errors.New("release evidence already exists or Docker identity changed")
	}
	return err
}

func (s *Store) ResolveInterruptedTransfer(ctx context.Context, task *ReleaseTask) error {
	var phase string
	switch task.Phase {
	case "uploading":
		phase = "verified-upload"
	case "loading":
		phase = "verified-load"
	default:
		return errors.New("release was not interrupted during transfer")
	}
	finished := time.Now().UnixMilli()
	result, err := s.db.Execute(ctx, `UPDATE release_tasks SET result='failed',phase=?,finished_ms=?
		WHERE id=? AND result='unknown' AND phase=?`, phase, finished, task.ID, task.Phase)
	if err != nil {
		return err
	}
	if result.Changes != 1 {
		return errors.New("transfer is no longer awaiting verification")
	}
	task.Result, task.Phase, task.FinishedMS = "failed", phase, finished
	return nil
}

func (s *Store) ReleaseEvidence(ctx context.Context, taskID int64) (ReleaseEvidence, error) {
	rows, err := s.db.Query(ctx, `SELECT host_id,fingerprint,project_key,directory,docker_id,images
		FROM release_remote JOIN release_evidence USING(task_id) WHERE task_id=?`, taskID)
	if err != nil {
		return ReleaseEvidence{}, err
	}
	if len(rows.Values) != 1 {
		return ReleaseEvidence{}, errors.New("release has no saved deployment evidence")
	}
	row := rows.Values[0]
	evidence := ReleaseEvidence{
		HostID: row[0].(int64), Fingerprint: row[1].(string), ProjectKey: row[2].(string),
		Directory: row[3].(string), DockerID: row[4].(string),
	}
	err = json.Unmarshal([]byte(row[5].(string)), &evidence.ServiceImages)
	return evidence, err
}

func (s *Store) ResolveReleaseTask(ctx context.Context, task *ReleaseTask, phase, outcome string) error {
	switch {
	case phase == "verified" && (outcome == "healthy" || outcome == "started"):
	case phase == "health-check" && outcome == "failed":
	default:
		return errors.New("release verification result is inconclusive")
	}
	finished := time.Now().UnixMilli()
	result, err := s.db.Execute(ctx, `UPDATE release_tasks SET result=?,phase=?,finished_ms=? WHERE id=? AND result='unknown'
		AND (? <> 'started' OR NOT EXISTS (SELECT 1 FROM release_batch_targets WHERE task_id=release_tasks.id))`,
		outcome, phase, finished, task.ID, outcome)
	if err != nil {
		return err
	}
	if result.Changes != 1 {
		return errors.New("release is no longer awaiting verification")
	}
	task.Result, task.Phase, task.FinishedMS = outcome, phase, finished
	return nil
}

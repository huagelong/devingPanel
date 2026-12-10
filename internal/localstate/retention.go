package localstate

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

type RetentionVersion struct {
	ReleaseTask
	HostID  int64
	Rank    int
	Cleanup string
}

func (s *Store) ReleaseImagesShared(ctx context.Context, taskID int64, dockerID string) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT 1 FROM release_tasks source
		JOIN release_evidence peer ON peer.docker_id=? AND peer.task_id<>source.id
		JOIN release_tasks other ON other.id=peer.task_id
		LEFT JOIN release_cleanup c ON c.task_id=other.id
		JOIN json_each(source.images) a
		JOIN json_each(other.images) b ON b.value=a.value
		WHERE source.id=? AND coalesce(c.state,'')<>'cleaned' LIMIT 1`, dockerID, taskID)
	return len(rows.Values) != 0, err
}

// ProtectedImageReferences includes the tags and image IDs of releases whose
// materials have not been cleaned. Host aliases can share a Docker engine.
func (s *Store) ProtectedImageReferences(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT t.images, coalesce(e.images,'null')
		FROM release_tasks t
		LEFT JOIN release_evidence e ON e.task_id=t.id
		LEFT JOIN release_cleanup c ON c.task_id=t.id
		WHERE coalesce(c.state,'') <> 'cleaned'
		AND (e.task_id IS NOT NULL OR t.result IN ('running','pending','unknown','healthy','started'))`)
	if err != nil {
		return nil, err
	}
	protected := make(map[string]bool)
	for _, row := range rows.Values {
		var tags []string
		var ids map[string]string
		if err := json.Unmarshal([]byte(row[0].(string)), &tags); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(row[1].(string)), &ids); err != nil {
			return nil, err
		}
		for _, tag := range tags {
			protected[tag] = true
		}
		for _, id := range ids {
			protected[id] = true
		}
	}
	return protected, nil
}

func (s *Store) RetentionCount(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key='release-retention'")
	if err != nil || len(rows.Values) == 0 {
		return 3, err
	}
	value, err := strconv.Atoi(rows.Values[0][0].(string))
	return value, err
}

type CleanupSchedule struct {
	Enabled    bool
	Last, Next time.Time
}

func (s *Store) CleanupSchedule(ctx context.Context) (CleanupSchedule, error) {
	var schedule CleanupSchedule
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key='automatic-cleanup'")
	if err != nil || len(rows.Values) == 0 {
		return schedule, err
	}
	err = json.Unmarshal([]byte(rows.Values[0][0].(string)), &schedule)
	return schedule, err
}

func (s *Store) SaveRetentionPolicy(ctx context.Context, count int, schedule CleanupSchedule) error {
	data, err := json.Marshal(schedule)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(ctx, `INSERT INTO settings (key,value) VALUES ('release-retention',?),('automatic-cleanup',?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, strconv.Itoa(count), string(data))
	return err
}

func (s *Store) RetentionVersions(ctx context.Context) ([]RetentionVersion, error) {
	rows, err := s.db.Query(ctx, `SELECT t.id,t.project_id,t.project_name,t.host,t.tag,t.archive,r.host_id,
		row_number() OVER (PARTITION BY t.project_id,r.host_id ORDER BY t.id DESC),
		coalesce(c.state,''),m.task_id IS NOT NULL,t.images
		FROM release_tasks t JOIN release_remote r ON r.task_id=t.id
		LEFT JOIN release_rollbacks b ON b.task_id=t.id
		LEFT JOIN release_materials m ON m.task_id=t.id
		LEFT JOIN release_cleanup c ON c.task_id=t.id
		WHERE b.task_id IS NULL AND t.result IN ('healthy','started')
		AND coalesce(c.state,'') <> 'cleaned' ORDER BY t.id DESC`)
	if err != nil {
		return nil, err
	}
	versions := make([]RetentionVersion, 0, len(rows.Values))
	for _, row := range rows.Values {
		version := RetentionVersion{
			ReleaseTask: ReleaseTask{ID: row[0].(int64), ProjectID: row[1].(int64), Project: row[2].(string),
				Host: row[3].(string), Tag: row[4].(string), Archive: row[5].(string), HasMaterials: row[9].(int64) != 0},
			HostID: row[6].(int64), Rank: int(row[7].(int64)), Cleanup: row[8].(string),
		}
		if err := json.Unmarshal([]byte(row[10].(string)), &version.Images); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, nil
}

func (s *Store) BeginCleanup(ctx context.Context, id int64) error {
	result, err := s.db.Execute(ctx, `INSERT INTO release_cleanup (task_id,state) VALUES (?,'unknown')
		ON CONFLICT(task_id) DO NOTHING`, id)
	if err == nil && result.Changes != 1 {
		return errors.New("cleanup already started for this release")
	}
	return err
}

func (s *Store) FinishCleanup(ctx context.Context, id int64) error {
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `DELETE FROM release_materials WHERE task_id=?
			AND task_id IN (SELECT task_id FROM release_cleanup WHERE state='unknown')`, Args: []any{id}},
		{SQL: `UPDATE release_tasks SET archive=''
			WHERE (id=? OR id IN (SELECT task_id FROM release_rollbacks WHERE source_id=?))
			AND EXISTS (SELECT 1 FROM release_cleanup WHERE task_id=? AND state='unknown')`, Args: []any{id, id, id}},
		{SQL: "UPDATE release_cleanup SET state='cleaned' WHERE task_id=? AND state='unknown'", Args: []any{id}},
	})
	if err == nil && results[2].Changes != 1 {
		return errors.New("cleanup is no longer awaiting verification")
	}
	return err
}

func (s *Store) ArchiveUsedByAnotherRelease(ctx context.Context, archive string, taskID int64) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT 1 FROM release_tasks
		WHERE archive=? AND id<>? AND id NOT IN (SELECT task_id FROM release_rollbacks WHERE source_id=?) LIMIT 1`,
		archive, taskID, taskID)
	return len(rows.Values) != 0, err
}

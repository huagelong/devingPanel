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
	Component *ComponentVersion
	ReleaseTask
	Rank int
}

const rankedReleases = `WITH ranked AS (
	SELECT t.id, r.host_id, coalesce(c.state,'') AS cleanup, m.task_id IS NOT NULL AS materials,
		1 + count(*) FILTER (WHERE c.task_id IS NULL) OVER (
			PARTITION BY t.project_id,r.host_id,m.task_id IS NOT NULL
			ORDER BY t.id DESC ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING) AS position
	FROM release_tasks t JOIN release_remote r ON r.task_id=t.id
	LEFT JOIN release_rollbacks b ON b.task_id=t.id
	LEFT JOIN release_materials m ON m.task_id=t.id
	LEFT JOIN release_cleanup c ON c.task_id=t.id
	WHERE b.task_id IS NULL AND ` + verifiedComposeResult + ` AND coalesce(c.state,'')<>'cleaned'
) `

func (version RetentionVersion) CleanupEligible(count int) bool {
	return count > 0 && version.HasMaterials && (version.Cleanup == "untagged" || version.Cleanup == "" && version.Rank > count)
}

func (s *Store) ProtectedImageReferences(ctx context.Context, dockerID string, cleaningTaskID int64) (map[string]bool, error) {
	count, err := s.RetentionCount(ctx)
	if err != nil || count < 1 || dockerID == "" {
		return nil, errors.New("cannot verify image retention policy or Docker instance")
	}
	rows, err := s.db.Query(ctx, rankedReleases+`SELECT t.images, coalesce(e.images,'null')
		FROM release_tasks t
		LEFT JOIN release_evidence e ON e.task_id=t.id
		LEFT JOIN release_cleanup c ON c.task_id=t.id
		LEFT JOIN ranked ON ranked.id=t.id
		LEFT JOIN release_rollbacks b ON b.task_id=t.id
		WHERE (coalesce(e.docker_id,'')='' OR e.docker_id=?) AND t.id<>?
		AND coalesce(c.state,'') <> 'cleaned' AND (
			t.result IN ('running','pending','unknown') OR c.state='unknown'
			OR (`+verifiedComposeResult+` AND b.task_id IS NULL AND coalesce(c.state,'')='' AND
				(ranked.position IS NULL OR (ranked.materials AND ranked.position<=?) OR coalesce(e.docker_id,'')=''))
		)`, dockerID, cleaningTaskID, count)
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

func (s *Store) RecordRemovedImageTag(ctx context.Context, dockerID string, aliases []string) error {
	tags, err := json.Marshal(aliases)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(ctx, `INSERT INTO release_cleanup(task_id,state)
		SELECT t.id,'untagged' FROM release_tasks t
		JOIN release_evidence e ON e.task_id=t.id
		JOIN json_each(t.images) image
		WHERE e.docker_id=? AND image.value IN (SELECT value FROM json_each(?)) AND `+verifiedComposeResult+`
		AND NOT EXISTS(SELECT 1 FROM release_rollbacks b WHERE b.task_id=t.id)
		ON CONFLICT(task_id) DO NOTHING`, dockerID, string(tags))
	return err
}

func (s *Store) FailedReleaseTags(ctx context.Context, projectID, hostID int64, dockerID string) ([]string, error) {
	if projectID == 0 || hostID == 0 || dockerID == "" {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, `SELECT t.images
		FROM release_tasks t
		JOIN release_remote r ON r.task_id=t.id
		JOIN release_evidence e ON e.task_id=t.id
		LEFT JOIN release_rollbacks b ON b.task_id=t.id
		WHERE t.project_id=? AND r.host_id=? AND e.docker_id=?
			AND t.result='failed' AND b.task_id IS NULL
		ORDER BY t.id DESC
		LIMIT 20`, projectID, hostID, dockerID)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var result []string
	for _, row := range rows.Values {
		var tags []string
		if err := json.Unmarshal([]byte(row[0].(string)), &tags); err != nil {
			return nil, err
		}
		for _, tag := range tags {
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			result = append(result, tag)
		}
	}
	return result, nil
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
	rows, err := s.db.Query(ctx, rankedReleases+`SELECT t.id,t.project_id,t.project_name,t.host,t.tag,t.archive,
		r.host_id,r.position,r.cleanup,r.materials,t.images
		FROM ranked r JOIN release_tasks t ON t.id=r.id ORDER BY t.id DESC`)
	if err != nil {
		return nil, err
	}
	versions := make([]RetentionVersion, 0, len(rows.Values))
	for _, row := range rows.Values {
		version := RetentionVersion{
			ReleaseTask: ReleaseTask{ID: row[0].(int64), ProjectID: row[1].(int64), Project: row[2].(string),
				Host: row[3].(string), Tag: row[4].(string), Archive: row[5].(string), HasMaterials: row[9].(int64) != 0,
				HostID: row[6].(int64), Cleanup: row[8].(string)}, Rank: int(row[7].(int64)),
		}
		if err := json.Unmarshal([]byte(row[10].(string)), &version.Images); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	tasks, err := s.readReleaseTasks(ctx, "", `WHERE rc.task_id IS NOT NULL AND release_rollbacks.task_id IS NULL AND release_tasks.result IN ('healthy','failed','skipped') ORDER BY release_tasks.id DESC`)
	if err != nil {
		return nil, err
	}
	type group struct {
		project, host int64
		name          string
	}
	rank := map[group]int{}
	for _, task := range tasks {
		for _, v := range task.Components {
			if v.Kind == "compose" || v.State != "healthy" || v.FilesDigest == "" {
				continue
			}
			key := group{task.ProjectID, task.HostID, v.Name}
			rank[key]++
			app := task
			app.Cleanup = ""
			app.HasMaterials = true
			versions = append(versions, RetentionVersion{ReleaseTask: app, Component: &v, Rank: rank[key]})
		}
	}
	return versions, nil
}

// 只标记被清理的组件，同一次发布中的其他组件仍然可以回滚。
func (s *Store) MarkComponentRemoved(ctx context.Context, taskID int64, version string) error {
	r, err := s.db.Execute(ctx, `UPDATE release_components SET snapshot=json_set(snapshot,
 '$['||(SELECT key FROM json_each(snapshot) WHERE json_extract(value,'$.Version')=?)||'].State','removed')
 WHERE task_id=? AND EXISTS(SELECT 1 FROM json_each(snapshot) WHERE json_extract(value,'$.Version')=?
 AND json_extract(value,'$.State')='healthy')`, version, taskID, version)
	if err == nil && r.Changes != 1 {
		return errors.New("component history changed")
	}
	return err
}

func (s *Store) BeginCleanup(ctx context.Context, id int64) error {
	result, err := s.db.Execute(ctx, `INSERT INTO release_cleanup (task_id,state) VALUES (?,'unknown')
		ON CONFLICT(task_id) DO UPDATE SET state='unknown' WHERE state='untagged'`, id)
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

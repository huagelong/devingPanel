package localstate

import (
	"context"
	"errors"

	"github.com/egoist/mygo/plugins/sqlite"
)

var ErrProjectDeletionBlocked = errors.New("project is missing or has unfinished releases")

type Project struct {
	ID        int64
	Directory string
}

func (s *Store) Projects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.Query(ctx, "SELECT id, directory FROM projects ORDER BY id")
	if err != nil {
		return nil, err
	}
	projects := make([]Project, 0, len(rows.Values))
	for _, row := range rows.Values {
		projects = append(projects, Project{ID: row[0].(int64), Directory: row[1].(string)})
	}
	return projects, nil
}

func (store *Store) RelocateProject(ctx context.Context, previous Project, directory string) (Project, error) {
	rows, err := store.db.Query(ctx, `UPDATE projects SET directory=? WHERE id=? AND directory=?
		AND NOT EXISTS (SELECT 1 FROM projects WHERE directory=? COLLATE NOCASE AND id<>?) RETURNING id`,
		directory, previous.ID, previous.Directory, directory, previous.ID)
	if err != nil {
		return Project{}, err
	}
	if len(rows.Values) != 1 {
		return Project{}, errors.New("project changed or folder already linked")
	}
	return Project{ID: previous.ID, Directory: directory}, nil
}

func (s *Store) ImportProject(ctx context.Context, directory string) (Project, error) {
	rows, err := s.db.Query(ctx, `INSERT INTO projects (directory) VALUES (?)
		ON CONFLICT(directory) DO UPDATE SET directory = excluded.directory
		RETURNING id`, directory)
	if err != nil {
		return Project{}, err
	}
	return Project{ID: rows.Values[0][0].(int64), Directory: directory}, nil
}

func (s *Store) ProjectTargets(ctx context.Context, projectID int64) ([]int64, error) {
	rows, err := s.db.Query(ctx, `SELECT host_id FROM project_targets WHERE project_id = ? ORDER BY position`, projectID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows.Values))
	for _, row := range rows.Values {
		ids = append(ids, row[0].(int64))
	}
	return ids, nil
}

type ProjectStatus struct {
	Targets     int
	NeedsReview bool
}

func (s *Store) ProjectStatuses(ctx context.Context) (map[int64]ProjectStatus, error) {
	rows, err := s.db.Query(ctx, `SELECT p.id, count(h.id), r.project_id IS NOT NULL FROM projects p
		LEFT JOIN project_restore_review r ON r.project_id=p.id LEFT JOIN project_targets t ON t.project_id=p.id
		LEFT JOIN hosts h ON h.id=t.host_id GROUP BY p.id`)
	if err != nil {
		return nil, err
	}
	counts := make(map[int64]ProjectStatus, len(rows.Values))
	for _, row := range rows.Values {
		counts[row[0].(int64)] = ProjectStatus{int(row[1].(int64)), row[2].(int64) != 0}
	}
	return counts, nil
}

func (s *Store) DeleteProject(ctx context.Context, projectID int64) error {
	const deletable = `SELECT id FROM projects WHERE id=? AND NOT EXISTS (
		SELECT 1 FROM release_tasks WHERE project_id=projects.id AND result IN ('pending','running','unknown')
	)`
	args := []any{projectID}
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT credential_ref FROM project_environment WHERE credential_ref<>'' AND project_id IN (" + deletable + ")", Args: args},
		{SQL: "DELETE FROM project_environment WHERE project_id IN (" + deletable + ")", Args: args},
		{SQL: "DELETE FROM project_targets WHERE project_id IN (" + deletable + ")", Args: args},
		{SQL: "DELETE FROM projects WHERE id IN (" + deletable + ")", Args: args},
	})
	if err != nil {
		return err
	}
	if results[len(results)-1].Changes != 1 {
		return ErrProjectDeletionBlocked
	}
	return nil
}

func (s *Store) SaveProjectTargets(ctx context.Context, projectID int64, ids []int64) error {
	statements := []sqlite.Statement{{SQL: "DELETE FROM project_targets WHERE project_id = ?", Args: []any{projectID}}}
	for index, id := range ids {
		statements = append(statements, sqlite.Statement{
			SQL:  "INSERT INTO project_targets (project_id, host_id, position) VALUES (?, ?, ?)",
			Args: []any{projectID, id, index},
		})
	}
	// 解绑后即使重新绑定同一主机，也需要重新授权。
	statements = append(statements, sqlite.Statement{SQL: `DELETE FROM mcp_grants WHERE project_id=?
		AND host_id NOT IN (SELECT host_id FROM project_targets WHERE project_id=?)`, Args: []any{projectID, projectID}})
	_, err := s.db.Transaction(ctx, statements)
	return err
}

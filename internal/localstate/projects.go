package localstate

import (
	"context"
	"errors"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

var (
	ErrProjectDeletionBlocked = errors.New("project is missing or has unfinished releases")
	ErrMixedHostGroups        = errors.New("project targets must belong to the same host group")
	ErrHostGroupInUse         = errors.New("host is bound to a project and cannot change host group")
)

type Project struct {
	ID         int64
	Directory  string
	HostGroup  string
	ConfigFile string
}

// ManifestFile 返回项目在本地代码目录内的配置文件相对路径，默认 devingpanel.yaml。
func (p Project) ManifestFile() string {
	if p.ConfigFile == "" {
		return projectconfig.Filename
	}
	return p.ConfigFile
}

func canonicalHostGroup(group string) string {
	if group == "未分组" {
		return ""
	}
	return group
}

func (s *Store) Projects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.Query(ctx, "SELECT id, directory, host_group, config_file FROM projects ORDER BY id")
	if err != nil {
		return nil, err
	}
	projects := make([]Project, 0, len(rows.Values))
	for _, row := range rows.Values {
		projects = append(projects, Project{ID: row[0].(int64), Directory: row[1].(string), HostGroup: row[2].(string), ConfigFile: row[3].(string)})
	}
	return projects, nil
}

func (store *Store) RelocateProject(ctx context.Context, previous Project, directory string) (Project, error) {
	return store.RelocateProjectFile(ctx, previous, directory, previous.ManifestFile())
}

func (store *Store) RelocateProjectFile(ctx context.Context, previous Project, directory, configFile string) (Project, error) {
	configFile, err := projectconfig.NormalizeConfigFile(configFile)
	if err != nil {
		return Project{}, err
	}
	hostGroup := canonicalHostGroup(previous.HostGroup)
	rows, err := store.db.Query(ctx, `UPDATE projects SET directory=?, config_file=? WHERE id=? AND directory=? AND host_group=?
		AND NOT EXISTS (SELECT 1 FROM projects WHERE directory=? COLLATE NOCASE AND host_group=? COLLATE NOCASE AND id<>?) RETURNING id`,
		directory, configFile, previous.ID, previous.Directory, hostGroup, directory, hostGroup, previous.ID)
	if err != nil {
		return Project{}, err
	}
	if len(rows.Values) != 1 {
		return Project{}, errors.New("project changed or directory environment already linked")
	}
	return Project{ID: previous.ID, Directory: directory, HostGroup: hostGroup, ConfigFile: configFile}, nil
}

func (s *Store) SetProjectConfigFile(ctx context.Context, projectID int64, configFile string) error {
	configFile, err := projectconfig.NormalizeConfigFile(configFile)
	if err != nil {
		return err
	}
	result, err := s.db.Execute(ctx, "UPDATE projects SET config_file=? WHERE id=?", configFile, projectID)
	if err == nil && result.Changes != 1 {
		return errors.New("project not found")
	}
	return err
}

func (s *Store) ImportProject(ctx context.Context, directory string) (Project, error) {
	return s.ImportProjectEnv(ctx, directory, "", projectconfig.Filename)
}

func (s *Store) ImportProjectFile(ctx context.Context, directory, configFile string) (Project, error) {
	return s.ImportProjectEnv(ctx, directory, "", configFile)
}

// ImportProjectEnv 按 (目录, 目标主机组) 唯一导入或更新项目环境记录。
func (s *Store) ImportProjectEnv(ctx context.Context, directory, hostGroup, configFile string) (Project, error) {
	hostGroup = canonicalHostGroup(hostGroup)
	configFile, err := projectconfig.NormalizeConfigFile(configFile)
	if err != nil {
		return Project{}, err
	}
	existing, err := s.db.Query(ctx, `SELECT id, directory, host_group, config_file FROM projects
		WHERE directory=? COLLATE NOCASE AND host_group=? COLLATE NOCASE LIMIT 1`, directory, hostGroup)
	if err != nil {
		return Project{}, err
	}
	if len(existing.Values) == 1 {
		row := existing.Values[0]
		return Project{ID: row[0].(int64), Directory: row[1].(string), HostGroup: row[2].(string), ConfigFile: row[3].(string)}, nil
	}
	rows, err := s.db.Query(ctx, `INSERT INTO projects (directory, host_group, config_file) VALUES (?, ?, ?)
		ON CONFLICT(directory, host_group) DO UPDATE SET config_file = excluded.config_file
		RETURNING id`, directory, hostGroup, configFile)
	if err != nil {
		return Project{}, err
	}
	return Project{ID: rows.Values[0][0].(int64), Directory: directory, HostGroup: hostGroup, ConfigFile: configFile}, nil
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
	if len(ids) > 0 {
		pRows, err := s.db.Query(ctx, "SELECT host_group FROM projects WHERE id=?", projectID)
		if err != nil {
			return err
		}
		if len(pRows.Values) != 1 {
			return errors.New("project not found")
		}
		projectGroup := canonicalHostGroup(pRows.Values[0][0].(string))
		placeholders := make([]any, 0, len(ids))
		q := "SELECT id, host_group FROM hosts WHERE id IN ("
		for i, id := range ids {
			if i > 0 {
				q += ","
			}
			q += "?"
			placeholders = append(placeholders, id)
		}
		q += ")"
		hRows, err := s.db.Query(ctx, q, placeholders...)
		if err != nil {
			return err
		}
		if len(hRows.Values) != len(ids) {
			return errors.New("host not found or duplicated")
		}
		group := ""
		for i, row := range hRows.Values {
			g := canonicalHostGroup(row[1].(string))
			if i == 0 {
				group = g
			} else if g != group {
				return ErrMixedHostGroups
			}
		}
		if projectGroup != "" && group != projectGroup {
			return ErrMixedHostGroups
		}
	}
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

package localstate

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
)

type Store struct {
	db *sqlite.DB
}

func Open(ctx context.Context, directory string) (*Store, error) {
	db, err := sqlite.Open(ctx, filepath.Join(directory, "devingpanel.sqlite"), sqlite.OpenOptions{})
	if err != nil {
		return nil, fmt.Errorf("打开本机数据库: %w", err)
	}
	// 迁移在同一事务提交，数据库不会留下只建了一部分的表。
	_, err = db.Transaction(ctx, []sqlite.Statement{
		{SQL: `CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY NOT NULL,
			value TEXT NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS projects (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			directory TEXT NOT NULL,
			host_group TEXT NOT NULL DEFAULT '',
			config_file TEXT NOT NULL DEFAULT 'devingpanel.docker.yaml',
			UNIQUE(directory, host_group)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS project_restore_review (
			project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS project_restore_keys (
			project_id INTEGER PRIMARY KEY REFERENCES project_restore_review(project_id) ON DELETE CASCADE,
			environment TEXT NOT NULL, build_args TEXT NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS project_restore_scopes (
			project_id INTEGER PRIMARY KEY REFERENCES project_restore_review(project_id) ON DELETE CASCADE,
			scopes TEXT NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS hosts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			address TEXT NOT NULL,
			port INTEGER NOT NULL,
			username TEXT NOT NULL,
			host_group TEXT NOT NULL,
			note TEXT NOT NULL,
			auth TEXT NOT NULL,
			credential_ref TEXT NOT NULL,
			fingerprint TEXT NOT NULL,
			UNIQUE(address, port, username)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS mcp_grants (
			project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
			host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
			digest TEXT NOT NULL, permissions INTEGER NOT NULL,
			PRIMARY KEY(project_id,host_id)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS mcp_requests (
			request_id TEXT PRIMARY KEY, project_id INTEGER NOT NULL, host_id INTEGER NOT NULL,
			operation TEXT NOT NULL, arguments TEXT NOT NULL, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			result TEXT NOT NULL DEFAULT 'running', task_id INTEGER NOT NULL DEFAULT 0
		)`},
		{SQL: "CREATE TABLE IF NOT EXISTS host_groups (name TEXT PRIMARY KEY NOT NULL, env_code TEXT NOT NULL DEFAULT '')"},
		{SQL: `CREATE TABLE IF NOT EXISTS host_checks (
            host_id INTEGER PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
            source TEXT NOT NULL, status TEXT NOT NULL, checked_ms INTEGER NOT NULL, connected_ms INTEGER NOT NULL
        )`},
		{SQL: `CREATE TABLE IF NOT EXISTS host_docker_checks (
			host_id INTEGER PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
			source TEXT NOT NULL, status TEXT NOT NULL, checked_ms INTEGER NOT NULL
		)`},
		{SQL: `INSERT OR IGNORE INTO host_docker_checks SELECT host_id,source,status,checked_ms FROM host_checks
			WHERE status IN ('ready','docker-missing','docker-denied','docker-unavailable','compose-unavailable')`},
		{SQL: `CREATE TABLE IF NOT EXISTS host_resource_samples (
			host_id INTEGER PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
			source TEXT NOT NULL,
			sample TEXT NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS host_resource_history (
			host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
			source TEXT NOT NULL,
			collected_ms INTEGER NOT NULL,
			run TEXT NOT NULL,
			sequence INTEGER NOT NULL,
			cpu REAL NOT NULL,
			PRIMARY KEY(host_id, collected_ms)
		)`},
		{SQL: `INSERT OR IGNORE INTO host_groups(name) SELECT DISTINCT host_group FROM hosts
			WHERE host_group NOT IN ('','未分组')`},
		{SQL: `CREATE TABLE IF NOT EXISTS project_targets (
			project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
			host_id INTEGER NOT NULL REFERENCES hosts(id),
			position INTEGER NOT NULL,
			PRIMARY KEY(project_id, host_id),
			UNIQUE(project_id, position)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS project_environment (
			project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
			host_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			value TEXT NOT NULL,
			credential_ref TEXT NOT NULL,
			PRIMARY KEY(project_id,host_id,name)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS host_credential_cleanup (
			credential_ref TEXT PRIMARY KEY NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS backup_archive_cleanup (path TEXT PRIMARY KEY NOT NULL)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_tasks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL,
			project_name TEXT NOT NULL,
			host TEXT NOT NULL,
			host_id INTEGER NOT NULL DEFAULT 0,
			omitted_hosts TEXT NOT NULL DEFAULT '[]',
			tag TEXT NOT NULL,
			platform TEXT NOT NULL,
			images TEXT NOT NULL,
			created_at TEXT NOT NULL,
			phase TEXT NOT NULL,
			result TEXT NOT NULL,
			archive TEXT NOT NULL DEFAULT ''
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_components (
 task_id INTEGER PRIMARY KEY REFERENCES release_tasks(id) ON DELETE CASCADE,
 fingerprint TEXT NOT NULL, snapshot TEXT NOT NULL
 )`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_remote (
			task_id INTEGER PRIMARY KEY REFERENCES release_tasks(id),
			host_id INTEGER NOT NULL,
			fingerprint TEXT NOT NULL,
			project_key TEXT NOT NULL,
			directory TEXT NOT NULL
		)`},
		{SQL: "CREATE INDEX IF NOT EXISTS release_tasks_project_id ON release_tasks(project_id,id)"},
		{SQL: "CREATE TABLE IF NOT EXISTS registry_auth_cleanup (directory TEXT PRIMARY KEY, task_id INTEGER NOT NULL, address TEXT NOT NULL, port INTEGER NOT NULL, username TEXT NOT NULL, fingerprint TEXT NOT NULL, created_ms INTEGER NOT NULL)"},
		{SQL: `CREATE TABLE IF NOT EXISTS release_events (
			id INTEGER PRIMARY KEY,
			task_id INTEGER NOT NULL REFERENCES release_tasks(id) ON DELETE CASCADE,
			recorded_at TEXT NOT NULL,
			phase TEXT NOT NULL,
			result TEXT NOT NULL
		)`},
		{SQL: "CREATE INDEX IF NOT EXISTS release_events_task_id ON release_events(task_id,id)"},
		{SQL: `CREATE TRIGGER IF NOT EXISTS release_event_created
			AFTER INSERT ON release_tasks BEGIN
				INSERT INTO release_events(task_id,recorded_at,phase,result)
				VALUES(NEW.id,strftime('%Y-%m-%d %H:%M:%S','now','localtime'),NEW.phase,NEW.result);
			END`},
		{SQL: `CREATE TRIGGER IF NOT EXISTS release_event_changed
			AFTER UPDATE OF phase,result ON release_tasks
			WHEN OLD.phase<>NEW.phase OR OLD.result<>NEW.result BEGIN
				INSERT INTO release_events(task_id,recorded_at,phase,result)
				VALUES(NEW.id,strftime('%Y-%m-%d %H:%M:%S','now','localtime'),NEW.phase,NEW.result);
			END`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_evidence (
			task_id INTEGER PRIMARY KEY REFERENCES release_remote(task_id),
			docker_id TEXT NOT NULL,
			images TEXT NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_materials (
			task_id INTEGER PRIMARY KEY REFERENCES release_evidence(task_id),
			files TEXT NOT NULL,
			archive_digest TEXT NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_rollbacks (
			task_id INTEGER PRIMARY KEY REFERENCES release_tasks(id),
			source_id INTEGER NOT NULL REFERENCES release_tasks(id)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_cleanup (
			task_id INTEGER PRIMARY KEY REFERENCES release_tasks(id),
			state TEXT NOT NULL
		)`},
		{SQL: `CREATE TRIGGER IF NOT EXISTS release_cleanup_started
			AFTER INSERT ON release_cleanup WHEN NEW.state='unknown' BEGIN
				INSERT INTO release_events(task_id,recorded_at,phase,result)
				VALUES(NEW.task_id,strftime('%Y-%m-%d %H:%M:%S','now','localtime'),'cleanup','unknown');
			END`},
		{SQL: `CREATE TRIGGER IF NOT EXISTS release_cleanup_after_untagging
			AFTER UPDATE OF state ON release_cleanup WHEN OLD.state='untagged' AND NEW.state='unknown' BEGIN
				INSERT INTO release_events(task_id,recorded_at,phase,result)
				VALUES(NEW.task_id,strftime('%Y-%m-%d %H:%M:%S','now','localtime'),'cleanup','unknown');
			END`},
		{SQL: `CREATE TRIGGER IF NOT EXISTS release_cleanup_finished
			AFTER UPDATE OF state ON release_cleanup WHEN OLD.state='unknown' AND NEW.state='cleaned' BEGIN
				INSERT INTO release_events(task_id,recorded_at,phase,result)
				VALUES(NEW.task_id,strftime('%Y-%m-%d %H:%M:%S','now','localtime'),'cleanup','cleaned');
			END`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_batch_targets (
			task_id INTEGER PRIMARY KEY REFERENCES release_tasks(id),
			batch_id TEXT NOT NULL,
			position INTEGER NOT NULL,
			host_id INTEGER,
			UNIQUE(batch_id,position)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_batches (
			id TEXT PRIMARY KEY,
			parallelism INTEGER NOT NULL CHECK(parallelism > 0)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_batch_stops (
			batch_id TEXT PRIMARY KEY REFERENCES release_batches(id)
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_batch_skips (
			task_id INTEGER PRIMARY KEY REFERENCES release_batch_targets(task_id),
			undo_until_ms INTEGER NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_batch_inputs (
			task_id INTEGER PRIMARY KEY REFERENCES release_batch_targets(task_id),
			digest TEXT NOT NULL,
			git_commit TEXT NOT NULL
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS release_batch_artifacts (
			batch_id TEXT NOT NULL REFERENCES release_batches(id),
			platform TEXT NOT NULL,
			archive TEXT NOT NULL CHECK(length(archive)>0),
			digest TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(batch_id,platform)
		)`},
	})
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化本机数据库: %w", err)
	}
	if err := addHostGroupEnvCodeColumn(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("迁移主机组环境代号字段: %w", err)
	}
	if err := migrateProjectsSchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("迁移项目环境字段: %w", err)
	}
	if err := addReleaseTaskColumns(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化发布任务字段: %w", err)
	}
	columns, err := db.Query(ctx, "SELECT name FROM pragma_table_info('host_resource_history') WHERE name='sample'")
	if err == nil && len(columns.Values) == 0 {
		_, err = db.Execute(ctx, "ALTER TABLE host_resource_history ADD COLUMN sample TEXT")
	}
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化资源历史: %w", err)
	}
	if _, err := db.Execute(ctx, "CREATE TRIGGER IF NOT EXISTS registry_release_settings BEFORE INSERT ON release_tasks WHEN NEW.registry_ref<>'' AND NOT EXISTS (SELECT 1 FROM settings WHERE key='release-registry' AND json_extract(value,'$.Enabled')=1 AND json_extract(value,'$.CredentialRef')=NEW.registry_ref) BEGIN SELECT RAISE(ABORT,'registry settings changed'); END"); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := addBatchHostColumn(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化批次目标: %w", err)
	}
	if err := addBatchArchiveDigest(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化批次归档摘要: %w", err)
	}
	if err := addHostRouteColumns(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func addHostGroupEnvCodeColumn(ctx context.Context, db *sqlite.DB) error {
	columns, err := db.Query(ctx, "PRAGMA table_info(host_groups)")
	if err != nil {
		return err
	}
	for _, row := range columns.Values {
		if row[1] == "env_code" {
			return nil
		}
	}
	_, err = db.Execute(ctx, "ALTER TABLE host_groups ADD COLUMN env_code TEXT NOT NULL DEFAULT ''")
	return err
}

func migrateProjectsSchema(ctx context.Context, db *sqlite.DB) error {
	columns, err := db.Query(ctx, "PRAGMA table_info(projects)")
	if err != nil {
		return err
	}
	hasConfigFile, hasHostGroup := false, false
	for _, row := range columns.Values {
		switch row[1] {
		case "config_file":
			hasConfigFile = true
		case "host_group":
			hasHostGroup = true
		}
	}
	if hasConfigFile && hasHostGroup {
		return nil
	}
	// 读取自增序列最大值，避免重建表后新建项目复用已删除项目的历史编号。
	var oldSeq int64
	if seqRows, seqErr := db.Query(ctx, "SELECT seq FROM sqlite_sequence WHERE name='projects'"); seqErr == nil && len(seqRows.Values) == 1 {
		if value, ok := seqRows.Values[0][0].(int64); ok {
			oldSeq = value
		}
	}
	query := "SELECT id, directory, 'devingpanel.yaml' FROM projects ORDER BY id"
	if hasConfigFile {
		query = "SELECT id, directory, config_file FROM projects ORDER BY id"
	}
	existingRows, err := db.Query(ctx, query)
	if err != nil {
		return err
	}
	type migratedRow struct {
		id         int64
		dir        string
		hostGroup  string
		configFile string
		targets    int
	}
	candidates := make([]migratedRow, 0, len(existingRows.Values))
	for _, row := range existingRows.Values {
		id := row[0].(int64)
		dir := row[1].(string)
		cfg := row[2].(string)
		inferredGroup := ""
		targetCount := 0
		if tRows, tErr := db.Query(ctx, `SELECT h.host_group FROM project_targets pt JOIN hosts h ON h.id=pt.host_id WHERE pt.project_id=?`, id); tErr == nil {
			targetCount = len(tRows.Values)
			seenGroups := map[string]bool{}
			for _, tr := range tRows.Values {
				g := tr[0].(string)
				if g == "未分组" {
					g = ""
				}
				seenGroups[g] = true
			}
			if len(seenGroups) == 1 {
				for g := range seenGroups {
					if g != "" {
						inferredGroup = g
					}
				}
			}
		}
		candidates = append(candidates, migratedRow{id: id, dir: dir, hostGroup: inferredGroup, configFile: cfg, targets: targetCount})
	}
	// 处理中间版本遗留的同目录多配置记录，按 (directory, host_group) 去重并优先保留已绑定主机的记录。
	chosenIndex := make(map[[2]string]int, len(candidates))
	kept := make([]bool, len(candidates))
	for i, c := range candidates {
		key := [2]string{strings.ToLower(c.dir), strings.ToLower(c.hostGroup)}
		if prev, exists := chosenIndex[key]; exists {
			if c.targets > candidates[prev].targets {
				kept[prev] = false
				kept[i] = true
				chosenIndex[key] = i
			}
			continue
		}
		chosenIndex[key] = i
		kept[i] = true
	}

	// 重建表前暂时关闭外键检查，避免 DROP TABLE projects 触发级联删除。
	fkRows, err := db.Query(ctx, "PRAGMA foreign_keys")
	if err != nil {
		return err
	}
	fkEnabled := len(fkRows.Values) > 0 && fkRows.Values[0][0] == int64(1)
	if fkEnabled {
		if _, err := db.Execute(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
			return err
		}
		defer func() {
			_, _ = db.Execute(ctx, "PRAGMA foreign_keys = ON")
		}()
	}
	statements := []sqlite.Statement{
		{SQL: `CREATE TABLE projects_v3 (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			directory TEXT NOT NULL,
			host_group TEXT NOT NULL DEFAULT '',
			config_file TEXT NOT NULL DEFAULT 'devingpanel.docker.yaml',
			UNIQUE(directory, host_group)
		)`},
	}
	for i, c := range candidates {
		if kept[i] {
			statements = append(statements, sqlite.Statement{
				SQL:  `INSERT INTO projects_v3 (id, directory, host_group, config_file) VALUES (?, ?, ?, ?)`,
				Args: []any{c.id, c.dir, c.hostGroup, c.configFile},
			})
		} else {
			for _, child := range []string{"project_targets", "project_environment", "mcp_grants", "project_restore_review"} {
				statements = append(statements, sqlite.Statement{
					SQL:  "DELETE FROM " + child + " WHERE project_id=?",
					Args: []any{c.id},
				})
			}
		}
	}
	statements = append(statements,
		sqlite.Statement{SQL: `DROP TABLE projects`},
		sqlite.Statement{SQL: `ALTER TABLE projects_v3 RENAME TO projects`},
	)
	if oldSeq > 0 {
		statements = append(statements,
			sqlite.Statement{SQL: `DELETE FROM sqlite_sequence WHERE name='projects'`},
			sqlite.Statement{SQL: `INSERT INTO sqlite_sequence(name, seq) VALUES ('projects', MAX(?, COALESCE((SELECT MAX(id) FROM projects), 0)))`, Args: []any{oldSeq}},
		)
	}
	_, err = db.Transaction(ctx, statements)
	if err != nil {
		return err
	}
	if fkEnabled {
		if _, err := db.Execute(ctx, "PRAGMA foreign_keys = ON"); err != nil {
			return err
		}
		check, err := db.Query(ctx, "PRAGMA foreign_key_check")
		if err != nil {
			return err
		}
		if len(check.Values) > 0 {
			return fmt.Errorf("迁移后外键校验失败: %d 条异常", len(check.Values))
		}
	}
	return nil
}

func addBatchArchiveDigest(ctx context.Context, db *sqlite.DB) error {
	columns, err := db.Query(ctx, "PRAGMA table_info(release_batch_artifacts)")
	if err != nil {
		return err
	}
	for _, row := range columns.Values {
		if row[1] == "digest" {
			return nil
		}
	}
	_, err = db.Execute(ctx, "ALTER TABLE release_batch_artifacts ADD COLUMN digest TEXT NOT NULL DEFAULT ''")
	return err
}

func addBatchHostColumn(ctx context.Context, db *sqlite.DB) error {
	columns, err := db.Query(ctx, "PRAGMA table_info(release_batch_targets)")
	if err != nil {
		return err
	}
	for _, row := range columns.Values {
		if row[1] == "host_id" {
			return nil
		}
	}
	_, err = db.Execute(ctx, "ALTER TABLE release_batch_targets ADD COLUMN host_id INTEGER")
	return err
}

func addReleaseTaskColumns(ctx context.Context, db *sqlite.DB) error {
	rows, err := db.Query(ctx, "PRAGMA table_info(release_tasks)")
	if err != nil {
		return err
	}
	columns := make(map[string]bool, len(rows.Values))
	for _, row := range rows.Values {
		columns[row[1].(string)] = true
	}
	var changes []sqlite.Statement
	for _, name := range []string{"started_ms", "finished_ms", "host_id"} {
		if !columns[name] {
			changes = append(changes, sqlite.Statement{SQL: "ALTER TABLE release_tasks ADD COLUMN " + name + " INTEGER NOT NULL DEFAULT 0"})
		}
	}
	if !columns["registry_ref"] {
		changes = append(changes, sqlite.Statement{SQL: "ALTER TABLE release_tasks ADD COLUMN registry_ref TEXT NOT NULL DEFAULT ''"})
	}
	if !columns["omitted_hosts"] {
		changes = append(changes, sqlite.Statement{SQL: "ALTER TABLE release_tasks ADD COLUMN omitted_hosts TEXT NOT NULL DEFAULT '[]'"})
	}
	if len(changes) == 0 {
		return nil
	}
	_, err = db.Transaction(ctx, changes)
	return err
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Language(ctx context.Context) (string, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key = 'language'")
	if err != nil {
		return "", err
	}
	if len(rows.Values) == 1 && rows.Values[0][0] == "en" {
		return "en", nil
	}
	return "zh-CN", nil
}

func (s *Store) SetLanguage(ctx context.Context, value string) error {
	_, err := s.db.Execute(ctx, "INSERT INTO settings (key, value) VALUES ('language', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", value)
	return err
}

func (s *Store) ThemeMode(ctx context.Context) string {
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key = 'theme'")
	if err == nil && len(rows.Values) == 1 {
		switch rows.Values[0][0] {
		case "light":
			return "light"
		case "dark":
			return "dark"
		}
	}
	return "system"
}

func (s *Store) SetThemeMode(ctx context.Context, value string) error {
	_, err := s.db.Execute(ctx, "INSERT INTO settings (key, value) VALUES ('theme', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", value)
	return err
}

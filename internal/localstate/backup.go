package localstate

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

var ErrBackupInvalid = errors.New("invalid configuration backup")
var ErrRestoreBusy = errors.New("release work must finish before restoring configuration")

type BackupHost struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	User         string `json:"user"`
	Port         int    `json:"port"`
	Group        string `json:"group"`
	Auth         string `json:"auth"`
	ProxyKind    string `json:"proxyKind"`
	ProxyAddress string `json:"proxyAddress"`
	ProxyPort    int    `json:"proxyPort"`
	ProxyUser    string `json:"proxyUser"`
	JumpIDs      string `json:"jumpIDs"`
}

type BackupKeyScope struct {
	Name    string `json:"name"`
	HostID  int64  `json:"hostID,omitempty"`
	Service string `json:"service,omitempty"`
}

type BackupProject struct {
	Scopes      []BackupKeyScope `json:"scopes,omitempty"`
	ID          int64            `json:"id"`
	Directory   string           `json:"directory"`
	HostGroup   string           `json:"hostGroup,omitempty"`
	ConfigFile  string           `json:"configFile,omitempty"`
	Targets     []int64          `json:"targets"`
	Environment []string         `json:"environment"`
	BuildArgs   []string         `json:"buildArgs"`
}

type BackupConfig struct {
	Version           int               `json:"version"`
	Hosts             []BackupHost      `json:"hosts"`
	Groups            []string          `json:"groups"`
	GroupEnvCodes     map[string]string `json:"groupEnvCodes,omitempty"`
	Projects          []BackupProject   `json:"projects"`
	Keep              int               `json:"keep"`
	CollectionSeconds int               `json:"collectionSeconds"`
	AutoCleanup       bool              `json:"autoCleanup"`
	Theme             string            `json:"theme"`
}

// BackupSnapshot reads only the fields that belong in a backup, in one SQLite snapshot.
func (s *Store) BackupSnapshot(ctx context.Context) (BackupConfig, error) {
	rows, err := s.db.Query(ctx, `SELECT json_object(
		'version',1,
		'hosts',(SELECT json_group_array(json_object('id',id,'name',name,'address',address,'user',username,'port',port,
			'group',host_group,'auth',auth,'proxyKind',proxy_kind,'proxyAddress',proxy_address,'proxyPort',proxy_port,'proxyUser',proxy_user,'jumpIDs',jump_ids)) FROM hosts),
		'groups',(SELECT json_group_array(name) FROM host_groups),
		'groupEnvCodes',coalesce((SELECT json_group_object(name,env_code) FROM host_groups WHERE env_code<>''),json('{}')),
		'projects',(SELECT json_group_array(json_object('id',p.id,'directory',p.directory,'hostGroup',p.host_group,'configFile',p.config_file,
			'scopes',(SELECT json_group_array(json(value)) FROM (
				SELECT CASE WHEN host_id=0 THEN json_object('name',name) ELSE json_object('name',name,'hostID',host_id) END AS value FROM project_environment WHERE project_id=p.id
				AND (host_id=0 OR host_id IN (SELECT host_id FROM project_targets WHERE project_id=p.id))
				UNION SELECT value FROM json_each(scopes.scopes) WHERE value IS NOT NULL AND coalesce(json_extract(value,'$.hostID'),0)=0
				OR json_extract(value,'$.hostID') IN (SELECT host_id FROM project_targets WHERE project_id=p.id))),
			'targets',(SELECT json_group_array(host_id) FROM (SELECT host_id FROM project_targets WHERE project_id=p.id ORDER BY position)),
			'environment',(SELECT json_group_array(name) FROM (SELECT name FROM project_environment WHERE project_id=p.id
				AND (host_id=0 OR host_id IN (SELECT host_id FROM project_targets WHERE project_id=p.id))
				UNION SELECT value FROM json_each(keys.environment))), 'buildArgs',json(coalesce(keys.build_args,'[]'))))
			FROM projects p LEFT JOIN project_restore_keys keys ON keys.project_id=p.id LEFT JOIN project_restore_scopes scopes ON scopes.project_id=p.id),
		'keep',CAST(coalesce((SELECT value FROM settings WHERE key='release-retention'),'3') AS INTEGER),
		'collectionSeconds',CAST(coalesce((SELECT value FROM settings WHERE key='host-collection-seconds'),'60') AS INTEGER),
		'autoCleanup',json(CASE WHEN (SELECT json_extract(value,'$.Enabled') FROM settings WHERE key='automatic-cleanup') THEN 'true' ELSE 'false' END),
		'theme',coalesce((SELECT value FROM settings WHERE key='theme'),'system'))`)
	if err != nil {
		return BackupConfig{}, err
	}
	var backup BackupConfig
	err = json.Unmarshal([]byte(rows.Values[0][0].(string)), &backup)
	return backup, err
}

func validBackupText(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 4096 && !strings.ContainsAny(value, "\x00\r\n")
}

func (b BackupConfig) Validate() error {
	if b.Version != 1 || b.Keep < 1 || b.CollectionSeconds < 10 || b.CollectionSeconds > 3600 ||
		(b.Theme != "system" && b.Theme != "light" && b.Theme != "dark") ||
		b.Hosts == nil || b.Projects == nil || b.Groups == nil ||
		len(b.Hosts) > 1000 || len(b.Projects) > 1000 || len(b.Groups) > 1000 {
		return ErrBackupInvalid
	}
	groups := map[string]bool{"": true, "未分组": true}
	for _, group := range b.Groups {
		if !validBackupText(group) || groups[group] {
			return ErrBackupInvalid
		}
		groups[group] = true
	}
	seenEnvCodes := map[string]bool{}
	for group, rawCode := range b.GroupEnvCodes {
		if group == "" || group == "未分组" || !groups[group] {
			return ErrBackupInvalid
		}
		code, err := projectconfig.NormalizeEnvCode(rawCode)
		if err != nil {
			return ErrBackupInvalid
		}
		if code != "" {
			if seenEnvCodes[code] {
				return ErrBackupInvalid
			}
			seenEnvCodes[code] = true
		}
	}
	hosts := make(map[int64]bool, len(b.Hosts))
	endpoints := make(map[[3]string]bool, len(b.Hosts))
	for _, host := range b.Hosts {
		endpoint := [3]string{host.Address, strconv.Itoa(host.Port), host.User}
		if host.ID <= 0 || hosts[host.ID] || endpoints[endpoint] || !groups[host.Group] || !validBackupText(host.Name) ||
			!validBackupText(host.Address) || !validBackupText(host.User) || host.Port < 1 || host.Port > 65535 ||
			(host.Auth != "none" && host.Auth != "password" && host.Auth != "key") {
			return ErrBackupInvalid
		}
		if host.ProxyKind != "" && ((host.ProxyKind != "http" && host.ProxyKind != "socks5") ||
			!validBackupText(host.ProxyAddress) || host.ProxyPort < 1 || host.ProxyPort > 65535) {
			return ErrBackupInvalid
		}
		if host.ProxyUser != "" && !validBackupText(host.ProxyUser) {
			return ErrBackupInvalid
		}
		hosts[host.ID], endpoints[endpoint] = true, true
	}
	for _, host := range b.Hosts {
		seen := map[int64]bool{host.ID: true}
		if host.JumpIDs == "" {
			continue
		}
		for _, part := range strings.Split(host.JumpIDs, ",") {
			id, err := strconv.ParseInt(part, 10, 64)
			if err != nil || !hosts[id] || seen[id] {
				return ErrBackupInvalid
			}
			seen[id] = true
		}
	}
	projects := make(map[int64]bool, len(b.Projects))
	paths := make(map[[2]string]bool, len(b.Projects))
	for _, project := range b.Projects {
		if _, err := projectconfig.NormalizeConfigFile(project.ConfigFile); err != nil {
			return ErrBackupInvalid
		}
		hostGroup := canonicalHostGroup(project.HostGroup)
		if hostGroup != "" && !groups[hostGroup] {
			return ErrBackupInvalid
		}
		key := [2]string{strings.ToLower(filepath.Clean(project.Directory)), strings.ToLower(hostGroup)}
		if project.ID <= 0 || projects[project.ID] || paths[key] || !validBackupText(project.Directory) ||
			project.Targets == nil || project.Environment == nil || project.BuildArgs == nil {
			return ErrBackupInvalid
		}
		projects[project.ID], paths[key] = true, true
		seen := make(map[int64]bool, len(project.Targets))
		for _, id := range project.Targets {
			if !hosts[id] || seen[id] {
				return ErrBackupInvalid
			}
			seen[id] = true
		}
		for _, names := range [][]string{project.Environment, project.BuildArgs} {
			for _, name := range names {
				if !validBackupText(name) || strings.Contains(name, "=") {
					return ErrBackupInvalid
				}
			}
		}
		for _, scope := range project.Scopes {
			if scope.Service != "" {
				if scope.HostID != 0 || !validBackupText(scope.Service) || strings.Contains(scope.Service, "=") || !slices.Contains(project.BuildArgs, scope.Name) {
					return ErrBackupInvalid
				}
			} else if scope.HostID != 0 && !seen[scope.HostID] || !slices.Contains(project.Environment, scope.Name) {
				return ErrBackupInvalid
			}
		}
	}
	return nil
}

const restoreBlocked = `SELECT 1 FROM release_tasks WHERE result IN ('pending','running','unknown')
	UNION ALL SELECT 1 FROM release_cleanup WHERE state='unknown'`

func (s *Store) RestoreBlocked(ctx context.Context) (bool, error) {
	rows, err := s.db.Query(ctx, "SELECT EXISTS ("+restoreBlocked+")")
	return err == nil && rows.Values[0][0] == int64(1), err
}

func (s *Store) RestoreBackup(ctx context.Context, backup BackupConfig) error {
	if err := backup.Validate(); err != nil {
		return err
	}
	schedule := CleanupSchedule{Enabled: backup.AutoCleanup}
	if schedule.Enabled {
		schedule.Next = time.Now().Add(24 * time.Hour)
	}
	settings, _ := json.Marshal(schedule)
	statements := []sqlite.Statement{
		{SQL: "CREATE TEMP TABLE backup_restore_guard (blocked INTEGER CONSTRAINT restore_requires_idle CHECK(blocked=0))"},
		{SQL: "INSERT INTO backup_restore_guard VALUES (EXISTS (" + restoreBlocked + "))"},
		{SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT value FROM settings WHERE key='mcp-token-ref' AND value LIKE 'mcp-%'"},
		{SQL: "DELETE FROM settings WHERE key='mcp-token-ref'"},
		{SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT credential_ref FROM hosts WHERE credential_ref<>''"},
		{SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT proxy_credential_ref FROM hosts WHERE proxy_credential_ref<>''"},
		{SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT credential_ref FROM project_environment WHERE credential_ref<>''"},
		{SQL: "INSERT OR IGNORE INTO backup_archive_cleanup SELECT archive FROM release_tasks WHERE archive<>''"},
		{SQL: "INSERT OR IGNORE INTO backup_archive_cleanup SELECT archive FROM release_batch_artifacts WHERE archive<>''"},
	}
	for _, table := range []string{"mcp_grants", "mcp_requests", "release_batch_artifacts", "release_batch_inputs", "release_batch_skips", "release_batch_stops",
		"release_batch_targets", "release_batches", "release_cleanup", "release_rollbacks", "release_materials",
		"release_evidence", "release_remote", "release_events", "release_tasks", "project_environment", "project_targets",
		"project_restore_review", "projects", "host_resource_samples", "host_resource_history", "host_checks", "hosts", "host_groups"} {
		statements = append(statements, sqlite.Statement{SQL: "DELETE FROM " + table})
	}
	for _, group := range backup.Groups {
		envCode := ""
		if backup.GroupEnvCodes != nil {
			if code, err := projectconfig.NormalizeEnvCode(backup.GroupEnvCodes[group]); err == nil {
				envCode = code
			}
		}
		statements = append(statements, sqlite.Statement{SQL: "INSERT INTO host_groups(name, env_code) VALUES (?, ?)", Args: []any{group, envCode}})
	}
	for _, host := range backup.Hosts {
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO hosts (id,name,address,port,username,host_group,auth,note,credential_ref,fingerprint,
				proxy_kind,proxy_address,proxy_port,proxy_user,jump_ids) VALUES (?,?,?,?,?,?,?,'','','',?,?,?,?,?)`,
			Args: []any{host.ID, host.Name, host.Address, host.Port, host.User, host.Group, host.Auth,
				host.ProxyKind, host.ProxyAddress, host.ProxyPort, host.ProxyUser, host.JumpIDs},
		})
	}
	for _, project := range backup.Projects {
		configFile, err := projectconfig.NormalizeConfigFile(project.ConfigFile)
		if err != nil {
			return ErrBackupInvalid
		}
		environment, _ := json.Marshal(project.Environment)
		arguments, _ := json.Marshal(project.BuildArgs)
		scopes, _ := json.Marshal(append([]BackupKeyScope{}, project.Scopes...))
		statements = append(statements,
			sqlite.Statement{SQL: "INSERT INTO projects(id,directory,host_group,config_file) VALUES (?,?,?,?)", Args: []any{project.ID, project.Directory, canonicalHostGroup(project.HostGroup), configFile}},
			sqlite.Statement{SQL: "INSERT INTO project_restore_review(project_id) VALUES (?)", Args: []any{project.ID}},
			sqlite.Statement{SQL: "INSERT INTO project_restore_keys(project_id,environment,build_args) VALUES (?,?,?)", Args: []any{project.ID, string(environment), string(arguments)}},
			sqlite.Statement{SQL: "INSERT INTO project_restore_scopes(project_id,scopes) VALUES (?,?)", Args: []any{project.ID, string(scopes)}},
		)
		for index, hostID := range project.Targets {
			statements = append(statements, sqlite.Statement{
				SQL:  "INSERT INTO project_targets(project_id,host_id,position) VALUES (?,?,?)",
				Args: []any{project.ID, hostID, index},
			})
		}
	}
	statements = append(statements,
		sqlite.Statement{SQL: `INSERT INTO settings (key,value) VALUES ('release-retention',?),('automatic-cleanup',?),
			('host-collection-seconds',?),('theme',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
			Args: []any{strconv.Itoa(backup.Keep), string(settings), strconv.Itoa(backup.CollectionSeconds), backup.Theme}},
		sqlite.Statement{SQL: "DROP TABLE backup_restore_guard"})
	_, err := s.db.Transaction(ctx, statements)
	if err != nil && strings.Contains(err.Error(), "restore_requires_idle") {
		return ErrRestoreBusy
	}
	return err
}

func (s *Store) BackupArchivesToRemove(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT path FROM backup_archive_cleanup
		WHERE NOT EXISTS (SELECT 1 FROM release_tasks WHERE archive=path)
		AND NOT EXISTS (SELECT 1 FROM release_batch_artifacts WHERE archive=path)`)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, row := range rows.Values {
		paths = append(paths, row[0].(string))
	}
	return paths, nil
}

func (s *Store) FinishBackupArchiveRemoval(ctx context.Context, path string) error {
	_, err := s.db.Execute(ctx, "DELETE FROM backup_archive_cleanup WHERE path=?", path)
	return err
}

func (s *Store) ProjectReviewKeys(ctx context.Context, id int64) (BackupProject, error) {
	var keys BackupProject
	rows, err := s.db.Query(ctx, "SELECT environment,build_args,coalesce(scopes,'[]') FROM project_restore_keys LEFT JOIN project_restore_scopes USING(project_id) WHERE project_id=?", id)
	if err != nil || len(rows.Values) == 0 {
		return keys, err
	}
	if err = json.Unmarshal([]byte(rows.Values[0][0].(string)), &keys.Environment); err != nil {
		return keys, err
	}
	if err = json.Unmarshal([]byte(rows.Values[0][1].(string)), &keys.BuildArgs); err != nil {
		return keys, err
	}
	err = json.Unmarshal([]byte(rows.Values[0][2].(string)), &keys.Scopes)
	return keys, err
}

func (s *Store) ProjectNeedsReview(ctx context.Context, id int64) (bool, error) {
	rows, err := s.db.Query(ctx, "SELECT EXISTS (SELECT 1 FROM project_restore_review WHERE project_id=?)", id)
	return err == nil && rows.Values[0][0] == int64(1), err
}

func (s *Store) ConfirmRestoredProject(ctx context.Context, id int64) error {
	result, err := s.db.Execute(ctx, `DELETE FROM project_restore_review WHERE project_id=?
		AND EXISTS (SELECT 1 FROM project_targets WHERE project_id=project_restore_review.project_id)
		AND NOT EXISTS (SELECT 1 FROM project_targets t JOIN hosts h ON h.id=t.host_id
			WHERE t.project_id=project_restore_review.project_id AND h.fingerprint='')`, id)
	if err != nil {
		return err
	}
	if result.Changes != 1 {
		return errors.New("restored project targets still need verification")
	}
	return nil
}

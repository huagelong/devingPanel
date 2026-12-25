package localstate

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

var (
	ErrHostGroupName        = errors.New("invalid host group name")
	ErrHostGroupUnavailable = errors.New("host group is missing or in use")
	ErrHostGroupExists      = errors.New("host group already exists")
	ErrHostGroupEnvCode     = errors.New("invalid or duplicate host group environment code")
)

func (s *Store) HostGroups(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, "SELECT name FROM host_groups ORDER BY name COLLATE NOCASE, name")
	if err != nil {
		return nil, err
	}
	groups := make([]string, 0, len(rows.Values))
	for _, row := range rows.Values {
		groups = append(groups, row[0].(string))
	}
	return groups, nil
}

// HostGroupEnvCodes 返回主机组名称到环境代号（env_code）的映射。
func (s *Store) HostGroupEnvCodes(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.Query(ctx, "SELECT name, env_code FROM host_groups ORDER BY name COLLATE NOCASE, name")
	if err != nil {
		return nil, err
	}
	codes := make(map[string]string, len(rows.Values))
	for _, row := range rows.Values {
		codes[row[0].(string)] = row[1].(string)
	}
	return codes, nil
}

// SetHostGroupEnvCode 设置主机组对应的稳定环境代号，用于定位 .devingpanel/<代号>/ 配置目录。
func (s *Store) SetHostGroupEnvCode(ctx context.Context, groupName, envCode string) error {
	code, err := projectconfig.NormalizeEnvCode(envCode)
	if err != nil {
		return ErrHostGroupEnvCode
	}
	if code != "" {
		dup, err := s.db.Query(ctx, "SELECT 1 FROM host_groups WHERE env_code=? COLLATE NOCASE AND name<>? LIMIT 1", code, groupName)
		if err != nil {
			return err
		}
		if len(dup.Values) > 0 {
			return ErrHostGroupEnvCode
		}
	}
	result, err := s.db.Execute(ctx, "UPDATE host_groups SET env_code=? WHERE name=?", code, groupName)
	if err == nil && result.Changes != 1 {
		err = ErrHostGroupUnavailable
	}
	return err
}

func hostGroupName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "未分组" || utf8.RuneCountInString(name) > 64 {
		return "", ErrHostGroupName
	}
	return name, nil
}

func (s *Store) CreateHostGroup(ctx context.Context, input string) (string, error) {
	name, err := hostGroupName(input)
	if err != nil {
		return "", err
	}
	envCode := ""
	if code, codeErr := projectconfig.NormalizeEnvCode(name); codeErr == nil && code != "" {
		dup, qErr := s.db.Query(ctx, "SELECT 1 FROM host_groups WHERE env_code=? COLLATE NOCASE LIMIT 1", code)
		if qErr == nil && len(dup.Values) == 0 {
			envCode = code
		}
	}
	result, err := s.db.Execute(ctx, "INSERT OR IGNORE INTO host_groups(name, env_code) VALUES(?, ?)", name, envCode)
	if err == nil && result.Changes != 1 {
		err = ErrHostGroupExists
	}
	return name, err
}

func (s *Store) RenameHostGroup(ctx context.Context, previous, input string) (string, error) {
	name, err := hostGroupName(input)
	if err != nil {
		return "", err
	}
	if name == previous {
		return name, nil
	}
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `UPDATE OR IGNORE host_groups SET name=? WHERE name=? AND NOT EXISTS (
			SELECT 1 FROM hosts h JOIN project_targets p ON h.id=p.host_id WHERE h.host_group=?
		)`, Args: []any{name, previous, previous}},
		{SQL: "UPDATE hosts SET host_group=? WHERE host_group=? AND EXISTS (SELECT 1 FROM host_groups WHERE name=?) AND NOT EXISTS (SELECT 1 FROM host_groups WHERE name=?)", Args: []any{name, previous, name, previous}},
		{SQL: "UPDATE projects SET host_group=? WHERE host_group=? AND EXISTS (SELECT 1 FROM host_groups WHERE name=?) AND NOT EXISTS (SELECT 1 FROM host_groups WHERE name=?)", Args: []any{name, previous, name, previous}},
	})
	if err == nil && results[0].Changes != 1 {
		err = ErrHostGroupUnavailable
	}
	return name, err
}

func (s *Store) DeleteHostGroup(ctx context.Context, name string) error {
	result, err := s.db.Execute(ctx, `DELETE FROM host_groups WHERE name=?
		AND NOT EXISTS (SELECT 1 FROM hosts WHERE host_group=?)
		AND NOT EXISTS (SELECT 1 FROM projects WHERE host_group=?)`, name, name, name)
	if err == nil && result.Changes != 1 {
		return ErrHostGroupUnavailable
	}
	return err
}

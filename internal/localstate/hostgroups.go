package localstate

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/sqlite"
)

var (
	ErrHostGroupName        = errors.New("invalid host group name")
	ErrHostGroupUnavailable = errors.New("host group is missing or in use")
	ErrHostGroupExists      = errors.New("host group already exists")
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
	result, err := s.db.Execute(ctx, "INSERT OR IGNORE INTO host_groups(name) VALUES(?)", name)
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
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `UPDATE OR IGNORE host_groups SET name=? WHERE name=? AND NOT EXISTS (
			SELECT 1 FROM hosts h JOIN project_targets p ON h.id=p.host_id WHERE h.host_group=?
		)`, Args: []any{name, previous, previous}},
		{SQL: "UPDATE hosts SET host_group=? WHERE host_group=? AND changes()=1", Args: []any{name, previous}},
	})
	if err == nil && results[0].Changes != 1 {
		err = ErrHostGroupUnavailable
	}
	return name, err
}

func (s *Store) DeleteHostGroup(ctx context.Context, name string) error {
	result, err := s.db.Execute(ctx, "DELETE FROM host_groups WHERE name=? AND NOT EXISTS (SELECT 1 FROM hosts WHERE host_group=?)", name, name)
	if err == nil && result.Changes != 1 {
		return ErrHostGroupUnavailable
	}
	return err
}

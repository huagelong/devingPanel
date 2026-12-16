package localstate

import (
	"context"
	"encoding/json"
)

type Workspace struct {
	Width                              int
	Collapsed                          bool
	HostID, ProjectID, ContainerHostID int64
	DismissedReminders                 map[string]bool `json:",omitempty"`
}

func (s *Store) Workspace(ctx context.Context) Workspace {
	var prefs Workspace
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key='desktop-workspace'")
	if err == nil && len(rows.Values) > 0 {
		if json.Unmarshal([]byte(rows.Values[0][0].(string)), &prefs) != nil {
			return Workspace{}
		}
	}
	return prefs
}

func (s *Store) SaveWorkspace(ctx context.Context, prefs Workspace) error {
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(ctx, `INSERT INTO settings(key,value) VALUES('desktop-workspace',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(data))
	return err
}

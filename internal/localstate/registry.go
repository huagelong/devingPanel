package localstate

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

type RegistrySettings struct {
	Address, Username, CredentialRef string
	Enabled                          bool
}

func (s *Store) TrackRegistryAuth(ctx context.Context, taskID int64, host Host, directory string, now time.Time) error {
	_, err := s.db.Execute(ctx, "INSERT INTO registry_auth_cleanup VALUES (?,?,?,?,?,?,?)",
		directory, taskID, host.Address, host.Port, host.User, host.Fingerprint, now.UnixMilli())
	return err
}

func (s *Store) ExpiredRegistryAuth(ctx context.Context, host Host, now time.Time) ([]string, error) {
	rows, err := s.db.Query(ctx, "SELECT c.directory FROM registry_auth_cleanup c WHERE c.address=? AND c.port=? AND c.username=? AND c.fingerprint=? AND c.created_ms<=? AND NOT EXISTS (SELECT 1 FROM release_tasks t WHERE t.id=c.task_id AND t.result IN ('pending','running','unknown'))",
		host.Address, host.Port, host.User, host.Fingerprint, now.Add(-24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	var directories []string
	for _, row := range rows.Values {
		directories = append(directories, row[0].(string))
	}
	return directories, nil
}

func (s *Store) ForgetRegistryAuth(ctx context.Context, directory string) error {
	_, err := s.db.Execute(ctx, "DELETE FROM registry_auth_cleanup WHERE directory=?", directory)
	return err
}

func (s *Store) CloseRegistryReview(ctx context.Context, taskID int64) error {
	result, err := s.db.Execute(ctx, "UPDATE release_tasks SET phase='registry-reviewed',result='failed',finished_ms=? WHERE id=? AND registry_ref<>'' AND result='unknown' AND phase IN ('registry-push','registry-pull')", time.Now().UnixMilli(), taskID)
	if err == nil && result.Changes != 1 {
		return errors.New("registry task is no longer awaiting verification")
	}
	return err
}

func (s *Store) RegistrySettings(ctx context.Context) (RegistrySettings, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key='release-registry'")
	var config RegistrySettings
	if err == nil && len(rows.Values) != 0 {
		err = json.Unmarshal([]byte(rows.Values[0][0].(string)), &config)
	}
	return config, err
}

func (s *Store) SaveRegistrySettings(ctx context.Context, config, previous RegistrySettings) error {
	value, _ := json.Marshal(config)
	oldValue, _ := json.Marshal(previous)
	statements := []sqlite.Statement{{SQL: "INSERT INTO settings(key,value) SELECT 'release-registry',? WHERE NOT EXISTS (SELECT 1 FROM release_tasks WHERE registry_ref<>'' AND result IN ('pending','running','unknown')) ON CONFLICT(key) DO UPDATE SET value=excluded.value WHERE settings.value=?", Args: []any{string(value), string(oldValue)}}}
	if previous.CredentialRef != "" && previous.CredentialRef != config.CredentialRef {
		statements = append(statements, sqlite.Statement{
			SQL:  "INSERT OR IGNORE INTO host_credential_cleanup SELECT ? WHERE changes()=1",
			Args: []any{previous.CredentialRef},
		})
	}
	results, err := s.db.Transaction(ctx, statements)
	if err == nil && results[0].Changes != 1 {
		return errors.New("registry settings changed or a registry release is active")
	}
	return err
}

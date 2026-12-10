package localstate

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/egoist/mygo/plugins/sqlite"
)

const cloudSettingsKey = "cloud-backup-settings"

type S3Settings struct {
	Endpoint, Region, Bucket, Prefix, CredentialRef string
	PathStyle                                       bool
}

func (s *Store) S3Settings(ctx context.Context) (S3Settings, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key=?", cloudSettingsKey)
	var config S3Settings
	if err == nil && len(rows.Values) != 0 {
		err = json.Unmarshal([]byte(rows.Values[0][0].(string)), &config)
	}
	return config, err
}

func (s *Store) SaveS3Settings(ctx context.Context, config S3Settings, previousRef string) error {
	value, err := json.Marshal(config)
	if err != nil {
		return err
	}
	statements := []sqlite.Statement{{SQL: `INSERT INTO settings (key,value) VALUES (?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value
		WHERE json_extract(settings.value,'$.CredentialRef')=?`, Args: []any{cloudSettingsKey, string(value), previousRef}}}
	if previousRef != "" && previousRef != config.CredentialRef {
		statements = append(statements, sqlite.Statement{
			SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT ? WHERE changes()=1", Args: []any{previousRef},
		})
	}
	results, err := s.db.Transaction(ctx, statements)
	if err == nil && results[0].Changes != 1 {
		return errors.New("S3 settings changed during save")
	}
	return err
}

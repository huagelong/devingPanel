package localstate

import (
	"context"
	"encoding/json"
)

const (
	UpdateSourceMirror = "mirror"
	UpdateSourceGitHub = "github"
)

type UpdaterSettings struct {
	Source         string `json:"source"`
	AutoCheck      bool   `json:"autoCheck"`
	SkippedVersion string `json:"skippedVersion,omitempty"`
	LastCheckedMS  int64  `json:"lastCheckedMs,omitempty"`
}

func defaultUpdaterSettings() UpdaterSettings {
	return UpdaterSettings{
		Source:    UpdateSourceMirror,
		AutoCheck: true,
	}
}

func NormalizeUpdateSource(source string) string {
	switch source {
	case UpdateSourceGitHub:
		return UpdateSourceGitHub
	default:
		return UpdateSourceMirror
	}
}

func (s *Store) UpdaterSettings(ctx context.Context) UpdaterSettings {
	prefs := defaultUpdaterSettings()
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key='desktop-updater'")
	if err != nil || len(rows.Values) == 0 {
		return prefs
	}
	raw, ok := rows.Values[0][0].(string)
	if !ok {
		return prefs
	}
	if err := json.Unmarshal([]byte(raw), &prefs); err != nil {
		return defaultUpdaterSettings()
	}
	prefs.Source = NormalizeUpdateSource(prefs.Source)
	return prefs
}

func (s *Store) SaveUpdaterSettings(ctx context.Context, prefs UpdaterSettings) error {
	prefs.Source = NormalizeUpdateSource(prefs.Source)
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(ctx, `INSERT INTO settings(key,value) VALUES('desktop-updater',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(data))
	return err
}

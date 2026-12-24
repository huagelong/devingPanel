package localstate

import (
	"context"
	"encoding/json"
	"strings"
)

const (
	DefaultBossKey    = "CmdOrCtrl+Alt+H"
	windowBehaviorKey = "desktop-window-behavior"
)

type WindowBehavior struct {
	MinimizeToTray    bool   `json:"minimizeToTray"`
	BossKeyEnabled    bool   `json:"bossKeyEnabled"`
	BossKey           string `json:"bossKey"`
	BossKeyLockScreen bool   `json:"bossKeyLockScreen"`
}

func defaultWindowBehavior() WindowBehavior {
	return WindowBehavior{
		BossKey: DefaultBossKey,
	}
}

func (s *Store) WindowBehavior(ctx context.Context) WindowBehavior {
	defaults := defaultWindowBehavior()
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key=?", windowBehaviorKey)
	if err != nil || len(rows.Values) == 0 {
		return defaults
	}
	raw, ok := rows.Values[0][0].(string)
	if !ok {
		return defaults
	}
	var prefs WindowBehavior
	if err := json.Unmarshal([]byte(raw), &prefs); err != nil {
		return defaults
	}
	prefs.BossKey = strings.TrimSpace(prefs.BossKey)
	return prefs
}

func (s *Store) SaveWindowBehavior(ctx context.Context, prefs WindowBehavior) error {
	prefs.BossKey = strings.TrimSpace(prefs.BossKey)
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, windowBehaviorKey, string(data))
	return err
}

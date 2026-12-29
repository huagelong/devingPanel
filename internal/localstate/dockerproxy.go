package localstate

import (
	"context"
	"encoding/json"
)

// DockerProxy 只保存在当前电脑，不随项目发布或配置备份迁移。
type DockerProxy struct {
	Mode    string
	Address string
	Bypass  string
}

func (s *Store) DockerProxy(ctx context.Context) (DockerProxy, error) {
	var p DockerProxy
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key='docker-proxy'")
	if err != nil || len(rows.Values) == 0 {
		return p, err
	}
	raw, _ := rows.Values[0][0].(string)
	err = json.Unmarshal([]byte(raw), &p)
	return p, err
}

func (s *Store) SaveDockerProxy(ctx context.Context, p DockerProxy) error {
	if p.Mode != "manual" {
		p.Address, p.Bypass = "", ""
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(ctx, "INSERT INTO settings(key,value) VALUES('docker-proxy',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(data))
	return err
}

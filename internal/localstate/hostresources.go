package localstate

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

const DefaultHostCollectionSeconds = 60

func (s *Store) HostCollectionSeconds(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM settings WHERE key='host-collection-seconds'")
	if err != nil || len(rows.Values) == 0 {
		return DefaultHostCollectionSeconds, err
	}
	seconds, err := strconv.Atoi(rows.Values[0][0].(string))
	if err != nil || seconds < 10 || seconds > 3600 {
		return DefaultHostCollectionSeconds, errors.New("invalid host collection interval")
	}
	return seconds, nil
}

func (s *Store) SetHostCollectionSeconds(ctx context.Context, seconds int) error {
	if seconds < 10 || seconds > 3600 {
		return errors.New("invalid host collection interval")
	}
	_, err := s.db.Execute(ctx, `INSERT INTO settings (key,value) VALUES ('host-collection-seconds',?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, strconv.Itoa(seconds))
	return err
}

type HostResourceSample struct {
	ContainerCountCurrent                         bool `json:",omitempty"`
	RunningContainers                             *int `json:",omitempty"`
	CollectedAt                                   time.Time
	CPUPercent, MemoryPercent, RootDiskPercent    float64
	MemoryUsedKiB, MemoryTotalKiB                 float64
	ReceiveBytesPerSecond, TransmitBytesPerSecond float64
	Disk                                          *DiskRates `json:",omitempty"`
}

type DiskRates struct {
	Read, Write float64
}

type HostResourcePoint struct {
	CollectedAt time.Time
	Run         string
	Sequence    int64
	Percent     float64
	Sample      *HostResourceSample
}

func (s *Store) SaveHostResourceSample(ctx context.Context, hostID int64, source, run string, sequence int64, sample HostResourceSample) error {
	sample.ContainerCountCurrent = sample.RunningContainers != nil
	data, err := json.Marshal(sample)
	if err != nil {
		return err
	}
	_, err = s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `INSERT INTO host_resource_samples(host_id,source,sample)
			SELECT id,?,? FROM hosts WHERE id=?
			ON CONFLICT(host_id) DO UPDATE SET source=excluded.source,sample=CASE WHEN source=excluded.source AND json_extract(excluded.sample,'$.RunningContainers') IS NULL
            AND json_extract(sample,'$.RunningContainers') IS NOT NULL THEN json_set(excluded.sample,'$.RunningContainers',json_extract(sample,'$.RunningContainers'))
            ELSE excluded.sample END`, Args: []any{source, string(data), hostID}},
		{SQL: `INSERT OR REPLACE INTO host_resource_history(host_id,source,collected_ms,run,sequence,cpu,sample)
			SELECT id,?,?,?,?,?,? FROM hosts WHERE id=?`, Args: []any{source, sample.CollectedAt.UnixMilli(), run, sequence, sample.CPUPercent, string(data), hostID}},
		{SQL: "DELETE FROM host_resource_history WHERE host_id=? AND collected_ms<?",
			Args: []any{hostID, sample.CollectedAt.Add(-24 * time.Hour).UnixMilli()}},
	})
	return err
}

func (s *Store) HostResourceHistory(ctx context.Context, hostID int64, source string, from, until time.Time) ([]HostResourcePoint, error) {
	rows, err := s.db.Query(ctx, `SELECT collected_ms,run,sequence,CAST(cpu AS REAL),sample FROM host_resource_history
		WHERE host_id=? AND source=? AND collected_ms BETWEEN ? AND ? ORDER BY collected_ms`,
		hostID, source, from.UnixMilli(), until.UnixMilli())
	if err != nil {
		return nil, err
	}
	points := make([]HostResourcePoint, 0, len(rows.Values))
	for _, row := range rows.Values {
		point := HostResourcePoint{
			CollectedAt: time.UnixMilli(row[0].(int64)), Run: row[1].(string),
			Sequence: row[2].(int64), Percent: row[3].(float64),
		}
		if data, ok := row[4].(string); ok {
			if err := json.Unmarshal([]byte(data), &point.Sample); err != nil {
				return nil, err
			}
		}
		points = append(points, point)
	}
	return points, nil
}

func (s *Store) HostResourceSample(ctx context.Context, hostID int64, source string) (HostResourceSample, bool, error) {
	var sample HostResourceSample
	rows, err := s.db.Query(ctx, "SELECT sample FROM host_resource_samples WHERE host_id=? AND source=?", hostID, source)
	if err != nil || len(rows.Values) == 0 {
		return sample, false, err
	}
	err = json.Unmarshal([]byte(rows.Values[0][0].(string)), &sample)
	return sample, err == nil, err
}

type HostSnapshot struct {
	HostResourceSample
	Status      string
	CheckedAt   time.Time
	ConnectedAt time.Time
}

func (s *Store) MigrateHostSources(ctx context.Context, hosts []Host, previous, current func(Host) string) error {
	rows, err := s.db.Query(ctx, "SELECT 1 FROM settings WHERE key='host-source-v2'")
	if err != nil || len(rows.Values) > 0 {
		return err
	}
	var changes []sqlite.Statement
	for _, host := range hosts {
		args := []any{current(host), host.ID, previous(host)}
		for _, table := range []string{"host_checks", "host_docker_checks", "host_resource_samples", "host_resource_history"} {
			changes = append(changes, sqlite.Statement{SQL: "UPDATE " + table + " SET source=? WHERE host_id=? AND source=?", Args: args})
		}
	}
	changes = append(changes, sqlite.Statement{SQL: "INSERT INTO settings(key,value) VALUES ('host-source-v2','1')"})
	_, err = s.db.Transaction(ctx, changes)
	return err
}

func (s *Store) SaveHostCheck(ctx context.Context, id int64, source, status string, at time.Time, connected bool) error {
	last := int64(0)
	if connected {
		last = at.UnixMilli()
	}
	changes := []sqlite.Statement{{SQL: `INSERT INTO host_checks(host_id,source,status,checked_ms,connected_ms)
        SELECT id,?,?,?,? FROM hosts WHERE id=?
        ON CONFLICT(host_id) DO UPDATE SET
        status=CASE WHEN source!=excluded.source OR excluded.checked_ms>=checked_ms THEN excluded.status ELSE status END,
        checked_ms=CASE WHEN source!=excluded.source THEN excluded.checked_ms ELSE max(checked_ms,excluded.checked_ms) END,
        connected_ms=CASE WHEN source!=excluded.source THEN excluded.connected_ms ELSE max(connected_ms,excluded.connected_ms) END,
        source=excluded.source`, Args: []any{source, status, at.UnixMilli(), last, id}}}
	switch status {
	case "ready", "docker-missing", "docker-denied", "docker-unavailable", "compose-unavailable", "compose-incompatible":
		changes = append(changes, sqlite.Statement{SQL: `INSERT INTO host_docker_checks(host_id,source,status,checked_ms)
			SELECT id,?,?,? FROM hosts WHERE id=? ON CONFLICT(host_id) DO UPDATE SET
			source=excluded.source,status=excluded.status,checked_ms=excluded.checked_ms
			WHERE source!=excluded.source OR checked_ms<=excluded.checked_ms`, Args: []any{source, status, at.UnixMilli(), id}})
	}
	_, err := s.db.Transaction(ctx, changes)
	return err
}

func (s *Store) HostSnapshot(ctx context.Context, id int64, source string) (HostSnapshot, error) {
	var snapshot HostSnapshot
	rows, err := s.db.Query(ctx, `SELECT r.sample,c.status,c.checked_ms,c.connected_ms,d.status FROM hosts h
        LEFT JOIN host_resource_samples r ON r.host_id=h.id AND r.source=?
        LEFT JOIN host_checks c ON c.host_id=h.id AND c.source=?
        LEFT JOIN host_docker_checks d ON d.host_id=h.id AND d.source=?
        WHERE h.id=?`, source, source, source, id)
	if err != nil || len(rows.Values) == 0 {
		return snapshot, err
	}
	row := rows.Values[0]
	if data, ok := row[0].(string); ok {
		if err := json.Unmarshal([]byte(data), &snapshot.HostResourceSample); err != nil {
			return snapshot, err
		}
		snapshot.ConnectedAt = snapshot.CollectedAt
		snapshot.Status = "online"
		snapshot.CheckedAt = snapshot.CollectedAt
	}
	if status, ok := row[1].(string); ok {
		if row[2].(int64) >= snapshot.CollectedAt.UnixMilli() {
			snapshot.Status = status
			snapshot.CheckedAt = time.UnixMilli(row[2].(int64))
		}
		if ms := row[3].(int64); ms > 0 && ms > snapshot.ConnectedAt.UnixMilli() {
			snapshot.ConnectedAt = time.UnixMilli(ms)
		}
	}
	if docker, ok := row[4].(string); ok && snapshot.Status == "online" {
		snapshot.Status = docker
	}
	return snapshot, nil
}

package localstate

import "context"

const DockerBuildEvent = "docker-build"

func (s *Store) AppendDockerBuildEvent(ctx context.Context, taskID int64, message string) error {
	_, err := s.db.Execute(ctx, `INSERT INTO release_events(task_id,recorded_at,phase,result)
		VALUES (?,datetime('now','localtime'),?,?)`, taskID, DockerBuildEvent, message)
	return err
}

type ReleaseEvent struct {
	RecordedAt, Phase, Result string
}

func (s *Store) ReadReleaseEvents(ctx context.Context, taskID int64) ([]ReleaseEvent, error) {
	rows, err := s.db.Query(ctx, "SELECT recorded_at,phase,result FROM release_events WHERE task_id=? ORDER BY id", taskID)
	if err != nil {
		return nil, err
	}
	events := make([]ReleaseEvent, 0, len(rows.Values))
	for _, row := range rows.Values {
		events = append(events, ReleaseEvent{RecordedAt: row[0].(string), Phase: row[1].(string), Result: row[2].(string)})
	}
	return events, nil
}

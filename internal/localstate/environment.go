package localstate

import "context"

type EnvironmentVariable struct {
	Name, Value, CredentialRef string
	HostID                     int64
}

func (s *Store) ProjectEnvironment(ctx context.Context, projectID int64) ([]EnvironmentVariable, error) {
	rows, err := s.db.Query(ctx, `SELECT host_id,name,value,credential_ref FROM project_environment
		WHERE project_id=? ORDER BY host_id,name`, projectID)
	if err != nil {
		return nil, err
	}
	var variables []EnvironmentVariable
	for _, row := range rows.Values {
		variables = append(variables, EnvironmentVariable{
			HostID: row[0].(int64), Name: row[1].(string),
			Value: row[2].(string), CredentialRef: row[3].(string),
		})
	}
	return variables, nil
}

func (s *Store) SaveEnvironmentVariable(ctx context.Context, projectID int64, variable EnvironmentVariable) error {
	_, err := s.db.Execute(ctx, `INSERT INTO project_environment(project_id,host_id,name,value,credential_ref)
		VALUES(?,?,?,?,?) ON CONFLICT(project_id,host_id,name) DO UPDATE SET value=excluded.value,credential_ref=excluded.credential_ref`,
		projectID, variable.HostID, variable.Name, variable.Value, variable.CredentialRef)
	return err
}

func (s *Store) DeleteEnvironmentVariable(ctx context.Context, projectID int64, variable EnvironmentVariable) error {
	_, err := s.db.Execute(ctx, "DELETE FROM project_environment WHERE project_id=? AND host_id=? AND name=?",
		projectID, variable.HostID, variable.Name)
	return err
}

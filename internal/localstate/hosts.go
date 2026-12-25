package localstate

import (
	"context"
	"errors"

	"github.com/egoist/mygo/plugins/sqlite"

	"github.com/huagelong/devingPanel/internal/hostcheck"
)

const deletableHost = `SELECT id FROM hosts WHERE id=? AND NOT EXISTS (
	SELECT 1 FROM release_tasks t
	LEFT JOIN release_batch_targets b ON b.task_id=t.id
	LEFT JOIN release_remote r ON r.task_id=t.id
	WHERE coalesce(b.host_id,nullif(t.host_id,0),r.host_id)=hosts.id
	AND (t.result IN ('pending','running') OR EXISTS (
		SELECT 1 FROM release_batch_targets peer JOIN release_tasks pt ON pt.id=peer.task_id
		WHERE peer.batch_id=b.batch_id AND pt.result IN ('pending','running')
	)))`

func (s *Store) HostProjectCount(ctx context.Context, hostID int64) (int64, error) {
	rows, err := s.db.Query(ctx, "SELECT count(*) FROM project_targets WHERE host_id=?", hostID)
	if err != nil {
		return 0, err
	}
	return rows.Values[0][0].(int64), nil
}

func (s *Store) DeleteHost(ctx context.Context, hostID int64) error {
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT credential_ref FROM hosts WHERE credential_ref<>'' AND id IN (" + deletableHost + ")", Args: []any{hostID}},
		{SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT proxy_credential_ref FROM hosts WHERE proxy_credential_ref<>'' AND id IN (" + deletableHost + ")", Args: []any{hostID}},
		{SQL: "INSERT OR IGNORE INTO host_credential_cleanup SELECT credential_ref FROM project_environment WHERE credential_ref<>'' AND host_id IN (" + deletableHost + ")", Args: []any{hostID}},
		{SQL: "DELETE FROM project_environment WHERE host_id IN (" + deletableHost + ")", Args: []any{hostID}},
		{SQL: "DELETE FROM project_targets WHERE host_id IN (" + deletableHost + ")", Args: []any{hostID}},
		{SQL: "DELETE FROM hosts WHERE id IN (" + deletableHost + ")", Args: []any{hostID}},
	})
	if err != nil {
		return err
	}
	if results[len(results)-1].Changes != 1 {
		return errors.New("host was removed or has a release in progress")
	}
	return nil
}

func (s *Store) HostCredentialsToRemove(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT credential_ref FROM host_credential_cleanup c
		WHERE NOT EXISTS (SELECT 1 FROM hosts h WHERE h.credential_ref=c.credential_ref)
		AND NOT EXISTS (SELECT 1 FROM hosts h WHERE h.proxy_credential_ref=c.credential_ref)
		AND NOT EXISTS (SELECT 1 FROM project_environment e WHERE e.credential_ref=c.credential_ref)`)
	if err != nil {
		return nil, err
	}
	refs := make([]string, 0, len(rows.Values))
	for _, row := range rows.Values {
		refs = append(refs, row[0].(string))
	}
	return refs, nil
}

func (s *Store) FinishHostCredentialRemoval(ctx context.Context, ref string) error {
	_, err := s.db.Execute(ctx, "DELETE FROM host_credential_cleanup WHERE credential_ref=?", ref)
	return err
}

type Host struct {
	ID int64
	hostcheck.Endpoint
	Name, Group, Note                                      string
	Auth, CredentialRef, Fingerprint                       string
	ProxyKind, ProxyAddress, ProxyUser, ProxyCredentialRef string
	ProxyPort                                              int
	JumpIDs                                                string
}

func addHostRouteColumns(ctx context.Context, db *sqlite.DB) error {
	rows, err := db.Query(ctx, "PRAGMA table_info(hosts)")
	if err != nil {
		return err
	}
	existing := make(map[string]bool, len(rows.Values))
	for _, row := range rows.Values {
		existing[row[1].(string)] = true
	}
	var statements []sqlite.Statement
	for _, name := range []string{"proxy_kind", "proxy_address", "proxy_user", "proxy_credential_ref", "jump_ids"} {
		if !existing[name] {
			statements = append(statements, sqlite.Statement{SQL: "ALTER TABLE hosts ADD COLUMN " + name + " TEXT NOT NULL DEFAULT ''"})
		}
	}
	if !existing["proxy_port"] {
		statements = append(statements, sqlite.Statement{SQL: "ALTER TABLE hosts ADD COLUMN proxy_port INTEGER NOT NULL DEFAULT 0"})
	}
	if len(statements) == 0 {
		return nil
	}
	_, err = db.Transaction(ctx, statements)
	return err
}

func (s *Store) Hosts(ctx context.Context) ([]Host, error) {
	rows, err := s.db.Query(ctx, `SELECT id, address, port, username, name, host_group, note, auth, credential_ref, fingerprint,
		proxy_kind,proxy_address,proxy_port,proxy_user,proxy_credential_ref,jump_ids
		FROM hosts ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	hosts := make([]Host, 0, len(rows.Values))
	for _, row := range rows.Values {
		hosts = append(hosts, Host{
			ID:       row[0].(int64),
			Endpoint: hostcheck.Endpoint{Address: row[1].(string), Port: int(row[2].(int64)), User: row[3].(string)},
			Name:     row[4].(string), Group: row[5].(string), Note: row[6].(string),
			Auth: row[7].(string), CredentialRef: row[8].(string), Fingerprint: row[9].(string),
			ProxyKind: row[10].(string), ProxyAddress: row[11].(string), ProxyPort: int(row[12].(int64)),
			ProxyUser: row[13].(string), ProxyCredentialRef: row[14].(string), JumpIDs: row[15].(string),
		})
	}
	return hosts, nil
}

func (s *Store) AddHost(ctx context.Context, host Host) (Host, error) {
	result, err := s.db.Execute(ctx, `INSERT INTO hosts
		(name, address, port, username, host_group, note, auth, credential_ref, fingerprint,
		proxy_kind,proxy_address,proxy_port,proxy_user,proxy_credential_ref,jump_ids)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, host.Name, host.Address, host.Port,
		host.User, host.Group, host.Note, host.Auth, host.CredentialRef, host.Fingerprint,
		host.ProxyKind, host.ProxyAddress, host.ProxyPort, host.ProxyUser, host.ProxyCredentialRef, host.JumpIDs)
	if err != nil {
		return Host{}, err
	}
	host.ID = result.LastInsertID
	return host, nil
}

func (s *Store) UpdateHost(ctx context.Context, previous, host Host) error {
	if canonicalHostGroup(previous.Group) != canonicalHostGroup(host.Group) {
		inUse, err := s.db.Query(ctx, `SELECT 1 FROM project_targets pt
			JOIN projects p ON p.id=pt.project_id
			WHERE pt.host_id=? AND (p.host_group<>'' OR (SELECT count(*) FROM project_targets pt2 WHERE pt2.project_id=p.id)>1)
			LIMIT 1`, previous.ID)
		if err != nil {
			return err
		}
		if len(inUse.Values) > 0 {
			return ErrHostGroupInUse
		}
	}
	results, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `UPDATE hosts
		SET name=?, address=?, port=?, username=?, host_group=?, note=?, auth=?, credential_ref=?, fingerprint=?,
		proxy_kind=?,proxy_address=?,proxy_port=?,proxy_user=?,proxy_credential_ref=?,jump_ids=?
		WHERE id=? AND address=? AND port=? AND username=? AND auth=? AND credential_ref=? AND fingerprint=?
		AND proxy_kind=? AND proxy_address=? AND proxy_port=? AND proxy_user=? AND proxy_credential_ref=? AND jump_ids=?`,
			Args: []any{host.Name, host.Address, host.Port, host.User, host.Group, host.Note, host.Auth, host.CredentialRef, host.Fingerprint,
				host.ProxyKind, host.ProxyAddress, host.ProxyPort, host.ProxyUser, host.ProxyCredentialRef, host.JumpIDs,
				previous.ID, previous.Address, previous.Port, previous.User, previous.Auth, previous.CredentialRef, previous.Fingerprint,
				previous.ProxyKind, previous.ProxyAddress, previous.ProxyPort, previous.ProxyUser, previous.ProxyCredentialRef, previous.JumpIDs}},
		{SQL: `INSERT OR IGNORE INTO host_credential_cleanup(credential_ref)
			SELECT old FROM (SELECT ? AS old, ? AS current UNION ALL SELECT ?, ?)
			WHERE changes()=1 AND old<>'' AND old<>current`,
			Args: []any{previous.CredentialRef, host.CredentialRef, previous.ProxyCredentialRef, host.ProxyCredentialRef}},
	})
	if err != nil {
		return err
	}
	if results[0].Changes != 1 {
		return errors.New("host connection changed before save")
	}
	return nil
}

func (s *Store) SetHostFingerprint(ctx context.Context, id int64, expected, fingerprint string) error {
	result, err := s.db.Execute(ctx, "UPDATE hosts SET fingerprint = ? WHERE id = ? AND fingerprint = ?", fingerprint, id, expected)
	if err != nil {
		return err
	}
	if result.Changes != 1 {
		return errors.New("host fingerprint changed before save")
	}
	return nil
}

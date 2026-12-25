package localstate

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/huagelong/devingPanel/internal/hostcheck"
)

func TestDeleteProjectKeepsHistoryAndQueuesCredentials(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	project, err := store.ImportProject(ctx, "project")
	must(err)
	host, err := store.AddHost(ctx, Host{Name: "test host"})
	must(err)
	must(store.SaveProjectTargets(ctx, project.ID, []int64{host.ID}))
	must(store.SaveEnvironmentVariable(ctx, project.ID, EnvironmentVariable{Name: "API_KEY", CredentialRef: "test-credential"}))
	task, err := store.CreateReleaseTask(ctx, ReleaseTask{ProjectID: project.ID, Tag: "old", Result: "unknown"})
	must(err)
	if err := store.DeleteProject(ctx, project.ID); !errors.Is(err, ErrProjectDeletionBlocked) {
		t.Fatalf("delete with unknown release = %v", err)
	}
	targets, err := store.ProjectTargets(ctx, project.ID)
	if err != nil || !slices.Equal(targets, []int64{host.ID}) {
		t.Fatalf("targets after blocked deletion = %v, %v", targets, err)
	}
	must(store.ResolveReleaseTask(ctx, &task, "verified", "healthy"))
	must(store.DeleteProject(ctx, project.ID))
	targets, err = store.ProjectTargets(ctx, project.ID)
	if err != nil || len(targets) != 0 {
		t.Fatalf("targets after deletion = %v, %v", targets, err)
	}
	variables, err := store.ProjectEnvironment(ctx, project.ID)
	if err != nil || len(variables) != 0 {
		t.Fatalf("variables after deletion = %v, %v", variables, err)
	}
	refs, err := store.HostCredentialsToRemove(ctx)
	if err != nil || !slices.Equal(refs, []string{"test-credential"}) {
		t.Fatalf("cleanup queue = %v, %v", refs, err)
	}
	history, err := store.ReadReleaseDetails(ctx, task.ID)
	if err != nil || len(history) != 1 || history[0].ProjectID != project.ID {
		t.Fatalf("release history = %v, %v", history, err)
	}
	recreated, err := store.ImportProject(ctx, project.Directory)
	must(err)
	if recreated.ID == project.ID {
		t.Fatal("recreated project reused the deleted project's ID")
	}
}

func TestOpenMigratesProjectsTableKeepingRelatedRows(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(dir, "devingpanel.sqlite"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Transaction(ctx, []sqlite.Statement{
		{SQL: `PRAGMA foreign_keys = ON`},
		{SQL: `CREATE TABLE projects (id INTEGER PRIMARY KEY AUTOINCREMENT, directory TEXT NOT NULL UNIQUE)`},
		{SQL: `CREATE TABLE hosts (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, address TEXT NOT NULL, port INTEGER NOT NULL, username TEXT NOT NULL, host_group TEXT NOT NULL, note TEXT NOT NULL, auth TEXT NOT NULL, credential_ref TEXT NOT NULL, fingerprint TEXT NOT NULL, UNIQUE(address, port, username))`},
		{SQL: `CREATE TABLE project_targets (project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, host_id INTEGER NOT NULL REFERENCES hosts(id), position INTEGER NOT NULL, PRIMARY KEY(project_id, host_id), UNIQUE(project_id, position))`},
		{SQL: `CREATE TABLE project_environment (project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, host_id INTEGER NOT NULL, name TEXT NOT NULL, value TEXT NOT NULL, credential_ref TEXT NOT NULL, PRIMARY KEY(project_id,host_id,name))`},
		{SQL: `CREATE TABLE mcp_grants (project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE, digest TEXT NOT NULL, permissions INTEGER NOT NULL, PRIMARY KEY(project_id,host_id))`},
		{SQL: `CREATE TABLE project_restore_review (project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE)`},
		{SQL: `INSERT INTO projects (id, directory) VALUES (1, 'D:\\code\\demo')`},
		{SQL: `INSERT INTO projects (id, directory) VALUES (5, 'D:\\code\\deleted')`},
		{SQL: `DELETE FROM projects WHERE id = 5`},
		{SQL: `INSERT INTO hosts (id, name, address, port, username, host_group, note, auth, credential_ref, fingerprint) VALUES (1, 'vps', '192.0.2.1', 22, 'root', '', '', 'password', '', 'fp')`},
		{SQL: `INSERT INTO project_targets (project_id, host_id, position) VALUES (1, 1, 0)`},
		{SQL: `INSERT INTO project_environment (project_id, host_id, name, value, credential_ref) VALUES (1, 0, 'ENV_MODE', 'prod', '')`},
		{SQL: `INSERT INTO mcp_grants (project_id, host_id, digest, permissions) VALUES (1, 1, 'abc', 1)`},
		{SQL: `INSERT INTO project_restore_review (project_id) VALUES (1)`},
	})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("migration failed: %v", err)
	}
	defer store.Close()

	projects, err := store.Projects(ctx)
	if err != nil || len(projects) != 1 || projects[0].ID != 1 || projects[0].ManifestFile() != "devingpanel.yaml" {
		t.Fatalf("unexpected migrated projects: %+v, %v", projects, err)
	}
	targets, err := store.ProjectTargets(ctx, 1)
	if err != nil || !slices.Equal(targets, []int64{1}) {
		t.Fatalf("migration lost project_targets: %v, %v", targets, err)
	}
	vars, err := store.ProjectEnvironment(ctx, 1)
	if err != nil || len(vars) != 1 || vars[0].Name != "ENV_MODE" {
		t.Fatalf("migration lost project_environment: %+v, %v", vars, err)
	}
	needsReview, err := store.ProjectNeedsReview(ctx, 1)
	if err != nil || !needsReview {
		t.Fatalf("migration lost project_restore_review: %v, %v", needsReview, err)
	}
	grants, err := store.db.Query(ctx, "SELECT project_id, host_id, digest FROM mcp_grants")
	if err != nil || len(grants.Values) != 1 {
		t.Fatalf("migration lost mcp_grants: %+v, %v", grants, err)
	}

	// 同目录不同主机组环境应获得独立项目编号，且不复用已删除的编号 5。
	second, err := store.ImportProjectEnv(ctx, `D:\code\demo`, "生产", ".devingpanel/prod/devingpanel.docker.yaml")
	if err != nil || second.ID <= 5 || second.HostGroup != "生产" || second.ConfigFile != ".devingpanel/prod/devingpanel.docker.yaml" {
		t.Fatalf("second env import failed or reused deleted ID: %+v, %v", second, err)
	}
}

func TestImportAndRelocateMultiConfigProjects(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	dir := t.TempDir()
	first, err := store.ImportProjectEnv(ctx, dir, "", "devingpanel.docker.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dup, err := store.ImportProjectEnv(ctx, dir, "", "devingpanel.direct.yaml")
	if err != nil || dup.ID != first.ID {
		t.Fatalf("same dir+host_group should return existing project: %+v vs %+v (%v)", dup, first, err)
	}
	second, err := store.ImportProjectEnv(ctx, dir, "prod", ".devingpanel/prod/devingpanel.docker.yaml")
	if err != nil || second.ID == first.ID {
		t.Fatalf("same dir different host_group failed: %+v, %v", second, err)
	}
	if err := store.SetProjectConfigFile(ctx, first.ID, "devingpanel.direct.yaml"); err != nil {
		t.Fatal(err)
	}
	movedDir := t.TempDir()
	relinked, err := store.RelocateProjectFile(ctx, second, movedDir, ".devingpanel/prod/devingpanel.direct.yaml")
	if err != nil || relinked.ID != second.ID || relinked.Directory != movedDir || relinked.ConfigFile != ".devingpanel/prod/devingpanel.direct.yaml" {
		t.Fatalf("relink failed: %+v, %v", relinked, err)
	}
	if _, err := store.RelocateProjectFile(ctx, first, movedDir, "devingpanel.docker.yaml"); err != nil {
		t.Fatalf("different host_group in same moved dir should succeed: %v", err)
	}
}

func TestSaveProjectTargetsEnforcesSingleHostGroup(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_, err = store.CreateHostGroup(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateHostGroup(ctx, "prod")
	if err != nil {
		t.Fatal(err)
	}
	hTest1, err := store.AddHost(ctx, Host{Name: "t1", Group: "test", Endpoint: hostcheck.Endpoint{Address: "192.0.2.10", Port: 22, User: "root"}})
	if err != nil {
		t.Fatal(err)
	}
	hTest2, err := store.AddHost(ctx, Host{Name: "t2", Group: "test", Endpoint: hostcheck.Endpoint{Address: "192.0.2.11", Port: 22, User: "root"}})
	if err != nil {
		t.Fatal(err)
	}
	hProd1, err := store.AddHost(ctx, Host{Name: "p1", Group: "prod", Endpoint: hostcheck.Endpoint{Address: "192.0.2.20", Port: 22, User: "root"}})
	if err != nil {
		t.Fatal(err)
	}
	project, err := store.ImportProjectEnv(ctx, t.TempDir(), "test", ".devingpanel/test/devingpanel.docker.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProjectTargets(ctx, project.ID, []int64{hTest1.ID, hTest2.ID}); err != nil {
		t.Fatalf("same-group targets should be allowed: %v", err)
	}
	if err := store.SaveProjectTargets(ctx, project.ID, []int64{hTest1.ID, hProd1.ID}); !errors.Is(err, ErrMixedHostGroups) {
		t.Fatalf("expected ErrMixedHostGroups, got %v", err)
	}
	if err := store.SaveProjectTargets(ctx, project.ID, []int64{hProd1.ID}); !errors.Is(err, ErrMixedHostGroups) {
		t.Fatalf("expected ErrMixedHostGroups for mismatched project group, got %v", err)
	}
	moved := hTest1
	moved.Group = "prod"
	if err := store.UpdateHost(ctx, hTest1, moved); !errors.Is(err, ErrHostGroupInUse) {
		t.Fatalf("expected ErrHostGroupInUse when moving bound host group, got %v", err)
	}
}

func TestOpenMigratesMidSessionProjectsTableToHostGroup(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(dir, "devingpanel.sqlite"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Transaction(ctx, []sqlite.Statement{
		{SQL: `PRAGMA foreign_keys = ON`},
		{SQL: `CREATE TABLE projects (id INTEGER PRIMARY KEY AUTOINCREMENT, directory TEXT NOT NULL, config_file TEXT NOT NULL DEFAULT 'devingpanel.yaml', UNIQUE(directory, config_file))`},
		{SQL: `CREATE TABLE hosts (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, address TEXT NOT NULL, port INTEGER NOT NULL, username TEXT NOT NULL, host_group TEXT NOT NULL, note TEXT NOT NULL, auth TEXT NOT NULL, credential_ref TEXT NOT NULL, fingerprint TEXT NOT NULL, UNIQUE(address, port, username))`},
		{SQL: `CREATE TABLE project_targets (project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, host_id INTEGER NOT NULL REFERENCES hosts(id), position INTEGER NOT NULL, PRIMARY KEY(project_id, host_id), UNIQUE(project_id, position))`},
		{SQL: `INSERT INTO hosts (id, name, address, port, username, host_group, note, auth, credential_ref, fingerprint) VALUES (1, 't', '192.0.2.1', 22, 'root', 'test', '', 'password', '', 'fp')`},
		{SQL: `INSERT INTO projects (id, directory, config_file) VALUES (1, 'D:\\code\\app', 'devingpanel.yaml')`},
		{SQL: `INSERT INTO projects (id, directory, config_file) VALUES (2, 'D:\\code\\app', 'devingpanel.direct.yaml')`},
		{SQL: `INSERT INTO project_targets (project_id, host_id, position) VALUES (2, 1, 0)`},
	})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("mid-session migration failed: %v", err)
	}
	defer store.Close()
	projects, err := store.Projects(ctx)
	if err != nil || len(projects) != 2 {
		t.Fatalf("expected 2 migrated envs: %+v, %v", projects, err)
	}
	if projects[0].HostGroup != "" || projects[1].HostGroup != "test" {
		t.Fatalf("unexpected inferred host groups: %+v", projects)
	}
}

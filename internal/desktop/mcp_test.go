package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func newMCPFixture(t *testing.T, permissions int64) (*panelMCP, mcpTarget, mcpSnapshot) {
	t.Helper()
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	dir := t.TempDir()
	c := sampleComponent("static")
	c.Command = "echo private-build-command"
	m := projectconfig.Manifest{Version: 1, Name: "sample", Tag: "{timestamp}", Components: []projectconfig.Component{c}}
	if _, err := projectconfig.Save(dir, nil, m); err != nil {
		t.Fatal(err)
	}
	project, err := store.ImportProject(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := store.AddHost(ctx, localstate.Host{Name: "staging", Endpoint: hostcheck.Endpoint{Address: "127.0.0.1", Port: 1, User: "private-user"}, Auth: "none", Note: "private-note", Fingerprint: "private-key"})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SaveProjectTargets(ctx, project.ID, []int64{h.ID}); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveEnvironmentVariable(ctx, project.ID, localstate.EnvironmentVariable{Name: "KEY", Value: "private-value"}); err != nil {
		t.Fatal(err)
	}
	target := mcpTarget{project.ID, h.ID}
	v, err := readMCPSnapshot(ctx, store, target)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SaveMCPGrant(ctx, localstate.MCPGrant{ProjectID: project.ID, HostID: h.ID, Digest: v.digest, Permissions: permissions}); err != nil {
		t.Fatal(err)
	}
	a := New(ctx)
	a.store = store
	a.dataStatus.Set("ready")
	var main sync.Mutex
	p := &panelMCP{app: a, store: store, token: rand.Text(), onMain: func(fn func()) { main.Lock(); defer main.Unlock(); fn() }}
	a.mcp.server.Set(p)
	return p, target, v
}

func TestMCPHTTPAccessAndScope(t *testing.T) {
	p, target, v := newMCPFixture(t, mcpRead)
	server := httptest.NewUnstartedServer(nil)
	addr := server.Listener.Addr().String()
	server.Config.Handler = p.handler(addr)
	server.Start()
	defer server.Close()
	rpc := func(token, host, origin, method, params string, want int) string {
		t.Helper()
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params)
		req, err := http.NewRequest("POST", server.URL+"/mcp", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Mcp-Protocol-Version", "2025-06-18")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("HTTP %d: %s (%v)", resp.StatusCode, data, err)
		}
		if strings.Contains(string(data), "private-") || strings.Contains(string(data), p.token) {
			t.Fatal("private data in tool output")
		}
		return string(data)
	}
	rpc("wrong", addr, "", "tools/list", "{}", 401)
	rpc(p.token, "example.org", "", "tools/list", "{}", 403)
	rpc(p.token, addr, "https://example.org", "tools/list", "{}", 403)
	p.app.screenLock.locked.Set(true)
	rpc(p.token, addr, "", "tools/list", "{}", 403)
	p.app.screenLock.locked.Set(false)
	p.app.backupRestoring.Set(true)
	rpc(p.token, addr, "", "tools/list", "{}", 403)
	p.app.backupRestoring.Set(false)
	init := rpc(p.token, addr, "", "initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`, 200)
	if !strings.Contains(init, "devingPanel") {
		t.Fatal(init)
	}
	tools := rpc(p.token, addr, "", "tools/list", "{}", 200)
	for _, name := range []string{"list_targets", "list_releases", "check_config", "deploy", "rollback", "control_service", "request_status"} {
		if !strings.Contains(tools, `"name":"`+name+`"`) {
			t.Fatal(tools)
		}
	}
	call := func(name, args string) string {
		return rpc(p.token, addr, "", "tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args), 200)
	}
	if data := call("list_targets", "{}"); !strings.Contains(data, "staging") || !strings.Contains(data, "sample") {
		t.Fatal(data)
	}
	args := fmt.Sprintf(`{"project_id":%d,"host_id":%d}`, target.ProjectID, target.HostID)
	if data := call("check_config", args); !strings.Contains(data, "static") {
		t.Fatal(data)
	}
	if data := call("list_releases", args); !strings.Contains(data, "releases") {
		t.Fatal(data)
	}
	if data := call("check_config", `{"project_id":1,"host_id":99}`); !strings.Contains(data, "Access denied") {
		t.Fatal(data)
	}
	write := strings.TrimSuffix(args, "}") + `,"request_id":"test-001"}`
	if data := call("deploy", write); !strings.Contains(data, "Access denied") {
		t.Fatal(data)
	}
	if data := call("deploy", strings.TrimSuffix(write, "}")+`,"command":"echo hello"}`); !strings.Contains(data, "error") && !strings.Contains(data, "isError") {
		t.Fatal(data)
	}
	if err := p.store.SaveMCPGrant(t.Context(), localstate.MCPGrant{ProjectID: target.ProjectID, HostID: target.HostID, Digest: v.digest, Permissions: mcpRollback}); err != nil {
		t.Fatal(err)
	}
	if data := call("list_targets", "{}"); strings.Contains(data, "staging") {
		t.Fatal(data)
	}
	rollback := strings.TrimSuffix(write, "}") + `,"task_id":999,"component":"static"}`
	if data := call("rollback", strings.TrimSuffix(rollback, "}")+`,"command":"echo ignored"}`); !strings.Contains(data, "error") && !strings.Contains(data, "isError") {
		t.Fatal("extra field accepted", data)
	}
	if data := call("rollback", rollback); !strings.Contains(data, "running") {
		t.Fatal(data)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		data := call("request_status", write)
		if strings.Contains(data, "invalid-release") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(data)
		}
	}
	if data := call("rollback", rollback); !strings.Contains(data, "invalid-release") {
		t.Fatal(data)
	}
	if data := call("rollback", strings.Replace(rollback, "999", "998", 1)); !strings.Contains(data, "Access denied") {
		t.Fatal(data)
	}
	p.onMain(func() { p.app.mcp.server.Set(nil) })
	rpc(p.token, addr, "", "tools/list", "{}", 403)
}

func TestMCPRejectsFailedComposeWithMaterials(t *testing.T) {
	ctx := t.Context()
	p, target, v := newMCPFixture(t, mcpRollback)
	v.manifest.Builds = []projectconfig.Build{{Service: "web", Image: "test/web", Dockerfile: "Dockerfile", Platform: "auto"}}
	task, err := p.store.CreateReleaseTask(ctx, localstate.ReleaseTask{ProjectID: target.ProjectID, HostID: target.HostID, Project: "local", Host: "test", Phase: "connecting", Archive: "fixture.tar", Result: "running", Images: []string{"test/web:qa"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.store.BeginReleaseUpload(ctx, &task, localstate.Host{ID: target.HostID}, "test", "/release/qa", "fixture"); err != nil {
		t.Fatal(err)
	}
	if err = p.store.SaveReleaseMaterials(ctx, task.ID, localstate.ReleaseMaterials{ArchiveDigest: "fixture"}); err != nil {
		t.Fatal(err)
	}
	task.Phase, task.Result = "health-check", "failed"
	if err = p.store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	tasks, err := p.store.ReadReleaseDetails(ctx, task.ID)
	if err != nil || len(tasks) != 1 || !tasks[0].HasMaterials {
		t.Fatal(err)
	}
	if composeRollbackEligible(tasks[0]) {
		t.Fatal("unexpected UI eligibility")
	}
	result := p.rollback(ctx, v, task.ID, "compose", "rollback-fixture")
	if result != "invalid-release" {
		t.Errorf("failed version reached executeRollback: result=%s, rollback preparation reported %q", result, p.app.release.rollbackMessage.Get())
	}
}

func TestMCPStatusAfterVerification(t *testing.T) {
	ctx := t.Context()
	p, tgt, _ := newMCPFixture(t, mcpRead|mcpDeploy)
	req := localstate.MCPRequest{ID: "review-case", ProjectID: tgt.ProjectID, HostID: tgt.HostID, Operation: "deploy", Arguments: "0/"}
	if err := p.store.BeginMCPRequest(ctx, req); err != nil {
		t.Fatal(err)
	}
	task, err := p.store.CreateReleaseTask(ctx, localstate.ReleaseTask{MCPRequestID: req.ID, ProjectID: tgt.ProjectID, HostID: tgt.HostID, Phase: "verifying", Result: "unknown"})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.store.FinishMCPRequest(ctx, req.ID, "failed"); err != nil {
		t.Fatal(err)
	}
	before, err := p.requestStatus(ctx, mcpWrite{tgt, req.ID})
	if err != nil || before["result"] != "unknown" || before["task_id"] != task.ID {
		t.Fatalf("before verification: %v %v", before, err)
	}
	if err = p.store.ResolveReleaseTask(ctx, &task, "verified", "healthy"); err != nil {
		t.Fatal(err)
	}
	status, err := p.requestStatus(ctx, mcpWrite{tgt, req.ID})
	if err != nil {
		t.Fatal(err)
	}
	history, err := p.history(ctx, tgt)
	if err != nil {
		t.Fatal(err)
	}
	if status["result"] != "healthy" || status["task_id"] != task.ID {
		t.Errorf("status=%v history=%v", status, history)
	}
	retry, err := p.submit(ctx, mcpWrite{tgt, req.ID}, "deploy", 0, "")
	if err != nil || retry["result"] != "healthy" || retry["task_id"] != task.ID {
		t.Errorf("retry=%v err=%v", retry, err)
	}
}

func TestMCPChecksLocalReleaseInputs(t *testing.T) {
	for _, tc := range []struct{ tag, environment, problem string }{
		{"invalid tag", "", "tag"},
		{"{git-sha}", "", "tag"},
		{"{timestamp}", "PORT=MISSING", "environment"},
		{"{timestamp}", "PORT=KEY", ""},
	} {
		t.Run(tc.tag+tc.environment, func(t *testing.T) {
			ctx := t.Context()
			p, target, v := newMCPFixture(t, 0)
			c := sampleComponent("node")
			c.Environment = tc.environment
			v.manifest.Components = []projectconfig.Component{c}
			v.manifest.Tag = tc.tag
			if _, err := projectconfig.Save(v.project.Directory, v.source, v.manifest); err != nil {
				t.Fatal(err)
			}
			latest, err := readMCPSnapshot(ctx, p.store, target)
			if err != nil {
				t.Fatal(err)
			}
			if err = p.store.SaveMCPGrant(ctx, localstate.MCPGrant{ProjectID: target.ProjectID, HostID: target.HostID, Digest: latest.digest, Permissions: mcpRead}); err != nil {
				t.Fatal(err)
			}
			result, err := p.checkConfig(ctx, target)
			if err != nil || result["valid"] != (tc.problem == "") || tc.problem != "" && result["problem"] != tc.problem {
				t.Errorf("configuration: %v, err: %v", result, err)
			}
			if strings.Contains(fmt.Sprint(result), "private-") {
				t.Fatal("configuration returned private data")
			}
		})
	}
}

func TestMCPUnreadableConfigurationTemporarilyBlocksAccess(t *testing.T) {
	ctx := t.Context()
	p, target, v := newMCPFixture(t, mcpRead)
	config := filepath.Join(v.project.Directory, projectconfig.Filename)
	if err := os.Rename(config, config+".tmp"); err != nil {
		t.Fatal(err)
	}
	rows, err := readMCPRows(ctx, p.store)
	if err != nil || len(rows) != 1 || rows[0].snapshot.digest != "" {
		t.Fatal("expected unavailable configuration", err)
	}
	list, err := p.listTargets(ctx, struct{}{})
	if err != nil || len(list["targets"].([]mcpOutput)) != 0 {
		t.Fatal("unreadable target still listed", err)
	}
	if _, err := p.checkConfig(ctx, target); !errors.Is(err, errMCPUnavailable) {
		t.Fatal("expected retryable configuration error", err)
	}
	if err := os.Rename(config+".tmp", config); err != nil {
		t.Fatal(err)
	}
	if _, err := authorizeMCP(ctx, p.store, target, mcpRead); err != nil {
		t.Errorf("unchanged project lost grant: %v", err)
	}
}

func TestMCPConfigurationLock(t *testing.T) {
	for _, change := range []string{"manifest", "variables", "fingerprint", "cleared-fingerprint", "binding", "dockerfile", "compose"} {
		t.Run(change, func(t *testing.T) {
			p, target, v := newMCPFixture(t, mcpDeploy)
			ctx := t.Context()
			write := func(file, data string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(v.project.Directory, file), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if change == "dockerfile" || change == "compose" {
				m := v.manifest
				m.Builds = []projectconfig.Build{{Service: "api", Image: "demo/api", Dockerfile: "Dockerfile", Platform: "auto"}}
				m.Deploy.Compose.Files = []string{"compose.yaml"}
				write("Dockerfile", "FROM scratch")
				if _, err := projectconfig.Save(v.project.Directory, v.source, m); err != nil {
					t.Fatal(err)
				}
				var err error
				v, err = readMCPSnapshot(ctx, p.store, target)
				if err != nil {
					t.Fatal(err)
				}
				if err = p.store.SaveMCPGrant(ctx, localstate.MCPGrant{ProjectID: target.ProjectID, HostID: target.HostID, Digest: v.digest, Permissions: mcpDeploy}); err != nil {
					t.Fatal(err)
				}
			}
			write("main.go", "package main")
			if _, err := authorizeMCP(ctx, p.store, target, mcpDeploy); err != nil {
				t.Fatal("normal code changes must be allowed", err)
			}
			switch change {
			case "manifest":
				write(projectconfig.Filename, strings.Replace(string(v.source), "private-build-command", "changed", 1))
			case "variables":
				if err := p.store.SaveEnvironmentVariable(ctx, target.ProjectID, localstate.EnvironmentVariable{Name: "NEW", Value: "changed"}); err != nil {
					t.Fatal(err)
				}
			case "cleared-fingerprint":
				if err := p.store.SetHostFingerprint(ctx, target.HostID, v.host.Fingerprint, ""); err != nil {
					t.Fatal(err)
				}
			case "fingerprint":
				h := v.host
				h.Fingerprint = "another"
				if err := p.store.UpdateHost(ctx, v.host, h); err != nil {
					t.Fatal(err)
				}
			case "binding":
				if err := p.store.SaveProjectTargets(ctx, target.ProjectID, nil); err != nil {
					t.Fatal(err)
				}
				if err := p.store.SaveProjectTargets(ctx, target.ProjectID, []int64{target.HostID}); err != nil {
					t.Fatal(err)
				}
			case "dockerfile":
				write("Dockerfile", "FROM alpine")
			case "compose":
				write("compose.yaml", "services:\n  api:\n    image: demo/api\n    restart: always\n")
			}
			if _, err := authorizeMCP(ctx, p.store, target, mcpDeploy); err == nil {
				t.Fatal("stale authorization accepted")
			}
			if change == "cleared-fingerprint" {
				if err := p.store.SetHostFingerprint(ctx, target.HostID, "", v.host.Fingerprint); err != nil {
					t.Fatal(err)
				}
				if _, err := authorizeMCP(ctx, p.store, target, mcpDeploy); err == nil {
					t.Fatal("restoring a cleared host fingerprint must not reactivate the grant")
				}
			}
			if change == "manifest" {
				write(projectconfig.Filename, string(v.source))
				if _, err := authorizeMCP(ctx, p.store, target, mcpDeploy); err == nil {
					t.Fatal("reverting a file must not reactivate a superseded grant")
				}
			}
		})
	}
}

func TestMCPStopsBeforeDockerBuildIfApprovalChanges(t *testing.T) {
	review := releaseReview{mcpCheck: func(context.Context) bool { return false }}
	if _, err := review.imageBuildCommand(nil, 0)(t.Context(), t.TempDir(), "buildx", "build"); !errors.Is(err, errMCPChanged) {
		t.Fatal(err)
	}
}

func TestMCPWriteGuards(t *testing.T) {
	p, target, v := newMCPFixture(t, mcpService|mcpDeploy)
	ctx := t.Context()
	input := mcpWrite{target, "example-001"}
	if _, err := p.submit(ctx, input, "restart", 0, "static"); !errors.Is(err, errMCPDenied) {
		t.Fatal(err)
	}
	if _, err := p.submit(ctx, input, "start", 0, "sshd"); !errors.Is(err, errMCPDenied) {
		t.Fatal(err)
	}
	p.app.release.busy.Set(true)
	if _, err := p.submit(ctx, input, "deploy", 0, ""); !errors.Is(err, errMCPBusy) {
		t.Fatal(err)
	}
	p.app.release.busy.Set(false)
	aborted, cancel := context.WithCancel(ctx)
	cancel()
	if p.allowed(aborted, true) == nil {
		t.Fatal("cancelled request admitted")
	}
	if err := p.store.SetMCPTokenRef(ctx, "mcp-fixture"); err != nil {
		t.Fatal(err)
	}
	backup, err := p.store.BackupSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(backup)
	if strings.Contains(string(data), "mcp-fixture") || strings.Contains(string(data), v.digest) {
		t.Fatal("backup contains authorization")
	}
	if err = p.store.RestoreBackup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if ref, err := p.store.MCPTokenRef(ctx); err != nil || ref != "" {
		t.Fatal("connection survived restore")
	}
	if grants, err := p.store.MCPGrants(ctx); err != nil || len(grants) != 0 {
		t.Fatal("permissions survived restore")
	}
}

func TestMCPPermissionLayout(t *testing.T) {
	for _, width := range []int{390, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p, _, _ := newMCPFixture(t, 0)
			a := p.app
			rows, err := readMCPRows(t.Context(), p.store)
			if err != nil || len(rows) != 1 {
				t.Fatal(err)
			}
			var saved int64
			a.compact.Set(width < 768)
			tester := ui.NewTester(func() {
				ui.Column().Children(func() {
					a.confirmationDialog()
					a.mcpPermissionRow(rows[0], func() bool { return false }, func(bits int64) { saved = bits })
				})
			}, float32(width), 850)
			defer tester.Close()
			for _, label := range []string{"查询", "发布", "服务控制", "保存授权"} {
				r, ok := tester.Find(label)
				if !ok || r.X < 0 || r.X+r.W > float32(width)+1 {
					t.Fatal(label, r, tester.Texts())
				}
			}
			if err := tester.Click("发布"); err != nil {
				t.Fatal(err)
			}
			if err := tester.Click("保存授权"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if !tester.HasText("确认 MCP 授权") || saved != 0 {
				t.Fatal(tester.Texts())
			}
			tester.Advance(time.Second)
			captureDesktopLayout(t, tester, fmt.Sprintf("mcp-confirm-%d.png", width))
			if err := tester.Click("确认授权"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if saved != mcpDeploy {
				t.Fatalf("unexpected permissions: %d", saved)
			}
			a.english.Set(true)
			tester.Frame()
			if !tester.HasText("Control services") {
				t.Fatal(tester.Texts())
			}
		})
	}
}

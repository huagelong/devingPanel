//go:build integration

package desktop

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

// 先配好唯一一对本地连接并关闭监听，再启动测试会话。没有对外提供 SSH 服务。
func staticFixtureSSH(t *testing.T, dir string) *ssh.Client {
	return fixtureSSH(t, dir, nil)
}

func fixtureSSH(t *testing.T, dir string, replies map[string]string) *ssh.Client {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	peer, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Close() })
	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	t.Cleanup(func() { server.Close() })
	if peer.LocalAddr().String() != server.RemoteAddr().String() {
		t.Fatal("unexpected local connection")
	}
	_ = server.SetDeadline(time.Now().Add(90 * time.Second))
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(key)
	serveFixtureSSH(t, server, cfg, dir, replies)
	conn, chans, reqs, err := ssh.NewClientConn(peer, "127.0.0.1:22", &ssh.ClientConfig{User: "qa", HostKeyCallback: ssh.FixedHostKey(key.PublicKey())})
	if err != nil {
		t.Fatal(err)
	}
	client := ssh.NewClient(conn, chans, reqs)
	t.Cleanup(func() { client.Close() })
	return client
}

func serveFixtureSSH(t *testing.T, server net.Conn, cfg *ssh.ServerConfig, dir string, replies map[string]string) {
	shell := "/bin/bash"
	prefix := ""
	posix := ""
	if runtime.GOOS == "windows" {
		shell = filepath.Join(os.Getenv("ProgramFiles"), "Git", "usr", "bin", "bash.exe")
		prefix = filepath.ToSlash(filepath.Dir(filepath.Dir(dir))) + "/"
		posix = "/tmp/"
	}
	go func() {
		conn, chans, reqs, err := ssh.NewServerConn(server, cfg)
		if err != nil {
			return
		}
		defer conn.Close()
		go ssh.DiscardRequests(reqs)
		for next := range chans {
			ch, requests, err := next.Accept()
			if err != nil {
				return
			}
			go func() {
				defer ch.Close()
				for request := range requests {
					var req struct{ Value string }
					if ssh.Unmarshal(request.Payload, &req) != nil {
						request.Reply(false, nil)
						continue
					}
					if request.Type == "subsystem" && req.Value == "sftp" {
						request.Reply(true, nil)
						s, err := sftp.NewServer(ch)
						if err == nil {
							defer s.Close()
							_ = s.Serve()
						}
						return
					}
					// 只返回固定的 Docker 查询响应，绝不调用本机 Docker。
					if out, ok := replies[req.Value]; request.Type == "exec" && ok {
						request.Reply(true, nil)
						_, _ = ch.Write([]byte(out))
						ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{0}))
						return
					}
					if request.Type == "exec" && strings.HasPrefix(req.Value, "'curl' ") && strings.Contains(req.Value, "127.0.0.1:1/unreachable") {
						request.Reply(true, nil)
						ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{7}))
						return
					}
					// 服务控制用例仅允许固定的测试单元，绝不执行系统的 systemctl。
					if request.Type == "exec" && strings.HasSuffix(req.Value, "qa-mcp.service'") {
						switch {
						case strings.HasPrefix(req.Value, "'cat' "):
							req.Value = remoteShellCommand([]string{"cat", dir + "/qa-mcp.service"})
						case strings.HasPrefix(req.Value, "'env' 'LC_ALL=C' 'systemctl' ") && strings.HasSuffix(req.Value, "'restart' 'qa-mcp.service'"):
							req.Value = remoteShellCommand([]string{"touch", dir + "/restart-observed"})
						case strings.Contains(req.Value, "FragmentPath"):
							req.Value = strings.ReplaceAll(req.Value, "/etc/systemd/system/", dir+"/")
						}
					}
					if request.Type != "exec" || !strings.Contains(req.Value, dir) {
						request.Reply(false, nil)
						continue
					}
					request.Reply(true, nil)
					// 测试只对临时目录中的服务文件操作。用 shell 函数记录 systemctl 调用。
					command := req.Value
					if strings.Contains(command, "systemctl") {
						command = strings.ReplaceAll(command, "/etc/systemd/system", "$QA_ROOT")
						command = strings.ReplaceAll(command, "/run/systemd/system", "$QA_ROOT")
						command = strings.ReplaceAll(command, "/proc/$pid/cwd", "$QA_ROOT/site/current/app")
						command = strings.ReplaceAll(command, "systemctl", "qa_service")
						if strings.Contains(command, "'-ec' '") {
							command = strings.Replace(command, "'-ec' '", "'-ec' '"+fixtureService, 1)
						} else {
							command = strings.Replace(command, "'-c' '", "'-c' '"+fixtureService, 1)
						}
						command = "export QA_ROOT=" + remoteShellCommand([]string{dir}) + "; " + command
					}
					if prefix != "" {
						command = strings.ReplaceAll(command, prefix, posix)
					}
					cmd := exec.Command(shell, "--noprofile", "--norc", "-c", "export PATH=/usr/bin:/bin; "+command)
					configureBackgroundCommand(cmd)
					cmd.Env = append(os.Environ(), "MSYS=winsymlinks:nativestrict")
					var stderr bytes.Buffer
					cmd.Stderr = &stderr
					out, err := cmd.Output()
					if posix != "" {
						out = bytes.ReplaceAll(out, []byte(posix), []byte(prefix))
					}

					ch.Write(out)
					status := uint32(0)
					if err != nil {
						status = 1
						var exitErr *exec.ExitError
						if errors.As(err, &exitErr) && exitErr.ExitCode() > 0 {
							status = uint32(exitErr.ExitCode())
						}
						t.Logf("fixture command returned %v: %s", err, stderr.String())
						fmt.Fprint(ch.Stderr(), stderr.String())
					}
					ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{status}))
					return
				}
			}()
		}
	}()
}

func TestStaticSSHDeploymentAndRollback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("TMP", filepath.Join(os.Getenv("LOCALAPPDATA"), "Temp"))
	}
	dir, src := t.TempDir(), t.TempDir()
	remote := filepath.ToSlash(dir)
	if runtime.GOOS == "windows" {
		remote = "/" + remote
	}
	client := staticFixtureSSH(t, remote)
	files, err := sftp.NewClient(client)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	c := sampleComponent("static")
	c.Directory = remote + "/site"
	if err := os.Mkdir(filepath.Join(src, "dist"), 0755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	m := projectconfig.Manifest{Components: []projectconfig.Component{c}}
	var old string
	first := plannedVersions(m)[0]
	for i := 1; i <= 3; i++ {
		if err := os.WriteFile(filepath.Join(src, "dist", "index.html"), []byte(fmt.Sprint(i)), 0644); err != nil {
			t.Fatal(err)
		}
		b, err := packApplication(t.Context(), root, c, "portable")
		if err != nil {
			t.Fatal(err)
		}
		defer os.Remove(b.file)
		v := plannedVersions(m)[0]
		if i == 3 {
			b.digest = strings.Repeat("0", 64)
		}
		err = uploadComponent(client, files, c, b, &v, nil, func(int) {})
		if i == 3 {
			if err == nil {
				t.Fatal("accepted wrong checksum")
			}
			if current, err := currentVersion(client, c.Directory); err != nil || current != old {
				t.Fatal("corrupt upload changed live version", current, err)
			}
			break
		}
		if err != nil {
			t.Fatalf("upload %d: %v", i, err)
		}
		if err := switchComponent(client, v, old); err != nil {
			t.Fatal("switch", err)
		}
		if err := checkApplication(client, v); err != nil {
			t.Fatal("verify", err)
		}
		if i == 1 {
			first = v
		}
		old = v.Version
	}
	if err := switchComponent(client, first, old); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "site", "current", "app", "index.html"))
	if err != nil || string(data) != "1" {
		t.Fatal("rollback mismatch", string(data), err)
	}
	if err := os.WriteFile(filepath.Join(dir, "site", "current", "app", "index.html"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if componentIntact(client, first) {
		t.Fatal("modified data accepted")
	}
	if err := switchComponent(client, first, first.Version); !errors.Is(err, errComponentChanged) {
		t.Fatalf("expected errComponentChanged on tampered release, got %v", err)
	}
}

const fixtureService = `
id() { if test "${2-}" = nobody; then echo 1000; else echo 0; fi; }
stat() { case "$2" in %u) echo 0;; %a) echo 755;; *) command stat "$@";; esac; }
qa_service() {
 echo "$*" >> "$QA_ROOT/service.log"
 case "$1" in
   show) case "$4" in FragmentPath) echo "$QA_ROOT/$5";; esac; case "$3" in LoadState) echo not-found;; MainPID) echo 123;; esac;;
   is-enabled) test -e "$QA_ROOT/enabled";;
   enable) touch "$QA_ROOT/enabled";;
   restart|is-active|daemon-reload) return 0;;
   *) return 1;;
 esac
}
`

// 使用模拟的服务管理器运行真实的切换脚本，验证首次安装、再次重启以及同名文件保护。
func TestServiceActivationOverSSH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("TMP", filepath.Join(os.Getenv("LOCALAPPDATA"), "Temp"))
	}
	dir := t.TempDir()
	remote := filepath.ToSlash(dir)
	if runtime.GOOS == "windows" {
		remote = "/" + remote
	}
	client := staticFixtureSSH(t, remote)
	c := sampleComponent("go")
	c.Directory = remote + "/site"
	c.Unit = "qa-api"
	m := projectconfig.Manifest{Components: []projectconfig.Component{c}}
	old := ""
	for i := range 3 {
		v := plannedVersions(m)[0]
		root := filepath.Join(dir, "site", "releases", v.Version)
		if err := os.MkdirAll(filepath.Join(root, "app"), 0755); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string]string{"unit": systemdUnit(c), "owner": componentOwner(c), "env": "MODE=qa"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		var err error
		v.FilesDigest, err = componentDigest(client, v)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			if err := os.WriteFile(filepath.Join(dir, c.Unit+".service"), []byte("foreign"), 0600); err != nil {
				t.Fatal(err)
			}
			if switchComponent(client, v, old) == nil {
				t.Fatal("replaced unrecognized service file")
			}
			if got, err := currentVersion(client, c.Directory); err != nil || got != old {
				t.Fatal("active version changed", got, err)
			}
			break
		}
		if err := switchComponent(client, v, old); err != nil {
			t.Fatal("activate", i, err)
		}
		if err := checkApplication(client, v); err != nil {
			t.Fatal("check", i, err)
		}
		old = v.Version
	}
	data, err := os.ReadFile(filepath.Join(dir, "service.log"))
	log := string(data)
	if err != nil || strings.Count(log, "daemon-reload") != 1 || strings.Count(log, "enable qa-api.service") != 1 || strings.Count(log, "restart qa-api.service") != 2 {
		t.Fatal(log, err)
	}
}

func TestInterruptedComposeRecoveryRequiresMatchingEvidence(t *testing.T) {
	for _, tc := range []struct{ directory, docker, health, result, state string }{
		{"/old", "qa", "healthy", "failed", "restored"},
		{"/unknown", "qa", "healthy", "unknown", "restore-failed"},
		{"/old", "other", "healthy", "unknown", "restore-failed"},
		{"/new", "qa", "healthy", "failed", "healthy"},
		{"/new", "qa", "none", "failed", "failed"},
	} {
		t.Run(tc.directory+"-"+tc.docker+"-"+tc.health, func(t *testing.T) {
			ctx := t.Context()
			store, err := localstate.Open(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			host := localstate.Host{ID: 7}
			host.Fingerprint = "qa-host"
			save := func(dir, result string) localstate.ReleaseTask {
				task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{ProjectID: 3, HostID: host.ID, ComponentHostKey: host.Fingerprint, Phase: "deploying", Result: result})
				if err != nil {
					t.Fatal(err)
				}
				if err := store.SetReleaseRemote(ctx, task.ID, host, "shop", dir); err != nil {
					t.Fatal(err)
				}
				if err := store.SaveReleaseEvidence(ctx, task.ID, "qa", map[string]string{"api": "image"}); err != nil {
					t.Fatal(err)
				}
				if err := store.SaveReleaseMaterials(ctx, task.ID, localstate.ReleaseMaterials{ArchiveDigest: "qa"}); err != nil {
					t.Fatal(err)
				}
				return task
			}
			save("/old", "healthy")
			task := save("/new", "unknown")
			task.Components = []localstate.ComponentVersion{{Name: "compose", Kind: "compose", State: "restore-failed"}, {Name: "site", Kind: "static", State: "staged"}}
			if err := store.SaveComponents(ctx, task); err != nil {
				t.Fatal(err)
			}
			replies := map[string]string{
				remoteShellCommand([]string{"docker", "info", "--format", "{{.ID}}"}):                                    tc.docker,
				remoteShellCommand([]string{"docker", "ps", "-aq", "--filter", "label=com.docker.compose.project=shop"}): "container",
				remoteShellCommand([]string{"docker", "container", "inspect", "--", "container"}):                        fmt.Sprintf(`[{"Image":"image","Config":{"Labels":{"com.docker.compose.project":"shop","com.docker.compose.service":"api","com.docker.compose.project.working_dir":%q}},"State":{"Status":"running","Health":{"Status":"healthy"}}}]`, tc.directory),
			}
			if tc.health == "none" {
				inspect := remoteShellCommand([]string{"docker", "container", "inspect", "--", "container"})
				replies[inspect] = strings.Replace(replies[inspect], `,"Health":{"Status":"healthy"}`, "", 1)
			}
			client := fixtureSSH(t, t.TempDir(), replies)
			if got := verifyConnectedApplications(ctx, client, store, &task); got != tc.result {
				t.Fatalf("verification returned %s, want %s", got, tc.result)
			}
			rows, err := store.ReadReleaseDetails(ctx, task.ID)
			if err != nil || len(rows) != 1 || rows[0].Result != tc.result || rows[0].Components[0].State != tc.state {
				t.Fatal(rows, err)
			}
		})
	}
}

func TestCleanupRequiresValidActiveComponent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("TMP", filepath.Join(os.Getenv("LOCALAPPDATA"), "Temp"))
	}
	dir := t.TempDir()
	remote := filepath.ToSlash(dir)
	if runtime.GOOS == "windows" {
		remote = "/" + remote
	}
	client := staticFixtureSSH(t, remote)
	c := sampleComponent("static")
	c.Directory = remote + "/site"
	v := plannedVersions(projectconfig.Manifest{Components: []projectconfig.Component{c}})[0]
	v.State = "healthy"
	history := filepath.Join(dir, "site", "releases", v.Version)
	if err := os.MkdirAll(filepath.Join(history, "app"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(history, "owner"), []byte(componentOwner(c)), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	v.FilesDigest, err = componentDigest(client, v)
	if err != nil {
		t.Fatal(err)
	}
	item := localstate.RetentionVersion{Component: &v}
	check := func(label string, expected cleanupOutcome) {
		t.Helper()
		if got := cleanupConnectedApplication(t.Context(), nil, client, item, false); got != expected {
			t.Errorf("%s: got %v, want %v", label, got, expected)
		}
	}
	const activeID = "activeversionfortest12345"
	active := filepath.Join(dir, "site", "releases", activeID)
	if _, err := remoteCommand(client, "ln", "-s", c.Directory+"/releases/"+activeID, c.Directory+"/current"); err != nil {
		t.Fatal(err)
	}
	check("missing active directory", cleanupSkipped)
	if err := os.MkdirAll(filepath.Join(active, "app"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(active, "owner"), []byte("another service"), 0600); err != nil {
		t.Fatal(err)
	}
	check("different service", cleanupSkipped)
	if err := os.WriteFile(filepath.Join(active, "owner"), []byte(componentOwner(c)), 0600); err != nil {
		t.Fatal(err)
	}
	check("eligible old version", cleanupComplete)
	if err := os.WriteFile(filepath.Join(history, "manual-change"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	check("manually modified", cleanupSkipped)
}

// 让 SQLite 以未完成的回滚记录重启，分别检查链接切换前后的实际目录。
func TestInterruptedComponentRollbackChecksActiveVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("TMP", filepath.Join(os.Getenv("LOCALAPPDATA"), "Temp"))
	}
	ctx := t.Context()
	dir, dbDir := t.TempDir(), t.TempDir()
	remote := filepath.ToSlash(dir)
	if runtime.GOOS == "windows" {
		remote = "/" + remote
	}
	client := staticFixtureSSH(t, remote)
	c := sampleComponent("static")
	c.Directory = remote + "/site"
	store, err := localstate.Open(ctx, dbDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if store != nil {
			store.Close()
		}
	}()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	save := func(version string) (localstate.ReleaseTask, localstate.ComponentVersion) {
		t.Helper()
		v := plannedVersions(projectconfig.Manifest{Components: []projectconfig.Component{c}})[0]
		root := filepath.Join(dir, "site", "releases", v.Version)
		must(os.MkdirAll(filepath.Join(root, "app"), 0755))
		must(os.WriteFile(filepath.Join(root, "owner"), []byte(componentOwner(c)), 0600))
		must(os.WriteFile(filepath.Join(root, "app", "index.html"), []byte(version), 0644))
		digest, err := componentDigest(client, v)
		must(err)
		v.FilesDigest, v.State = digest, "healthy"
		task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{ProjectID: 2, HostID: 7, Tag: version, Result: "running", Phase: "deploying", ComponentHostKey: "qa", Components: []localstate.ComponentVersion{v}})
		must(err)
		must(store.SaveComponents(ctx, task))
		task.Result = "healthy"
		must(store.UpdateReleaseTask(ctx, &task))
		return task, v
	}
	source, target := save("v1")
	_, active := save("v2")
	must(switchComponent(client, active, ""))
	for _, tc := range []struct {
		switched      bool
		want, content string
	}{{false, "failed", "v2"}, {true, "healthy", "v1"}} {
		target.State = "activating"
		task, err := store.CreateRollbackTask(ctx, localstate.ReleaseTask{ProjectID: 2, RollbackOf: source.ID, Phase: "rollback", Result: "running", Components: []localstate.ComponentVersion{target}},
			localstate.ReleaseEvidence{HostID: 7, Fingerprint: "qa", Directory: versionPath(target)})
		must(err)
		if tc.switched {
			must(switchComponent(client, target, active.Version))
		}
		must(store.Close())
		store, err = localstate.Open(ctx, dbDir)
		must(err)
		rows, err := store.LoadReleaseTasks(ctx)
		must(err)
		if len(rows) == 0 || rows[0].ID != task.ID || rows[0].Result != "unknown" || len(rows[0].Components) != 1 {
			t.Fatal("missing interrupted rollback", rows)
		}
		if got := verifyConnectedApplications(ctx, client, store, &rows[0]); got != tc.want {
			t.Fatalf("switched=%t: got %s, want %s", tc.switched, got, tc.want)
		}
		data, err := os.ReadFile(filepath.Join(dir, "site", "current", "app", "index.html"))
		must(err)
		if string(data) != tc.content {
			t.Fatal("verification changed active site", string(data))
		}
		if pending, err := store.PendingDeployment(ctx, 2, 7); err != nil || pending {
			t.Fatal("resolved rollback still blocks deployment", err)
		}
	}
	// 当旧版本健康检查失败且未发生切换时，核实应判定为 failed 以解除主机锁定。
	badActive := active
	badActive.Health = "http://127.0.0.1:1/unreachable"
	badTask, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{ProjectID: 2, HostID: 7, Tag: "bad-active", Result: "running", Phase: "deploying", ComponentHostKey: "qa", Components: []localstate.ComponentVersion{badActive}})
	must(err)
	must(store.SaveComponents(ctx, badTask))
	badTask.Result = "healthy"
	must(store.UpdateReleaseTask(ctx, &badTask))
	must(switchComponent(client, active, target.Version))
	nextVer := plannedVersions(projectconfig.Manifest{Components: []projectconfig.Component{c}})[0]
	nextVer.State = "activating"
	stuckRollback, err := store.CreateRollbackTask(ctx, localstate.ReleaseTask{ProjectID: 2, RollbackOf: source.ID, Phase: "rollback", Result: "running", Components: []localstate.ComponentVersion{nextVer}},
		localstate.ReleaseEvidence{HostID: 7, Fingerprint: "qa", Directory: versionPath(nextVer)})
	must(err)
	must(store.Close())
	store, err = localstate.Open(ctx, dbDir)
	must(err)
	rows, err := store.LoadReleaseTasks(ctx)
	must(err)
	if len(rows) == 0 || rows[0].ID != stuckRollback.ID || rows[0].Result != "unknown" {
		t.Fatal("missing stuck rollback", rows)
	}
	if got := verifyConnectedApplications(ctx, client, store, &rows[0]); got != "failed" {
		t.Fatalf("expected failed when old version is unhealthy and unswitched, got %s", got)
	}
	if pending, err := store.PendingDeployment(ctx, 2, 7); err != nil || pending {
		t.Fatalf("unhealthy old version still deadlocked host: pending=%v err=%v", pending, err)
	}
}

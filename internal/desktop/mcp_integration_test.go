//go:build integration && mcpdesktop

package desktop

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/crypto/ssh"
)

type mcpTransport struct{ token string }

func (tr mcpTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+tr.token)
	return http.DefaultTransport.RoundTrip(req)
}

// 真实的 MyGo 事件循环只在显式选择桌面集成测试时运行。
func TestMain(m *testing.M) {
	mygo.App.SetName("devingPanel-MCP-test")
	mygo.App.OnWindowAllClosed(func() {})
	result := make(chan int, 1)
	mygo.App.WhenReady(func() {
		go func() { result <- m.Run(); mygo.RunOnMain(mygo.App.Quit) }()
	})
	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
	os.Exit(<-result)
}

func TestMCPDesktopDeployment(t *testing.T) {
	ctx := t.Context()
	if runtime.GOOS == "windows" {
		t.Setenv("TMP", filepath.Join(os.Getenv("LOCALAPPDATA"), "Temp"))
	}
	root := t.TempDir()
	remote := filepath.ToSlash(root)
	if runtime.GOOS == "windows" {
		t.Chdir(root)
		remote = strings.TrimPrefix(remote, filepath.VolumeName(root))
	}
	p, target, v := newMCPFixture(t, 0)
	a := p.app
	var window *mygo.Window
	mygo.RunOnMain(func() {
		a.mcp.server.Set(nil)
		a.page.Set(settings)
		a.settingsSection.Set(settingsMCP)
		window = mygo.NewWindow(mygo.WindowOptions{Title: "MCP test", Width: 1200, Height: 850, Hidden: true, Content: ui.View(a.View)})
		a.window = window
		a.toggleMCP()
	})
	defer mygo.RunOnMain(func() { a.stopMCP(); window.Destroy() })
	wait := func(ready func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; {
			var done bool
			mygo.RunOnMain(func() { done = ready() })
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for desktop")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	wait(func() bool { return !a.mcp.changing.Get() })
	ref, err := a.store.MCPTokenRef(ctx)
	if err != nil || ref == "" {
		t.Fatal("missing stored token reference", err)
	}
	defer mygo.Secrets.Delete(ref)
	mygo.RunOnMain(func() { p = a.mcp.server.Get(); a.stopMCP() })
	if p == nil {
		t.Fatal("listener failed")
	}
	a.resumeMCP(ctx, a.store)
	var resumed *panelMCP
	mygo.RunOnMain(func() { resumed = a.mcp.server.Get() })
	if resumed == nil || resumed.token != p.token {
		t.Fatal("connection was not restored")
	}
	p = resumed

	// 监听随机回环端口，只接受这次测试生成的客户端公钥。
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, serverKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(serverKey)
	if err != nil {
		t.Fatal(err)
	}
	_, clientKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientSigner, err := ssh.NewSignerFromKey(clientKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(key.Marshal(), clientSigner.PublicKey().Marshal()) {
			return nil, errors.New("unexpected client")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	block, err := ssh.MarshalPrivateKey(clientKey, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	keyRef, err := saveHostKey(hostKey{Key: pem.EncodeToMemory(block)})
	if err != nil {
		t.Fatal(err)
	}
	defer removeHostCredential(keyRef)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
			serveFixtureSSH(t, conn, cfg, remote, map[string]string{remoteShellCommand([]string{"uname", "-sm"}): "Linux x86_64\n"})
		}
	}()
	h := v.host
	h.Fingerprint = ssh.FingerprintSHA256(signer.PublicKey())
	h.Auth = "key"
	h.CredentialRef = keyRef
	h.Port = listener.Addr().(*net.TCPAddr).Port
	if err = a.store.UpdateHost(ctx, v.host, h); err != nil {
		t.Fatal(err)
	}
	c := sampleComponent("static")
	c.Directory = remote + "/static"
	c.Command = "echo build"
	svc := sampleComponent("node")
	svc.Directory, svc.Unit, svc.Command, svc.Runtime = remote+"/site", "qa-mcp", c.Command, "/bin/bash"
	v.manifest.Components = []projectconfig.Component{c, svc}
	if _, err = projectconfig.Save(v.project.Directory, v.source, v.manifest); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(v.project.Directory, "dist"), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(v.project.Directory, "dist", svc.Entry), []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	v, err = readMCPSnapshot(ctx, a.store, target)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.store.SaveMCPGrant(ctx, localstate.MCPGrant{ProjectID: target.ProjectID, HostID: target.HostID, Digest: v.digest, Permissions: mcpRead | mcpDeploy | mcpRollback | mcpService}); err != nil {
		t.Fatal(err)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "desktop-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: mcpURL, HTTPClient: &http.Client{Transport: mcpTransport{p.token}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	run := func(op string, source int64, component, want string) int64 {
		t.Helper()
		in := mcpWrite{target, rand.Text()}
		var args any = in
		if op == "control_service" {
			args = mcpServiceInput{in, component, "restart"}
		}
		if op == "rollback" {
			args = mcpRollbackInput{in, source, component}
		}
		call := func(name string, args any) (string, int64) {
			t.Helper()
			out, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil || out.IsError {
				t.Fatalf("%s failed: %v %v", name, out, err)
			}
			data, _ := json.Marshal(out.StructuredContent)
			var state struct {
				Result string
				TaskID int64 `json:"task_id"`
			}
			if err := json.Unmarshal(data, &state); err != nil {
				t.Fatal(err)
			}
			return state.Result, state.TaskID
		}
		if result, _ := call(op, args); result != "running" {
			t.Fatal(result)
		}
		wait(func() bool { return !a.mcp.working.Get() })
		result, id := call("request_status", in)
		if result != want || op != "control_service" && id == 0 {
			t.Fatalf("%s: %s task %d, expected %s", op, result, id, want)
		}
		return id
	}
	var first int64
	for i := 1; i <= 2; i++ {
		if err = os.WriteFile(filepath.Join(v.project.Directory, "dist", "index.html"), []byte(fmt.Sprint(i)), 0644); err != nil {
			t.Fatal(err)
		}
		id := run("deploy", 0, "", "healthy")
		if i == 1 {
			first = id
		}
	}
	run("rollback", first, c.Name, "healthy")
	body, err := os.ReadFile(filepath.Join(root, "static", "current", "app", "index.html"))
	if err != nil || string(body) != "1" {
		t.Fatal("rollback did not restore first version", err)
	}
	tasks, err := a.store.MCPHistory(ctx, target.ProjectID, target.HostID)
	if err != nil || len(tasks) != 3 || tasks[0].RollbackOf != first {
		t.Fatal("incorrect release history", err)
	}
	run("control_service", 0, svc.Name, "completed")
	marker := filepath.Join(root, "restart-observed")
	if err = os.Remove(marker); err != nil {
		t.Fatal("restart was not observed", err)
	}
	if err = os.WriteFile(filepath.Join(root, "qa-mcp.service"), []byte("foreign"), 0644); err != nil {
		t.Fatal(err)
	}
	run("control_service", 0, svc.Name, "failed")
	if _, err = os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("restarted an unrecognized unit")
	}
	mygo.RunOnMain(func() { window.SetContentSize(390, 850); a.toggleMCP() })
	wait(func() bool { return !a.mcp.changing.Get() })
	if _, err := mygo.Secrets.Get(ref); !errors.Is(err, mygo.ErrSecretNotFound) {
		t.Fatal("credential survived shutdown")
	}
}

func TestMCPDesktopSettings(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p, target, v := newMCPFixture(t, 0)
			a := p.app
			var tester *ui.Tester
			mygo.RunOnMain(func() {
				a.page.Set(settings)
				a.settingsSection.Set(settingsMCP)
				tester = ui.NewTester(a.View, float32(width), 850)
			})
			defer mygo.RunOnMain(tester.Close)
			waitText := func(label string) {
				t.Helper()
				for deadline := time.Now().Add(5 * time.Second); ; {
					var found bool
					var labels []string
					mygo.RunOnMain(func() {
						tester.Advance(50 * time.Millisecond)
						bounds, ok := tester.Find(label)
						found = ok && bounds.X >= 0 && bounds.X+bounds.W <= float32(width)+1
						labels = tester.Texts()
					})
					if found {
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("missing or clipped %s: %v", label, labels)
					}
					time.Sleep(15 * time.Millisecond)
				}
			}
			click := func(label string) {
				t.Helper()
				waitText(label)
				var err error
				mygo.RunOnMain(func() { err = tester.Click(label) })
				if err != nil {
					t.Fatal(err)
				}
			}
			waitText("尚未授权")
			waitText("复制 Claude Code 配置")
			mygo.RunOnMain(func() {
				tester.Advance(time.Second)
				captureDesktopLayout(t, tester, fmt.Sprintf("mcp-settings-%d.png", width))
			})
			click("查询")
			click("保存授权")
			click("确认授权")
			waitText("已授权，配置一致")
			if _, err := authorizeMCP(t.Context(), p.store, target, mcpRead); err != nil {
				t.Fatal(err)
			}
			mygo.RunOnMain(func() {
				tester.Advance(5 * time.Second)
				a.settingsSection.Set(1)
				tester.Frame()
				a.settingsSection.Set(settingsMCP)
			})
			waitText("已授权，配置一致")
			if err := os.WriteFile(filepath.Join(v.project.Directory, projectconfig.Filename), append(v.source, '\n'), 0600); err != nil {
				t.Fatal(err)
			}
			click("回滚")
			click("保存授权")
			click("确认授权")
			waitText("授权未保存。请刷新并核对项目配置和主机。")
			mygo.RunOnMain(func() {
				tester.Advance(time.Second)
				captureDesktopLayout(t, tester, fmt.Sprintf("mcp-error-%d.png", width))
			})
			click("关闭提示")
			click("重新授权")
			click("确认授权")
			waitText("已授权，配置一致")
			if _, err := authorizeMCP(t.Context(), p.store, target, mcpRead); err != nil {
				t.Fatal(err)
			}
			mygo.RunOnMain(func() { tester.Advance(5 * time.Second) })
			click("撤销授权")
			waitText("尚未授权")
			if _, err := authorizeMCP(t.Context(), p.store, target, mcpRead); !errors.Is(err, errMCPDenied) {
				t.Fatal("revocation did not take effect", err)
			}
			mygo.RunOnMain(func() { a.english.Set(true); tester.Advance(5 * time.Second) })
			waitText("Copy Codex config")
			waitText("Save permissions")
			waitText("Control services")
			mygo.RunOnMain(func() { captureDesktopLayout(t, tester, fmt.Sprintf("mcp-english-%d.png", width)) })
		})
	}
}

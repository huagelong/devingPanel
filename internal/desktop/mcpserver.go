package desktop

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/huagelong/devingPanel/internal/localstate"
)

const mcpAddress = "127.0.0.1:19746"
const mcpURL = "http://" + mcpAddress + "/mcp"

type mcpState struct {
	server                    *ui.Signal[*panelMCP]
	working, changing, failed *ui.Signal[bool]
}

func newMCPState() mcpState {
	return mcpState{server: ui.NewSignal[*panelMCP](nil), working: ui.NewSignal(false), changing: ui.NewSignal(false), failed: ui.NewSignal(false)}
}

type panelMCP struct {
	app    *App
	store  *localstate.Store
	http   *http.Server
	token  string
	onMain func(func())
}

func (a *App) resumeMCP(ctx context.Context, store *localstate.Store) {
	defer mygo.RunOnMain(func() { a.mcp.changing.Set(false) })
	if err := store.InterruptMCPRequests(ctx); err != nil {
		mygo.RunOnMain(func() { a.mcp.failed.Set(true) })
		return
	}
	ref, err := store.MCPTokenRef(ctx)
	if err == nil && ref == "" {
		return
	}
	var token []byte
	if err == nil && strings.HasPrefix(ref, "mcp-") {
		token, err = mygo.Secrets.Get(ref)
	}
	defer clear(token)
	mygo.RunOnMain(func() {
		if a.ctx.Err() != nil || a.backupRestoring.Get() {
			return
		}
		if err != nil || len(token) < 26 || a.startMCP(string(token)) != nil {
			a.mcp.failed.Set(true)
		}
	})
}

func (a *App) startMCP(token string) error {
	if a.mcp.server.Get() != nil || len(token) < 26 {
		return errMCPDenied
	}
	listener, err := net.Listen("tcp4", mcpAddress)
	if err != nil {
		return err
	}
	p := &panelMCP{app: a, store: a.store, token: token, onMain: mygo.RunOnMain}
	p.http = &http.Server{Handler: p.handler(mcpAddress), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	a.mcp.server.Set(p)
	a.mcp.failed.Set(false)
	go func() {
		if err := p.http.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			mygo.RunOnMain(func() {
				if a.mcp.server.Get() == p {
					a.stopMCP()
					a.mcp.failed.Set(true)
				}
			})
		}
	}()
	return nil
}

func (a *App) stopMCP() {
	if p := a.mcp.server.Get(); p != nil {
		a.mcp.server.Set(nil)
		_ = p.http.Close()
	}
	a.mcp.failed.Set(false)
}

// 只在界面线程读取锁屏、恢复和任务状态。停用后的旧连接不能使用新授权。
func (p *panelMCP) allowed(ctx context.Context, reserve bool) error {
	issue := errMCPDenied
	p.onMain(func() {
		a := p.app
		if ctx.Err() != nil || a.ctx.Err() != nil || a.mcp.server.Get() != p || a.mcp.changing.Get() || a.screenLock.checking.Get() || a.screenLock.unavailable.Get() || a.screenLock.locked.Get() || a.backupRestoring.Get() {
			return
		}
		if reserve {
			if a.releaseSelectionLocked() || a.unsavedProject() || a.projects.busy.Get() || a.hosts.form.Get() != nil || a.confirmation.Get() != nil || a.settingsLocked() {
				issue = errMCPBusy
				return
			}
			a.mcp.working.Set(true)
			a.release.busy.Set(true)
		}
		issue = nil
	})
	return issue
}

func (p *panelMCP) handler(address string) http.Handler {
	version := mygo.App.Version()
	if version == "" {
		version = "dev"
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "devingPanel", Version: version}, nil)
	p.registerTools(server)
	next := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 64 << 10, PropagateRequestCancellation: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/mcp" || r.URL.RawQuery != "" || r.Host != address || len(r.Header.Values("Origin")) != 0 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+p.token)) != 1 {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if p.allowed(r.Context(), false) != nil {
			http.Error(w, "Panel locked or unavailable", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

package desktop

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) hostProxyFields(form *hostForm) {
	ui.Text(func() string { return a.t("连接方式", "Connection method") })
	ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
		ui.Button(func() string { return a.t("直接连接", "Direct") }).
			Disabled(func() bool { return form.busy.Get() || form.proxyKind.Get() == "" }).
			OnClick(func() { form.proxyPassword.Set(""); form.proxyKind.Set("") })
		ui.Button("SSH " + a.t("跳板", "jump hosts")).
			Disabled(func() bool { return form.busy.Get() || form.proxyKind.Get() == jumpMode }).
			OnClick(func() { form.proxyPassword.Set(""); form.proxyKind.Set(jumpMode) })
		ui.Button(func() string { return a.t("代理连接", "Proxy") }).
			Disabled(func() bool { return form.busy.Get() || isProxyMode(form.proxyKind.Get()) }).
			OnClick(func() { form.proxyKind.Set("http") })
	})
	ui.Show(func() bool { return form.proxyKind.Get() == jumpMode }, func() { a.hostJumpFields(form) })
	ui.Show(func() bool { return isProxyMode(form.proxyKind.Get()) }, func() {
		ui.Text(func() string { return a.t("代理类型", "Proxy type") })
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			for _, option := range [][2]string{{"http", "HTTP CONNECT"}, {"socks5", "SOCKS5"}} {
				ui.Button(option[1]).
					Disabled(func() bool { return form.busy.Get() || form.proxyKind.Get() == option[0] }).
					OnClick(func() { form.proxyKind.Set(option[0]) })
			}
		})
		a.hostField(form.proxyAddress, form.busy, "代理地址", "Proxy address", false)
		a.hostField(form.proxyPort, form.busy, "代理端口", "Proxy port", false)
		a.hostField(form.proxyUser, form.busy, "代理用户名", "Proxy username", false)
		a.hostField(form.proxyPassword, form.busy, "代理密码", "Proxy password", true)
		ui.Show(func() bool {
			host, ok := form.snapshot()
			return ok && host.ProxyCredentialRef != ""
		}, func() {
			ui.Text(func() string {
				return a.t("留空会保留已保存的代理密码。", "Leave blank to keep the saved proxy password.")
			}).Style(muted)
		})
	})
}

func isProxyMode(mode string) bool { return mode == "http" || mode == "socks5" }

func sameHostProxy(left, right localstate.Host) bool {
	return left.ProxyKind == right.ProxyKind && left.ProxyAddress == right.ProxyAddress &&
		left.ProxyPort == right.ProxyPort && left.ProxyUser == right.ProxyUser
}

func (f *hostForm) setProxySnapshot(host *localstate.Host) bool {
	mode := f.proxyKind.Get()
	if mode == jumpMode {
		host.JumpIDs = f.jumpIDs.Get()
		return true
	}
	host.ProxyKind = mode
	if host.ProxyKind == "" {
		return true
	}
	host.ProxyAddress = strings.ToLower(strings.TrimSpace(f.proxyAddress.Get()))
	port, err := strconv.Atoi(strings.TrimSpace(f.proxyPort.Get()))
	if err != nil || port < 1 || port > 65535 || !validHostAddress(host.ProxyAddress) {
		return false
	}
	host.ProxyPort = port
	host.ProxyUser = strings.TrimSpace(f.proxyUser.Get())
	if sameHostProxy(*host, f.record) {
		host.ProxyCredentialRef = f.record.ProxyCredentialRef
	}
	return true
}

func hostProxyRoute(host localstate.Host, draftPassword string) ([]hostcheck.Proxy, bool) {
	if host.ProxyKind == "" {
		return nil, true
	}
	if draftPassword == "" && host.ProxyCredentialRef != "" {
		secret, err := mygo.Secrets.Get(host.ProxyCredentialRef)
		defer clear(secret)
		if err != nil || len(secret) == 0 {
			return nil, false
		}
		draftPassword = string(secret)
	}
	return []hostcheck.Proxy{{
		Kind: host.ProxyKind, Address: net.JoinHostPort(host.ProxyAddress, strconv.Itoa(host.ProxyPort)),
		Username: host.ProxyUser, Password: draftPassword,
	}}, true
}

func checkSSHHost(ctx context.Context, store *localstate.Store, host localstate.Host, auth ssh.AuthMethod, draftProxyPassword string) (hostcheck.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	chain, ok := readJumpHosts(ctx, store, host)
	if !ok {
		return hostcheck.Result{Status: hostcheck.JumpUnavailable}, nil
	}
	return checkSSHRoute(ctx, host, auth, draftProxyPassword, chain)
}

func checkSSHRoute(ctx context.Context, host localstate.Host, auth ssh.AuthMethod, draftProxyPassword string, chain []localstate.Host) (hostcheck.Result, error) {
	if len(chain) != 0 {
		jumps, route, status := jumpRoute(chain)
		if status != hostcheck.Ready {
			return hostcheck.Result{Status: status}, nil
		}
		return hostcheck.CheckThrough(ctx, hostcheck.Jump{Endpoint: host.Endpoint, Fingerprint: host.Fingerprint, Auth: auth}, jumps, route...)
	}
	route, ok := hostProxyRoute(host, draftProxyPassword)
	if !ok {
		return hostcheck.Result{Status: hostcheck.ProxyCredential}, nil
	}
	return hostcheck.Check(ctx, host.Endpoint, host.Fingerprint, auth, route...)
}

func connectSSHHost(ctx context.Context, store *localstate.Store, host localstate.Host, trusted string, auth ssh.AuthMethod) (*ssh.Client, func(), hostcheck.Status, error) {
	chain, ok := readJumpHosts(ctx, store, host)
	if !ok {
		return nil, nil, hostcheck.JumpUnavailable, nil
	}
	return connectSSHRoute(ctx, host, trusted, auth, chain)
}

func connectSSHRoute(ctx context.Context, host localstate.Host, trusted string, auth ssh.AuthMethod, chain []localstate.Host) (*ssh.Client, func(), hostcheck.Status, error) {
	if len(chain) != 0 {
		jumps, route, status := jumpRoute(chain)
		if status != hostcheck.Ready {
			return nil, nil, status, nil
		}
		return hostcheck.ConnectThrough(ctx, hostcheck.Jump{Endpoint: host.Endpoint, Fingerprint: trusted, Auth: auth}, jumps, route...)
	}
	route, ok := hostProxyRoute(host, "")
	if !ok {
		return nil, nil, hostcheck.ProxyCredential, nil
	}
	return hostcheck.Connect(ctx, host.Endpoint, trusted, auth, route...)
}

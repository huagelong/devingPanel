package desktop

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/huagelong/devingPanel/internal/localstate"
	"golang.org/x/net/http/httpproxy"
)

var errDockerProxy = errors.New("invalid or unavailable Docker proxy")

func dockerProxyURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.ContainsAny(raw, "?#@") || (u.Path != "" && u.Path != "/") {
		return "", errDockerProxy
	}
	host, err := registryAddress(u.Host)
	if err != nil {
		return "", errDockerProxy
	}
	return u.Scheme + "://" + host, nil
}

func resolveDockerProxy(p localstate.DockerProxy) (httpproxy.Config, error) {
	switch p.Mode {
	case "":
		return *httpproxy.FromEnvironment(), nil
	case "direct":
		return httpproxy.Config{}, nil
	case "system":
		return systemDockerProxy()
	case "manual":
		address, err := dockerProxyURL(p.Address)
		if err != nil || strings.ContainsAny(p.Bypass, "\n\r\x00@?#=;") || strings.Contains(p.Bypass, "://") {
			return httpproxy.Config{}, errDockerProxy
		}
		return httpproxy.Config{HTTPProxy: address, HTTPSProxy: address, NoProxy: strings.TrimSpace(p.Bypass)}, nil
	default:
		return httpproxy.Config{}, errDockerProxy
	}
}

// 仅修改 Docker 客户端进程，避免影响 SSH、远端主机及其他并行任务。
func applyDockerProxy(ctx context.Context, store *localstate.Store, cmd *exec.Cmd) error {
	p, err := store.DockerProxy(ctx)
	if err != nil || p.Mode == "" {
		return err
	}
	cfg, err := resolveDockerProxy(p)
	if err != nil {
		return err
	}
	env := cmd.Environ()
	cmd.Env = env[:0]
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		switch strings.ToUpper(key) {
		case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY":
			continue
		}
		cmd.Env = append(cmd.Env, item)
	}
	if p.Mode != "direct" {
		cmd.Env = append(cmd.Env, "HTTP_PROXY="+cfg.HTTPProxy, "HTTPS_PROXY="+cfg.HTTPSProxy, "NO_PROXY="+cfg.NoProxy)
	}
	return nil
}

// 只访问公开端点。仓库 /v2/ 返回 401 表示服务可达但需要认证。
func checkDockerProxy(ctx context.Context, cfg httpproxy.Config, endpoint string) string {
	proxy := cfg.ProxyFunc()
	tr := &http.Transport{Proxy: func(r *http.Request) (*url.URL, error) { return proxy(r.URL) }}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "failed"
	}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "timeout"
		}
		return "failed"
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK || (res.StatusCode == http.StatusUnauthorized && req.URL.Path == "/v2/") {
		return "ok"
	}
	return "HTTP " + strconv.Itoa(res.StatusCode)
}

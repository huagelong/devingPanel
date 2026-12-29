//go:build !windows

package desktop

import "golang.org/x/net/http/httpproxy"

func systemDockerProxy() (httpproxy.Config, error) {
	cfg := httpproxy.FromEnvironment()
	if cfg.HTTPSProxy == "" {
		return httpproxy.Config{}, errDockerProxy
	}
	return *cfg, nil
}

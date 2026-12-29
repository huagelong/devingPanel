package desktop

import (
	"strings"

	"golang.org/x/net/http/httpproxy"
	"golang.org/x/sys/windows/registry"
)

func systemDockerProxy() (httpproxy.Config, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return httpproxy.Config{}, errDockerProxy
	}
	defer key.Close()
	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return httpproxy.Config{}, errDockerProxy
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil {
		return httpproxy.Config{}, errDockerProxy
	}
	exclude, _, _ := key.GetStringValue("ProxyOverride")
	return windowsDockerProxy(server, exclude)
}

func windowsDockerProxy(server, exclude string) (httpproxy.Config, error) {
	plain, secure := server, server
	if strings.Contains(server, "=") {
		plain, secure = "", ""
		for _, part := range strings.Split(server, ";") {
			scheme, addr, _ := strings.Cut(strings.TrimSpace(part), "=")
			switch strings.ToLower(scheme) {
			case "http":
				plain = addr
			case "https":
				secure = addr
			}
		}
	}
	httpsAddr, err := dockerProxyURL(secure)
	if err != nil {
		return httpproxy.Config{}, err
	}
	if plain != "" {
		plain, err = dockerProxyURL(plain)
		if err != nil {
			return httpproxy.Config{}, err
		}
	}
	var bypass []string
	for _, item := range strings.Split(exclude, ";") {
		item = strings.TrimSpace(item)
		if item != "" && item != "<local>" {
			bypass = append(bypass, item)
		}
	}
	return httpproxy.Config{HTTPProxy: plain, HTTPSProxy: httpsAddr, NoProxy: strings.Join(bypass, ",")}, nil
}

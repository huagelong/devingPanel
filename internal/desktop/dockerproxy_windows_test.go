package desktop

import "testing"

func TestWindowsDockerProxy(t *testing.T) {
	cfg, err := windowsDockerProxy("http=localhost:8080;https=127.0.0.1:7890", "<local>;*.example.test;localhost")
	if err != nil || cfg.HTTPProxy != "http://localhost:8080" || cfg.HTTPSProxy != "http://127.0.0.1:7890" || cfg.NoProxy != "*.example.test,localhost" {
		t.Fatal(cfg, err)
	}
	if _, err := windowsDockerProxy("socks=localhost:8080", ""); err == nil {
		t.Fatal("unsupported system proxy accepted")
	}
}

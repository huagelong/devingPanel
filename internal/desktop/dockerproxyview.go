package desktop

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"golang.org/x/net/http/httpproxy"
)

func (a *App) dockerProxySettings() {
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	store := a.store
	loaded, failed := ui.NewSignal(false), ui.NewSignal(false)
	var saved localstate.DockerProxy
	load := func() {
		failed.Set(false)
		if store == nil {
			failed.Set(true)
			return
		}
		go func() {
			p, err := store.DockerProxy(ctx)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					failed.Set(true)
					return
				}
				saved = p
				loaded.Set(true)
			})
		}()
	}
	load()
	ui.Show(failed.Get, func() { a.readFailure("无法读取代理设置。", "Could not load proxy settings.", load) })
	ui.Show(loaded.Get, func() { a.dockerProxyForm(ctx, saved) })
}

func (a *App) dockerProxyForm(ctx context.Context, initial localstate.DockerProxy) {
	mode, address, bypass := ui.NewSignal(initial.Mode), ui.NewSignal(initial.Address), ui.NewSignal(initial.Bypass)
	busy := ui.NewSignal(false)
	message := ui.NewSignal("")
	systemAddress := ui.NewSignal("")
	refreshSystem := func() {
		cfg, err := systemDockerProxy()
		if err != nil {
			systemAddress.Set("")
			return
		}
		systemAddress.Set(safeProxyDisplay(cfg))
	}
	if initial.Mode == "system" {
		refreshSystem()
	}
	store := a.store
	locked := func() bool { return busy.Get() || a.settingsLocked() || a.releaseWorkInProgress() }
	run := func(test bool) {
		if locked() {
			return
		}
		p := localstate.DockerProxy{Mode: mode.Peek(), Address: strings.TrimSpace(address.Peek()), Bypass: strings.TrimSpace(bypass.Peek())}
		cfg, err := resolveDockerProxy(p)
		if p.Mode == "system" {
			systemAddress.Set(safeProxyDisplay(cfg))
		}
		if err != nil {
			if p.Mode == "system" {
				message.Set(a.t("未检测到可用的系统代理，请开启代理或选择手动配置。", "No system proxy detected. Enable it or choose Manual."))
			} else {
				message.Set(a.t("请填写 HTTP 或 HTTPS 代理地址，不要包含账号、密码或路径。排除地址请用逗号分隔。", "Enter an HTTP or HTTPS proxy without credentials or paths. Separate exclusions with commas."))
			}
			return
		}
		message.Set("")
		busy.Set(true)
		go func() {
			request, stop := context.WithTimeout(ctx, 15*time.Second)
			defer stop()
			var results [3]string
			var saveErr error
			if test {
				var probes sync.WaitGroup
				for i, endpoint := range dockerProbeURLs {
					probes.Go(func() { results[i] = checkDockerProxy(request, cfg, endpoint) })
				}
				probes.Wait()
			} else {
				saveErr = store.SaveDockerProxy(request, p)
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if test {
					text, ok := a.dockerProbeSummary(results)
					a.notify(text, ok)
				} else if saveErr != nil {
					a.notify(a.t("无法保存代理设置。", "Could not save proxy settings."), false)
				} else {
					a.notify(a.t("代理设置已保存。下一次本机 Docker 操作将使用新设置。", "Proxy settings saved for the next local Docker operation."), true)
				}
			})
		}()
	}
	ui.Column().Style(panel, s.Gap(12)).Children(func() {
		ui.Text(func() string { return a.t("网络代理", "Network proxy") }).Style(section)
		ui.Text(func() string {
			return a.t("用于本机 Docker 构建、仓库登录、标签检查和推送。SSH 和远端主机不受影响。", "Applies to local Docker builds, registry login, tag checks and pushes. SSH and remote hosts are unaffected.")
		}).Style(muted, settingsDivider)
		ui.DynamicOn(a.english.Get, func(bool) {
			segmentedChoice(mode.Get, busy, [][2]string{
				{"", a.t("沿用环境", "Default")}, {"direct", a.t("直连", "Direct")},
				{"system", a.t("系统代理", "System")}, {"manual", a.t("手动配置", "Manual")},
			}, func(v string) {
				if v == "system" {
					refreshSystem()
				}
				mode.Set(v)
				message.Set("")
			})
		})
		ui.DynamicOn(mode.Get, func(m string) {
			if m == "manual" {
				for _, field := range []struct {
					label, en, hint string
					value           *ui.Signal[string]
				}{
					{"代理地址", "Proxy address", "http://127.0.0.1:7890", address}, {"排除地址（逗号分隔）", "Bypass (comma-separated)", "localhost,127.0.0.1", bypass},
				} {
					label := func() string { return a.t(field.label, field.en) }
					ui.Text(label)
					ui.TextInput(field.value).Placeholder(field.hint).Label(label).Disabled(locked).Style(a.projectFieldStyle(), s.Width(s.Fill))
				}
			} else if m == "system" {
				ui.Text(func() string {
					if systemAddress.Get() == "" {
						return a.t("未检测到系统代理。", "No system proxy detected.")
					}
					return a.t("当前 HTTPS 代理  ", "Current HTTPS proxy  ") + systemAddress.Get()
				}).Style(muted, s.BreakAll(true))
			} else if m == "direct" {
				ui.Text(func() string {
					return a.t("本机 Docker 命令不使用代理环境变量。", "Ignore proxy variables for local Docker commands.")
				}).Style(muted)
			} else {
				ui.Text(func() string {
					return a.t("沿用启动时的代理环境变量。未设置时直接连接。", "Use proxy variables inherited at startup. Connect directly if unset.")
				}).Style(muted)
			}
		})
		ui.Text(func() string {
			return a.t("测试 Docker Hub 和 GitHub 容器仓库的连接。Docker 引擎可能还需要单独配置代理。", "Test access to Docker Hub and GitHub Container Registry. The Docker engine may need its own proxy settings.")
		}).Style(muted)
		ui.Show(func() bool { return message.Get() != "" }, func() { ui.Text(message.Get).Style(s.TextColor(s.Palette.Danger)) })
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			a.actionButton(ui.Button(""), "test", func() string { return a.t("测试连接", "Test connection") }, func() string { return a.t("正在测试", "Testing") }, busy, func() { run(true) }).Disabled(locked)
			a.actionButton(ui.PrimaryButton(""), "save", func() string { return a.t("保存设置", "Save settings") }, func() string { return a.t("正在保存", "Saving") }, busy, func() { run(false) }).Disabled(locked)
		})
	})
}

func safeProxyDisplay(cfg httpproxy.Config) string {
	u, err := url.Parse(cfg.HTTPSProxy)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

var dockerProbeURLs = [...]string{
	"https://auth.docker.io/token?service=registry.docker.io",
	"https://registry-1.docker.io/v2/",
	"https://ghcr.io/v2/",
}

func (a *App) dockerProbeSummary(results [3]string) (string, bool) {
	labels := []string{a.t("Docker Hub 认证", "Docker Hub auth"), a.t("Docker Hub 镜像", "Docker Hub registry"), "GHCR"}
	ok := true
	for i, result := range results {
		switch result {
		case "ok":
			result = a.t("可用", "Available")
		case "timeout":
			result = a.t("连接超时", "Timed out")
		case "failed":
			result = a.t("连接失败", "Connection failed")
		}
		ok = ok && results[i] == "ok"
		labels[i] += " · " + result
	}
	return strings.Join(labels, "\n"), ok
}

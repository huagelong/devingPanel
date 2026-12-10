package desktop

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

type hostObservation struct {
	checkedAt   time.Time
	host        localstate.Host
	result      hostcheck.Result
	message     string
	fingerprint bool
}

func (a *App) hostListBackButton() {
	ui.Button(func() string { return a.t("返回主机列表", "Back to hosts") }).
		Style(s.AlignSelf(s.Start)).
		OnClick(func() { a.hosts.detailID.Set(0) })
}

func (a *App) hostTestButton(host localstate.Host) {
	ui.Button(func() string { return a.t("测试连接", "Test connection") }).OnClick(func() { a.openHostTest(host) })
}

func (a *App) openHostTest(host localstate.Host) {
	form := newHostForm(host)
	form.testOnly = true
	a.hosts.form.Set(form)
	a.testHost(form)
}

func (a *App) openHostContainers(host localstate.Host, images bool) {
	a.containerHost.Set(host.ID)
	a.containerImages.Set(images)
	a.navigate(containers)
}

func (a *App) hostDetail(host localstate.Host) {
	tab := ui.NewSignal(0)
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ghost(func() string { return a.t("主机", "Hosts") }).
			OnClick(func() { a.hosts.detailID.Set(0) })
		ui.Text("› " + host.Name).Style(muted)
	})
	heading := func() {
		ui.Text(host.Name).Style(title, s.FontSize(26))
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			a.hostBadge(host)
			ui.Text(host.NetworkAddress()).Style(muted)
			ui.Text(func() string { return a.hostGroupLabel(host.Group) }).Style(muted)
		})
	}
	actions := func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.PrimaryButton(func() string { return a.t("连接", "Connect") }).
				OnClick(func() { a.openHostTerminal(host) })
			a.hostTestButton(host)
			ui.Button(func() string { return a.t("编辑", "Edit") }).Disabled(a.releaseWorkInProgress).
				OnClick(func() { a.hosts.form.Set(newHostForm(host)) })
			if a.operationsPreview {
				ui.Button(func() string { return a.t("打开容器管理", "Open container management") }).
					OnClick(func() { a.openHostContainers(host, false) })
				ui.Button(func() string { return a.t("镜像管理", "Image management") }).
					OnClick(func() { a.openHostContainers(host, true) })
			}
		})
	}
	ui.Dynamic(func() {
		if a.wide.Get() {
			ui.Row().Style(s.Gap(12), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(heading)
				actions()
			})
		} else {
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(heading)
				actions()
			})
		}
	})
	if !a.operationsPreview {
		ui.Column().Style(panel).Children(func() { a.hostBasicInfo(host) })
		return
	}
	ui.Dynamic(func() {
		ui.Tabs(tab, a.t("资源监控", "Resource monitoring"), a.t("基本信息", "Basic information")).Style(s.AlignSelf(s.Start))
	})
	ui.TabPanels(tab, func() {
		ui.Column().Style(s.Gap(16)).Children(func() { a.hostMonitor(host, tab) })
	}, func() {
		ui.Column().Style(panel).Children(func() { a.hostBasicInfo(host) })
	})
}

func (a *App) hostBadge(host localstate.Host) {
	ui.Dynamic(func() {
		observation := a.currentHostObservation(host)
		label, color := a.t("未检测", "Not checked"), s.Palette.Text
		switch {
		case observation.result.Status == hostcheck.DockerMissing:
			label, color = a.t("Docker 未安装", "Docker not installed"), s.Palette.Warning
		case hostSSHReady(observation.result.Status):
			label, color = a.t("在线", "Online"), s.Palette.Success
		case observation.result.Status != "" || observation.fingerprint || observation.message != "":
			label, color = a.t("离线", "Offline"), s.Palette.Danger
		}
		ui.Text(label).Style(s.TextColor(color))
	})
}

func hostSSHReady(status hostcheck.Status) bool {
	switch status {
	case hostcheck.Ready, hostcheck.DockerMissing, hostcheck.DockerDenied, hostcheck.DockerUnavailable, hostcheck.ComposeUnavailable:
		return true
	default:
		return false
	}
}

func (a *App) hostMonitor(host localstate.Host, tab *ui.Signal[int]) {
	ui.Dynamic(func() {
		observation := a.currentHostObservation(host)
		status := observation.result.Status
		switch {
		case status == hostcheck.DockerMissing:
			ui.Column().Style(panel).Children(func() {
				ui.Text(func() string { return a.t("Docker 未安装", "Docker not installed") }).Style(s.TextColor(s.Palette.Warning))
				ui.Button(func() string { return a.t("查看检测结果", "View check results") }).
					Style(s.AlignSelf(s.Start)).OnClick(func() { tab.Set(1) })
			})
		case observation.fingerprint || observation.message != "" || status != "" && !hostSSHReady(status):
			ui.Column().Style(panel).Children(func() {
				ui.Text(func() string { return a.t("连接已断开", "Connection lost") }).Style(s.TextColor(s.Palette.Danger))
				ui.Text(func() string { return a.hostObservationLabel(observation) }).Style(muted)
				ui.Button(func() string { return a.t("重连", "Reconnect") }).
					Style(s.AlignSelf(s.Start)).OnClick(func() { a.openHostTest(host) })
			})
		default:
			a.hostResourceReadings(host, true)
		}
	})
}

func (a *App) hostBasicInfo(host localstate.Host) {
	ui.Text(func() string { return a.t("基本信息", "Basic information") }).Style(section)
	ui.Text(func() string { return a.t("SSH 连接设置和远端信息", "SSH settings and remote information") }).Style(muted)
	ui.Dynamic(func() {
		observation := a.currentHostObservation(host)
		result := observation.result
		auth := a.t("密码", "Password")
		switch host.Auth {
		case "key":
			auth = a.t("使用凭据", "SSH key")
		case "none":
			auth = a.t("无密码", "No password")
		}
		docker := result.DockerVersion
		if result.Status == hostcheck.DockerMissing {
			docker = a.t("未安装", "Not installed")
		}
		type field struct{ zh, en, value string }
		fields := []field{
			{"地址", "Address", host.Address},
			{"SSH 端口", "SSH port", strconv.Itoa(host.Port)},
			{"登录用户", "Login user", host.User},
			{"认证方式", "Authentication", auth},
			{"分组", "Group", a.hostGroupLabel(host.Group)},
			{"系统 / 内核", "System / kernel", result.System},
			{"Docker 版本", "Docker version", docker},
			{"Compose 版本", "Compose version", result.ComposeVersion},
			{"架构", "Architecture", result.Architecture},
			{"Agent", "Agent", a.t("无", "None")},
		}
		width := 1
		if a.wide.Get() {
			width = 2
		}
		for start := 0; start < len(fields); start += width {
			ui.Row().Style(s.Gap(16)).Children(func() {
				for _, field := range fields[start:min(start+width, len(fields))] {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text(func() string { return a.t(field.zh, field.en) }).Style(muted)
						ui.Text(func() string {
							if strings.TrimSpace(field.value) == "" {
								return a.t("未检测", "Not checked")
							}
							return field.value
						})
					})
				}
			})
		}
	})
}

func (a *App) currentHostObservation(host localstate.Host) hostObservation {
	observation := a.hosts.checks.Get()[host.ID]
	if observation.host != host {
		return hostObservation{}
	}
	return observation
}

func (a *App) hostObservationLabel(observation hostObservation) string {
	switch {
	case observation.fingerprint:
		return a.t("请测试连接并核对主机指纹。", "Test the connection and verify the host fingerprint.")
	case observation.message != "":
		return a.hostErrorLabel(observation.message)
	case observation.result.Status != "":
		return a.hostStatusLabel(observation.result.Status)
	default:
		return a.t("尚未测试连接。", "Connection has not been tested.")
	}
}

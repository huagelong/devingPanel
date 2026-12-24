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

func (a *App) openHostTest(host localstate.Host) {
	form := newHostForm(host)
	form.testOnly = true
	a.hosts.form.Set(form)
	a.testHost(form)
}

func (a *App) openHostContainers(host localstate.Host, images bool) {
	a.selectContainerHost(host.ID)
	a.containerImages.Set(images)
	a.navigate(containers)
}

func (a *App) hostDetail(host localstate.Host) {
	tab := ui.NewSignal(0)
	heading := func() {
		ui.Text(host.Name).Style(title, s.FontSize(26))
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			a.hostBadge(host)
			ui.Text(host.NetworkAddress()).Style(muted)
			ui.Text(func() string { return a.hostGroupLabel(host.Group) }).Style(muted)
		})
	}
	actions := func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				a.namedAction(ui.PrimaryButton(""), "terminal", func() string { return a.t("连接", "Connect") }).
					OnClick(func() { a.openHostTerminal(host) })
				a.namedAction(ui.Button(""), "edit", func() string { return a.t("编辑", "Edit") }).Disabled(a.releaseWorkInProgress).
					OnClick(func() { a.hosts.form.Set(newHostForm(host)) })
			})
			ui.Show(func() bool { return !a.compact.Get() }, func() {
				ui.Box().Style(s.Width(1), s.Height(20), s.Background(s.Palette.Border))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				a.refreshControl(func() string { return a.t("刷新", "Refresh") }, func() { a.refreshHostRow(host) }, func() bool { return a.hosts.refreshing.Get()[host.ID] })
				a.toolIcon("box", "打开容器管理", "Open container management").
					OnClick(func() { a.openHostContainers(host, false) })
				a.toolIcon("layers", "镜像管理", "Image management").
					OnClick(func() { a.openHostContainers(host, true) })
				a.toolIcon("more", "更多操作", "More actions").PopoverMenuButton(func(menu *ui.Menu) {
					menu.Item(a.t("测试连接", "Test connection")).OnClick(func() { a.openHostTest(host) })
					a.hostListMenu(menu, host)
				})
			})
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
	ui.Dynamic(func() {
		ui.Tabs(tab, a.t("资源监控", "Resource monitoring"), a.t("基本信息", "Basic information"), a.t("系统服务", "Services")).Style(s.AlignSelf(s.Start))
	})
	ui.TabPanels(tab, func() {
		ui.Column().Style(s.Gap(16)).Children(func() { a.hostMonitor(host, tab) })
	}, func() {
		ui.Column().Style(s.Gap(20), s.Padding(16, 0)).Children(func() { a.hostBasicInfo(host) })
	}, func() {
		ui.Show(func() bool { return tab.Get() == 2 }, func() { a.systemServices(host) })
	})
}

func (a *App) hostBadge(host localstate.Host) {
	ui.Dynamic(func() {
		if a.hostSnapshots != nil {
			if snapshot := (*a.hostSnapshots.Get())[host.ID]; snapshot.Status != "" {
				a.snapshotBadge(snapshot)
				return
			}
		}
		observation := a.currentHostObservation(host)
		label, color := a.t("未检测", "Not checked"), s.Palette.Text
		switch {
		case observation.result.Status == hostcheck.DockerMissing:
			label, color = a.t("Docker 未安装", "Docker not installed"), s.Palette.Warning
		case observation.result.Status == hostcheck.ComposeIncompatible:
			label, color = a.t("API 不兼容", "API mismatch"), s.Palette.Warning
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
	case hostcheck.Ready, hostcheck.DockerMissing, hostcheck.DockerDenied, hostcheck.DockerUnavailable, hostcheck.ComposeUnavailable, hostcheck.ComposeIncompatible, "online", "sample-failed":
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
		case observation.message == "storage-failed":
			ui.Text(a.hostErrorLabel(observation.message)).Style(s.TextColor(s.Palette.Warning))
		case status == hostcheck.DockerMissing:
			ui.Column().Style(panel).Children(func() {
				ui.Text(func() string { return a.t("Docker 未安装", "Docker not installed") }).Style(s.TextColor(s.Palette.Warning))
				a.secondaryIcon("verify", "查看检测结果", "View check results").
					Style(s.AlignSelf(s.Start)).OnClick(func() { tab.Set(1) })
			})
		case observation.message == "sample-failed" || status == "sample-failed":
			ui.Text(a.t("SSH 已连接，资源采集失败。请刷新重试。", "SSH connected. Resource sampling failed. Refresh to retry.")).Style(s.TextColor(s.Palette.Warning))
		case status == hostcheck.DockerDenied || status == hostcheck.DockerUnavailable || status == hostcheck.ComposeUnavailable || status == hostcheck.ComposeIncompatible:
			ui.Text(a.dockerCheckLabel(status, observation.result.ComposeAPI)).Style(s.TextColor(s.Palette.Warning))
		case observation.fingerprint || observation.message != "" || status != "" && !hostSSHReady(status):
			ui.Column().Style(panel).Children(func() {
				ui.Text(func() string { return a.t("连接已断开", "Connection lost") }).Style(s.TextColor(s.Palette.Danger))
				ui.Text(func() string { return a.hostObservationLabel(observation) }).Style(muted)
				a.secondaryIcon("refresh", "重连", "Reconnect").
					Style(s.AlignSelf(s.Start)).OnClick(func() { a.openHostTest(host) })
			})
		}
	})
	a.hostResourceReadings(host)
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
			a.dockerInstallPanel(host)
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
	ui.Show(func() bool {
		return host.User == "root" && host.Fingerprint != "" && a.currentHostObservation(host).result.Status == hostcheck.Ready
	}, func() { a.mirrorPanel(host) })
}

func (a *App) currentHostObservation(host localstate.Host) hostObservation {
	observation := a.hosts.checks.Get()[host.ID]
	if observation.host != host && hostResourceSource(observation.host) != hostResourceSource(host) {
		observation = hostObservation{}
	}
	if a.hostSnapshots != nil {
		sample := (*a.hostSnapshots.Get())[host.ID]
		if sample.Status != "" && sample.CheckedAt.UnixMilli() > observation.checkedAt.UnixMilli() {
			observation.message, observation.fingerprint = "", false
			observation.result.Status = hostcheck.Status(sample.Status)
			if sample.Status == "sample-failed" || sample.Status == "storage-failed" {
				observation.message = sample.Status
			}
		}
	}
	return observation
}

func (a *App) hostObservationLabel(observation hostObservation) string {
	switch {
	case observation.fingerprint:
		return a.t("请测试连接并核对主机指纹。", "Test the connection and verify the host fingerprint.")
	case observation.message != "":
		return a.hostErrorLabel(observation.message)
	case observation.result.Status == "online":
		return a.t("SSH 已连接，尚未检测 Docker。", "SSH connected. Docker has not been checked.")
	case observation.result.Status != "":
		return a.dockerCheckLabel(observation.result.Status, observation.result.ComposeAPI)
	default:
		return a.t("尚未测试连接。", "Connection has not been tested.")
	}
}

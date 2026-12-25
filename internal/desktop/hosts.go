package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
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

type hostPageState struct {
	refreshing  *ui.Signal[map[int64]bool]
	entries     *ui.Signal[[]localstate.Host]
	detailID    *ui.Signal[int64]
	terminal    *ui.Signal[*hostTerminal]
	serviceLog  *ui.Signal[*serviceLogTarget]
	checks      *ui.Signal[map[int64]hostObservation]
	groups        *ui.Signal[[]string]
	groupEnvCodes *ui.Signal[map[string]string]
	groupDialog   *ui.Signal[*hostGroupDialog]
	form        *ui.Signal[*hostForm]
	loadFailed  *ui.Signal[bool]
	message     *ui.Signal[string]
}

type hostForm struct {
	record                                                       localstate.Host
	testOnly                                                     bool
	duplicate                                                    bool
	key                                                          *ui.Signal[[]byte]
	keyPassphrase                                                *ui.Signal[string]
	jumpIDs                                                      *ui.Signal[string]
	proxyKind, proxyAddress, proxyPort, proxyUser, proxyPassword *ui.Signal[string]
	name, address, port, user, group, note, password, auth       *ui.Signal[string]
	busy                                                         *ui.Signal[bool]
	operation                                                    *ui.Signal[string]
	message                                                      *ui.Signal[string]
	result                                                       *ui.Signal[hostcheck.Result]
	pending                                                      *ui.Signal[*hostcheck.FingerprintRequired]
	trusted                                                      string
	testedEndpoint                                               hostcheck.Endpoint
}

func newHostPageState() hostPageState {
	return hostPageState{
		refreshing:  ui.NewSignalFunc(map[int64]bool{}, maps.Equal),
		entries:     ui.NewSignalFunc([]localstate.Host{}, slices.Equal),
		detailID:    ui.NewSignal(int64(0)),
		terminal:    ui.NewSignal[*hostTerminal](nil),
		serviceLog:  ui.NewSignal[*serviceLogTarget](nil),
		checks:      ui.NewSignalFunc(map[int64]hostObservation{}, maps.Equal),
		groups:        ui.NewSignalFunc([]string{}, slices.Equal),
		groupEnvCodes: ui.NewSignalFunc(map[string]string{}, maps.Equal),
		groupDialog:   ui.NewSignal[*hostGroupDialog](nil),
		form:        ui.NewSignal[*hostForm](nil),
		loadFailed:  ui.NewSignal(false),
		message:     ui.NewSignal(""),
	}
}

func newHostForm(record localstate.Host) *hostForm {
	if record.ID == 0 && record.Address == "" {
		record.Port = 22
		record.User = "root"
		record.Auth = "password"
	}
	return &hostForm{
		record: record,
		name:   ui.NewSignal(record.Name), address: ui.NewSignal(record.Address),
		port: ui.NewSignal(strconv.Itoa(record.Port)), user: ui.NewSignal(record.User),
		group: ui.NewSignal(record.Group), note: ui.NewSignal(record.Note),
		password: ui.NewSignal(""), auth: ui.NewSignal(record.Auth),
		key: ui.NewSignalFunc([]byte(nil), slices.Equal), keyPassphrase: ui.NewSignal(""),
		jumpIDs: ui.NewSignal(record.JumpIDs), proxyKind: ui.NewSignal(hostConnectionMode(record)), proxyAddress: ui.NewSignal(record.ProxyAddress),
		proxyPort: ui.NewSignal(strconv.Itoa(record.ProxyPort)), proxyUser: ui.NewSignal(record.ProxyUser), proxyPassword: ui.NewSignal(""),
		busy: ui.NewSignal(false), operation: ui.NewSignal(""), message: ui.NewSignal(""),
		result: ui.NewSignal(hostcheck.Result{}), pending: ui.NewSignal[*hostcheck.FingerprintRequired](nil),
		trusted: record.Fingerprint, testedEndpoint: record.Endpoint,
	}
}

func newHostCopyForm(source localstate.Host, name string) *hostForm {
	form := newHostForm(localstate.Host{
		Endpoint: source.Endpoint, Name: name, Group: source.Group, Note: source.Note, Auth: source.Auth,
		ProxyKind: source.ProxyKind, ProxyAddress: source.ProxyAddress, ProxyPort: source.ProxyPort, ProxyUser: source.ProxyUser,
		JumpIDs: source.JumpIDs,
	})
	form.duplicate = true
	return form
}

// 下拉框按显示文字定位，重名主机的说明也要避开已有别名。
func hostChoiceLabels(hosts []localstate.Host) []string {
	counts := make(map[string]int, len(hosts))
	for _, host := range hosts {
		counts[host.Name]++
	}
	labels := make([]string, len(hosts))
	for i, host := range hosts {
		label := host.Name
		if counts[label] > 1 {
			label = fmt.Sprintf("#%d · %s · %s", host.ID, host.Name, host.NetworkAddress())
			for counts[label] != 0 {
				label = "#" + label
			}
		}
		labels[i] = label
	}
	return labels
}

func (a *App) hostsPage() {
	ui.Show(func() bool { return a.hosts.message.Get() != "" }, func() { ui.Text(a.hosts.message).Style(muted) })
	ui.Dynamic(func() {
		if a.dataStatus.Get() == "loading" {
			a.loadingRows("正在读取主机", "Loading hosts", 3)
			return
		}
		if a.dataStatus.Get() == "error" || a.hosts.loadFailed.Get() {
			a.notice("无法读取主机，请重新打开应用。", "Could not load hosts. Reopen the app.")
			return
		}
		host := selectedHostRecord(a.hosts.entries.Get(), a.hosts.detailID.Get())
		if host.ID == 0 {
			a.hostListEmpty(func() string { return a.t("还没有主机", "No hosts yet") }, a.addHostButton)
			return
		}
		a.hostDetail(host)
	})
	a.renderHostGroupDialog()
	ui.DialogFor(a.hosts.form, func(form *hostForm, dialog ui.Element) {
		ui.OnCleanup(func() { form.clearCredentialDraft(); form.proxyPassword.Set("") })
		a.renderDialog(dialog, dialogLayout{
			title: func() string {
				switch {
				case form.testOnly:
					return a.t("测试连接", "Test connection")
				case form.duplicate:
					return a.t("复制主机", "Duplicate host")
				case form.record.ID != 0:
					return a.t("编辑主机", "Edit host")
				default:
					return a.t("添加主机", "Add host")
				}
			},
			close: func() { a.hosts.form.Set(nil) }, busy: form.busy,
			content: func() { a.renderHostForm(form) },
			feedback: func() {
				ui.Show(func() bool { return form.message.Get() != "" }, func() {
					ui.Text(func() string { return a.hostErrorLabel(form.message.Get()) }).Style(s.TextColor(s.Palette.Danger))
				})
			},
			actions: func() { a.hostFormActions(form) },
		})
	})
}

func (a *App) hostChangesBlocked() bool {
	return a.releaseWorkInProgress() || a.dataStatus.Get() == "loading" || a.dataStatus.Get() == "error" || a.hosts.loadFailed.Get()
}
func (a *App) addHostButton() {
	a.primaryIcon("plus", "添加主机", "Add host").
		Disabled(a.hostChangesBlocked).
		OnClick(func() { a.hosts.form.Set(newHostForm(localstate.Host{})) })
}
func (a *App) hostListEmpty(label func() string, action func()) {
	ui.Column().Style(panel, s.Gap(0), s.MarginTop(-8), s.Padding(56, 24), s.Align(s.Center)).Children(func() {
		ui.Icon(shellIcons["server"]).Style(muted, s.Width(36), s.Height(36), s.MarginBottom(12))
		ui.Text(label).Style(section, s.MarginBottom(20))
		action()
	})
}

func (a *App) hostListMenu(menu *ui.Menu, record localstate.Host) {
	if a.releaseWorkInProgress() {
		menu.Item(a.t("详情", "Details")).OnClick(func() { a.hosts.detailID.Set(record.ID) })
		return
	}
	menu.Item(a.t("详情", "Details")).OnClick(func() { a.hosts.detailID.Set(record.ID) })
	menu.Item(a.t("连接", "Connect")).OnClick(func() { a.openHostTerminal(record) })
	menu.Item(a.t("编辑", "Edit")).OnClick(func() { a.hosts.form.Set(newHostForm(record)) })
	menu.Item(a.t("复制", "Duplicate")).OnClick(func() {
		a.hosts.form.Set(newHostCopyForm(record, record.Name+a.t(" 副本", " copy")))
	})
	menu.Item(a.t("删除", "Delete")).Danger().OnClick(func() { a.requestHostDeletion(record) })
}
func (a *App) renderHostForm(form *hostForm) {
	if !form.testOnly {
		ui.Watch(func() [6]string {
			return [6]string{form.proxyKind.Get(), form.proxyAddress.Get(), form.proxyPort.Get(), form.proxyUser.Get(), form.proxyPassword.Get(), form.jumpIDs.Get()}
		}, func(_, _ [6]string) {
			form.pending.Set(nil)
			form.trusted = ""
			form.result.Set(hostcheck.Result{})
			form.message.Set("")
		})
		ui.Watch(func() [6]string {
			return [6]string{form.address.Get(), form.port.Get(), form.user.Get(), form.auth.Get(), form.password.Get(), form.keyPassphrase.Get()}
		}, func(_, _ [6]string) {
			form.pending.Set(nil)
			form.result.Set(hostcheck.Result{})
			form.message.Set("")
		})
	}
	ui.Column().Style(s.Gap(12), s.Width(s.Fill), s.Padding(0, 12, 0, 0)).Children(func() {
		if form.duplicate {
			ui.Text(func() string {
				return a.t("请为副本重新填写凭据并核对主机指纹。", "Enter credentials and verify the host fingerprint for this copy.")
			}).Style(muted)
		}
		if !form.testOnly {
			a.hostField(form.name, form.busy, "名称", "Name", false)
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text(func() string { return a.t("协议", "Protocol") })
				ui.Text("SSH").Style(a.projectFieldStyle(), s.Padding(8, 12))
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				a.hostField(form.address, form.busy, "地址", "Address", false)
				ui.Column().Style(s.Width(86)).Children(func() { a.hostField(form.port, form.busy, "SSH 端口", "SSH port", false) })
			})
			ui.Text(func() string { return a.t("认证方式", "Authentication") })
			segmentedChoice(form.auth.Get, form.busy, [][2]string{{"password", a.t("密码", "Password")}, {"key", a.t("使用凭据", "Use key")}, {"none", a.t("无密码", "None")}}, func(value string) { form.clearCredentialDraft(); form.auth.Set(value) })
			a.hostField(form.user, form.busy, "用户名", "Username", false)
			ui.Show(func() bool { return form.auth.Get() == "key" }, func() {
				a.secondaryIcon("key", "选择私钥文件", "Choose private key file").
					Style(s.AlignSelf(s.Start)).Disabled(form.busy).OnClick(func() { a.selectHostKey(form) })
				ui.Show(func() bool { return len(form.key.Get()) != 0 }, func() {
					a.hostField(form.keyPassphrase, form.busy, "私钥口令（可选）", "Private key passphrase (optional)", true)
				})
				ui.Text(func() string {
					if len(form.key.Get()) != 0 {
						return a.t("已选择私钥文件。", "Private key file selected.")
					}
					if form.canKeepPassword() {
						return a.t("已安全保存私钥。保留现有凭据时无需选择文件。", "The private key is saved securely. Choose a file to replace it.")
					}
					return a.t("请选择此主机使用的 SSH 私钥。", "Choose the SSH private key for this host.")
				}).Style(muted)
			})
			ui.Show(func() bool { return form.auth.Get() == "password" }, func() {
				a.hostField(form.password, form.busy, "SSH 密码", "SSH password", true)
				ui.Show(form.canKeepPassword, func() {
					ui.Text(func() string {
						return a.t("留空会保留已保存的密码。", "Leave blank to keep the saved password.")
					}).Style(muted)
				})
			})
			a.hostGroupField(form)
			a.hostProxyFields(form)
			a.hostField(form.note, form.busy, "备注", "Note", false)
		} else {
			ui.Text(form.record.Name + " · " + form.record.NetworkAddress()).Style(muted)
		}
		a.hostFeedback(form)
	})
}

func (a *App) hostFormActions(form *hostForm) {
	a.loadingButton(ui.Button(""), "test", func() string { return a.t("测试连接", "Test connection") }, func() string { return a.t("连接中", "Connecting") }, func() bool { return form.operation.Get() == "test" }).
		Disabled(form.busy).OnClick(func() { a.testHost(form) })
	if !form.testOnly {
		a.loadingButton(ui.PrimaryButton(""), "save", func() string { return a.t("保存", "Save") }, func() string { return a.t("保存中", "Saving") }, func() bool { return form.operation.Get() == "save" }).
			Disabled(func() bool { return form.busy.Get() || a.releaseWorkInProgress() }).
			OnClick(func() { a.saveHost(form) })
	}
}

func (a *App) hostField(value *ui.Signal[string], disabled *ui.Signal[bool], zh, en string, password bool) {
	label := func() string { return a.t(zh, en) }
	ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
		ui.Text(label)
		if !password {
			ui.TextInput(value).Label(label).Disabled(disabled).Style(a.projectFieldStyle(), s.Width(s.Fill))
			return
		}
		visible := ui.NewSignal(false)
		ui.Row().Style(a.projectFieldStyle(), s.Align(s.Center)).Children(func() {
			ui.TextInput(value).Password(func() bool { return !visible.Get() }).Label(label).Disabled(disabled).Style(s.Grow(1), s.MinWidth(0), s.BorderWidth(0), s.Background(s.Palette.Background))
			a.toggleIcon(ui.ButtonBase().Style(ghostStyle), "eye", "eyeOff", visible.Get, func() string {
				if visible.Get() {
					return a.t("隐藏密码", "Hide password")
				}
				return a.t("显示密码", "Show password")
			}).Style(s.Width(32), s.Height(32)).OnClick(func() { visible.Set(!visible.Get()) }).Disabled(disabled)
		})
	})
}

func (a *App) hostFeedback(form *hostForm) {
	ui.Show(delayedBusy(func() bool { return form.operation.Get() != "" }), func() {
		ui.Text(func() string {
			switch form.operation.Get() {
			case "save":
				return a.t("正在保存主机配置", "Saving host settings")
			case "trust":
				return a.t("正在保存主机指纹", "Saving host fingerprint")
			}
			return a.t("正在测试主机连接", "Testing host connection")
		}).Style(muted).Role(ui.RoleStatus)
	})
	ui.DynamicOn(form.pending.Get, func(key *hostcheck.FingerprintRequired) {
		if key == nil {
			return
		}
		ui.Column().Style(panel).Children(func() {
			if key.Expected != "" {
				ui.Text(func() string {
					return a.t("主机指纹已变化，连接已阻止。", "The host fingerprint changed. Connection blocked.")
				})
				ui.Text(key.Expected).Style(muted)
			}
			ui.Text(func() string {
				return a.t("请通过独立渠道核对 SSH 主机指纹。", "Verify the SSH host fingerprint through a separate channel.")
			})
			ui.Text(key.Observed).Style(s.Width(s.Fill))
			a.iconAction(ui.Button(""), "verify", func() string {
				if key.Expected != "" {
					return a.t("更新可信指纹", "Update trusted fingerprint")
				}
				return a.t("确认指纹并继续测试", "Trust fingerprint and continue")
			}).Disabled(func() bool { return form.busy.Get() || a.releaseWorkInProgress() }).OnClick(func() { a.trustHost(form, key) })
		})
	})
	ui.DynamicOn(form.result.Get, func(result hostcheck.Result) {
		if result.Status == "" {
			return
		}
		message := ui.Text(func() string { return a.dockerCheckLabel(result.Status, result.ComposeAPI) }).Style(s.Width(s.Fill))
		if result.Status == hostcheck.ComposeIncompatible {
			message.Style(s.TextColor(s.Palette.Danger))
		}
		for _, field := range [][2]string{{a.t("架构", "Architecture"), result.Architecture}, {"Docker", result.DockerVersion}, {"Compose", result.ComposeVersion}} {
			if field[1] != "" {
				ui.Text(field[0] + " · " + field[1]).Style(muted)
			}
		}
	})
}

func (a *App) hostErrorLabel(message string) string {
	if strings.HasPrefix(message, "group-") {
		return a.hostGroupIssue(message)
	}
	switch message {
	case "storage-failed":
		return a.t("本机监控数据读写失败", "Local monitoring storage failed")
	case "sample-failed":
		return a.t("资源采样失败", "Resource sampling failed")
	case "invalid":
		return a.t("请检查主机地址、SSH 端口和用户名。", "Check the host address, SSH port, and username.")
	case "address-changed":
		return a.t("连接设置已修改，请重新测试。", "The connection settings changed. Test the connection again.")
	case "duplicate-endpoint":
		return a.t("已有相同的 SSH 连接。请修改地址、端口或用户名。", "This SSH connection already exists. Change the address, port, or username.")
	case "invalid-jump":
		return a.t("请检查跳板顺序。跳板必须存在，且不能重复或形成循环。", "Check jump host order. Hosts must exist, and the route cannot contain duplicates or cycles.")
	case "credentials":
		return a.t("缺少 SSH 密码或无法读取凭据。", "The SSH password is missing or could not be read.")
	case "key-invalid":
		return a.t("无法读取私钥。请检查文件格式和口令。", "Could not read the private key. Check its format and passphrase.")
	case "vault":
		return a.t("无法安全保存 SSH 凭据。请检查系统凭据管理器后重试。", "Could not save SSH credentials securely. Check the system credential manager and try again.")
	case "save":
		return a.t("无法保存主机。请检查是否已有该连接配置。", "Could not save the host. Check whether this connection already exists.")
	default:
		return a.t("SSH 连接检查失败，请重试。", "The SSH connection check failed. Try again.")
	}
}

func (a *App) dockerCheckLabel(status hostcheck.Status, api hostcheck.ComposeAPI) string {
	if api.Maximum != "" {
		switch status {
		case hostcheck.Ready:
			return fmt.Sprintf(a.t("连接成功，Compose 已通过 Docker API %s 兼容性检查。", "Connected. Compose verified with Docker API %s."), api.Maximum)
		case hostcheck.ComposeIncompatible:
			return fmt.Sprintf(a.t("Docker API 版本不兼容。客户端请求 %s，服务端最高支持 %s。请升级 Docker Engine 或安装兼容的 Compose。", "Docker API mismatch. The client requested %s, but the server supports up to %s. Upgrade Docker Engine or install a compatible Compose version."), api.Requested, api.Maximum)
		}
	}
	return a.hostStatusLabel(status)
}

func (a *App) hostStatusLabel(status hostcheck.Status) string {
	switch status {
	case hostcheck.Ready:
		return a.t("连接成功，Docker 和 Compose 已就绪。", "Connected. Docker and Compose are ready.")
	case hostcheck.NetworkUnavailable:
		return a.t("无法连接 SSH 端口，请检查地址、端口和网络。", "Cannot reach the SSH port. Check the address, port, and network.")
	case hostcheck.ProxyUnavailable:
		return a.t("代理连接失败，请检查代理地址、端口和网络。", "Proxy connection failed. Check the proxy address, port, and network.")
	case hostcheck.ProxyCredential:
		return a.t("代理认证失败，请检查代理用户名和密码。", "Proxy authentication failed. Check the proxy username and password.")
	case hostcheck.JumpFingerprint:
		return a.t("跳板指纹未确认或已变化。请先测试跳板主机。", "A jump host fingerprint is unverified or changed. Test that host first.")
	case hostcheck.JumpCredential:
		return a.t("跳板认证失败，请检查跳板主机的凭据。", "Jump host authentication failed. Check the jump host credentials.")
	case hostcheck.JumpUnavailable:
		return a.t("无法通过 SSH 跳板连接，请检查跳板顺序和网络。", "Could not connect through the SSH jump hosts. Check their order and the network.")
	case hostcheck.InvalidCredential:
		return a.t("SSH 认证失败，请检查凭据或认证设置。", "SSH authentication failed. Check the credentials and authentication settings.")
	case hostcheck.DockerMissing:
		return a.t("SSH 已连接，远端未安装 Docker。", "SSH connected. Docker is not installed on the host.")
	case hostcheck.DockerDenied:
		return a.t("SSH 已连接，当前用户无权访问 Docker。", "SSH connected. The current user cannot access Docker.")
	case hostcheck.DockerUnavailable:
		return a.t("SSH 已连接，无法访问远端 Docker 服务。", "SSH connected. The Docker service is unavailable.")
	case hostcheck.ComposeUnavailable:
		return a.t("Docker 已连接，远端 Compose 不可用。", "Docker is reachable. Compose is unavailable.")
	case hostcheck.ComposeIncompatible:
		return a.t("Docker API 版本不兼容，请升级 Docker Engine 或安装兼容的 Compose。", "Docker API mismatch. Upgrade Docker Engine or install a compatible Compose version.")
	default:
		return a.t("SSH 检测失败，请检查服务和连接设置。", "SSH check failed. Check the server and connection settings.")
	}
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)

func (f *hostForm) snapshot() (localstate.Host, bool) {
	if f.testOnly {
		return f.record, true
	}
	address := strings.ToLower(strings.TrimSpace(f.address.Get()))
	port, err := strconv.Atoi(strings.TrimSpace(f.port.Get()))
	user := strings.TrimSpace(f.user.Get())
	if err != nil || port < 1 || port > 65535 || user == "" || strings.ContainsAny(user, "\x00\r\n\t ") || !validHostAddress(address) {
		return localstate.Host{}, false
	}
	name := strings.TrimSpace(f.name.Get())
	if name == "" {
		name = address
	}
	endpoint := hostcheck.Endpoint{Address: address, Port: port, User: user}
	host := localstate.Host{ID: f.record.ID, Endpoint: endpoint, Name: name, Group: strings.TrimSpace(f.group.Get()), Note: f.note.Get(), Auth: f.auth.Get()}
	if !f.setProxySnapshot(&host) {
		return localstate.Host{}, false
	}
	if endpoint == f.record.Endpoint {
		if sameHostProxy(host, f.record) && host.JumpIDs == f.record.JumpIDs {
			host.Fingerprint = f.record.Fingerprint
		}
		if host.Auth == f.record.Auth {
			host.CredentialRef = f.record.CredentialRef
		}
	}
	if endpoint == f.testedEndpoint && f.trusted != "" {
		host.Fingerprint = f.trusted
	}
	return host, true
}

func (f *hostForm) canKeepPassword() bool {
	host, ok := f.snapshot()
	return ok && host.CredentialRef != ""
}

func (a *App) releaseWorkInProgress() bool {
	return a.mcp.working.Get() || a.backupRestoring.Get() || a.release.busy.Get() || a.release.verifying.Get() != 0 || a.maintenanceBusy.Get() || a.containerBusy.Get()
}

func validHostAddress(address string) bool {
	if net.ParseIP(address) != nil {
		return true
	}
	if len(address) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(address, "."), ".") {
		if len(label) > 63 || !hostName.MatchString(label) {
			return false
		}
	}
	return true
}

func (a *App) testHost(form *hostForm) {
	host, ok := form.snapshot()
	if !ok {
		form.message.Set("invalid")
		return
	}
	if !a.validateHostJump(form, host) {
		return
	}
	a.runHostCheck(form, host)
}

func (a *App) runHostCheck(form *hostForm, host localstate.Host) {
	form.pending.Set(nil)
	form.message.Set("")
	form.result.Set(hostcheck.Result{})
	form.busy.Set(true)
	form.operation.Set("test")
	password := form.password.Get()
	key := form.copyKeyDraft()
	proxyPassword := form.proxyPassword.Get()
	go func() {
		defer clear(key.Key)
		auth, authErr := hostAuth(host, password, key)
		message := ""
		if authErr != nil {
			message = hostCredentialError(host.Auth)
		}
		var result hostcheck.Result
		var pending *hostcheck.FingerprintRequired
		if message == "" {
			checked, err := checkSSHHost(a.ctx, a.store, host, auth, proxyPassword)
			result = checked
			if err != nil && !errors.As(err, &pending) {
				message = "connection"
			}
		}
		at := time.Now()
		if form.testOnly && a.store != nil {
			if saveObservation(a.ctx, a.store, host, result.Status, at) != nil {
				message = "storage-failed"
			}
		}
		mygo.RunOnMain(func() {
			if form.testOnly {
				a.resourceScanGeneration.Set(a.resourceScanGeneration.Peek() + 1)
			}
			if a.hosts.form.Get() != form {
				form.clearCredentialDraft()
				form.proxyPassword.Set("")
				return
			}
			form.testedEndpoint = host.Endpoint
			form.trusted = host.Fingerprint
			form.result.Set(result)
			form.pending.Set(pending)
			form.message.Set(message)
			form.operation.Set("")
			form.busy.Set(false)
			if form.testOnly {
				checks := maps.Clone(a.hosts.checks.Get())
				checks[host.ID] = hostObservation{checkedAt: time.Now(), host: host, result: result, message: message, fingerprint: pending != nil}
				a.hosts.checks.Set(checks)
			}
		})
	}()
}

func hostAuth(host localstate.Host, draftPassword string, key hostKey) (ssh.AuthMethod, error) {
	switch host.Auth {
	case "none":
		return nil, nil
	case "password":
		if draftPassword != "" {
			return ssh.Password(draftPassword), nil
		}
		if host.CredentialRef != "" {
			secret, err := mygo.Secrets.Get(host.CredentialRef)
			defer clear(secret)
			if err == nil && len(secret) != 0 {
				return ssh.Password(string(secret)), nil
			}
		}
	case "key":
		if len(key.Key) != 0 {
			return key.auth()
		}
		if host.CredentialRef != "" {
			saved, err := loadHostKey(host.CredentialRef)
			defer clear(saved.Key)
			if err == nil {
				return saved.auth()
			}
		}
	}
	return nil, errors.New("SSH credentials unavailable")
}

func (a *App) trustHost(form *hostForm, key *hostcheck.FingerprintRequired) {
	host, ok := form.snapshot()
	if !ok || host.Endpoint != form.testedEndpoint {
		form.pending.Set(nil)
		form.message.Set("address-changed")
		return
	}
	host.Fingerprint = key.Observed
	if !form.testOnly {
		a.runHostCheck(form, host)
		return
	}
	if a.releaseWorkInProgress() {
		return
	}
	form.busy.Set(true)
	form.operation.Set("trust")
	store := a.store
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		err := store.SetHostFingerprint(ctx, host.ID, key.Expected, key.Observed)
		mygo.RunOnMain(func() {
			if err != nil {
				form.operation.Set("")
				form.busy.Set(false)
				form.message.Set("save")
				return
			}
			form.record = host
			a.updateHostEntry(host)
			if a.hosts.form.Get() == form {
				a.runHostCheck(form, host)
			}
		})
	}()
}

func (a *App) saveHost(form *hostForm) {
	if form.busy.Get() || form.testOnly || a.releaseWorkInProgress() {
		return
	}
	host, ok := form.snapshot()
	if !ok {
		form.message.Set("invalid")
		return
	}
	if !a.validateHostJump(form, host) {
		return
	}
	if form.duplicate && slices.ContainsFunc(a.hosts.entries.Get(), func(existing localstate.Host) bool {
		return existing.Endpoint == host.Endpoint
	}) {
		form.message.Set("duplicate-endpoint")
		return
	}
	password := form.password.Get()
	key := form.copyKeyDraft()
	proxyPassword := form.proxyPassword.Get()
	if host.Auth != "none" && password == "" && len(key.Key) == 0 && host.CredentialRef == "" {
		form.message.Set(hostCredentialError(host.Auth))
		return
	}
	form.busy.Set(true)
	form.operation.Set("save")
	store := a.store
	previous := form.record
	go func() {
		defer clear(key.Key)
		message := ""
		newRef := ""
		newProxyRef := ""
		if host.Auth == "password" && password != "" {
			newRef = "host-" + rand.Text()
			if err := mygo.Secrets.Set(newRef, []byte(password)); err != nil {
				message = "vault"
			} else {
				host.CredentialRef = newRef
			}
		}
		if host.Auth == "key" && len(key.Key) != 0 {
			if _, err := key.auth(); err != nil {
				message = "key-invalid"
			} else {
				ref, err := saveHostKey(key)
				if err != nil {
					message = "vault"
				} else {
					newRef, host.CredentialRef = ref, ref
				}
			}
		}
		if message == "" && host.ProxyKind != "" && proxyPassword != "" {
			ref := "host-proxy-" + rand.Text()
			if err := mygo.Secrets.Set(ref, []byte(proxyPassword)); err != nil {
				message = "vault"
			} else {
				newProxyRef, host.ProxyCredentialRef = ref, ref
			}
		}
		if message == "" {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			var err error
			if host.ID == 0 {
				host, err = store.AddHost(ctx, host)
				if err == nil && normalizedHostGroup(host.Group) != "" {
					allHosts, hErr := store.Hosts(ctx)
					allProjects, pErr := store.Projects(ctx)
					if hErr == nil && pErr == nil {
						targetGroup := normalizedHostGroup(host.Group)
						expected := groupHostIDs(allHosts, targetGroup)
						for _, p := range allProjects {
							if normalizedHostGroup(p.HostGroup) == targetGroup {
								_ = store.SaveProjectTargets(ctx, p.ID, expected)
							}
						}
					}
				}
			} else {
				err = store.UpdateHost(ctx, previous, host)
			}
			cancel()
			if err != nil {
				if errors.Is(err, localstate.ErrHostGroupInUse) {
					message = "group-in-use"
				} else {
					message = "save"
				}
			} else if previous.CredentialRef != host.CredentialRef || previous.ProxyCredentialRef != host.ProxyCredentialRef {
				cleanupCtx, stop := context.WithTimeout(a.ctx, 5*time.Second)
				removeQueuedHostCredentials(cleanupCtx, store, removeHostCredential)
				stop()
			}
		}
		if message != "" {
			for _, ref := range []string{newRef, newProxyRef} {
				if ref != "" {
					_ = removeHostCredential(ref)
				}
			}
		}
		mygo.RunOnMain(func() {
			form.operation.Set("")
			form.busy.Set(false)
			form.message.Set(message)
			if message == "" {
				form.clearCredentialDraft()
				form.proxyPassword.Set("")
				a.updateHostEntry(host)
				if a.hosts.form.Get() == form {
					a.hosts.form.Set(nil)
					a.notify(a.t("已保存主机 ", "Host saved · ")+host.Name, true)
				}
			}
		})
	}()
}

func (a *App) updateHostEntry(host localstate.Host) {
	if target := a.containerLog.Get(); target != nil && target.host.ID == host.ID && target.host != host {
		a.containerLog.Set(nil)
	}
	entries := slices.Clone(a.hosts.entries.Get())
	index := slices.IndexFunc(entries, func(existing localstate.Host) bool { return existing.ID == host.ID })
	if index < 0 {
		entries = append(entries, host)
		a.hosts.detailID.Set(host.ID)
	} else {
		entries[index] = host
	}
	a.hosts.entries.Set(entries)
	a.refreshReleaseLabels(entries)
}

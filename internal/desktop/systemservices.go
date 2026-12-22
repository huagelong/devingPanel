package desktop

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

var (
	errServiceSSH              = errors.New("service ssh connection failed")
	errServicePermissionDenied = errors.New("service control permission denied")
	errServiceLogDenied        = errors.New("service log permission denied")
)

type serviceRow struct{ name, state string }
type serviceOperation struct{ unit, action string }

var serviceFile = regexp.MustCompile(`^[A-Za-z][a-zA-Z0-9_.-]{0,119}\.service$`)

func managedServices(data string) []serviceRow {
	var rows []serviceRow
	for line := range strings.SplitSeq(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && serviceFile.MatchString(fields[0]) {
			rows = append(rows, serviceRow{fields[0], fields[1]})
		}
	}
	return rows
}

const listUnits = `command -v systemctl >/dev/null; test -d /run/systemd/system
for f in /etc/systemd/system/*.service; do
 test -f "$f" && test ! -L "$f" && grep -q '^Description=devingPanel ' "$f" || continue
 name=$(basename "$f")
 state=$(systemctl show --value -p ActiveState "$name")
 printf '%s %s\n' "$name" "$state"
done`

func runServiceSession(client *ssh.Client, args ...string) ([]byte, string, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, "", err
	}
	defer session.Close()
	var out containerLogTail
	var errOut containerLogTail
	session.Stdout = &out
	session.Stderr = &errOut
	err = session.Run(remoteShellCommand(args))
	return out.data, string(errOut.data), err
}

func classifyServiceLogError(err error, stderr string) error {
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "insufficient permissions") ||
		strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "access denied") ||
		strings.Contains(lower, "not seeing messages from other users and the system") {
		if err != nil {
			return fmt.Errorf("%w: %v", errServiceLogDenied, err)
		}
		return errServiceLogDenied
	}
	return err
}

func classifyServiceControlError(err error, stderr string) error {
	if err == nil {
		return nil
	}
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "access denied") ||
		strings.Contains(lower, "interactive authentication required") ||
		strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "authentication is required") ||
		strings.Contains(lower, "insufficient permissions") {
		return fmt.Errorf("%w: %v", errServicePermissionDenied, err)
	}
	var exitErr *ssh.ExitError
	if strings.TrimSpace(stderr) == "" && errors.As(err, &exitErr) && exitErr.ExitStatus() == 4 {
		return fmt.Errorf("%w: %v", errServicePermissionDenied, err)
	}
	return err
}

func serviceCommand(ctx context.Context, store *localstate.Store, h localstate.Host, name, action string) (string, error) {
	if store == nil || h.Fingerprint == "" || !slices.Contains([]string{"list", "logs", "stop", "start", "restart"}, action) || action != "list" && !serviceFile.MatchString(name) {
		return "", errors.New("invalid service request")
	}
	hosts, err := store.Hosts(ctx)
	if err != nil || !slices.Contains(hosts, h) {
		return "", errors.New("host changed")
	}
	auth, err := hostAuth(h, "", hostKey{})
	if err != nil {
		return "", err
	}
	client, closeConn, _, err := connectSSHHost(ctx, store, h, h.Fingerprint, auth)
	if err != nil || client == nil {
		return "", errServiceSSH
	}
	defer closeConn()
	return runServiceCommand(client, name, action)
}

func runServiceCommand(client *ssh.Client, name, action string) (string, error) {
	if action == "list" {
		data, err := remoteCommand(client, "sh", "-ec", listUnits)
		return string(data), err
	}
	if _, err := remoteCommand(client, "sh", "-ec", `f=/etc/systemd/system/$1;test ! -L "$f";grep -q '^Description=devingPanel ' "$f";test "$(systemctl show --value -p FragmentPath "$1")" = "$f"`, "check", name); err != nil {
		return "", err
	}
	if action == "logs" {
		stdout, stderr, err := runServiceSession(client, "env", "LC_ALL=C", "journalctl", "--system", "--no-pager", "--quiet", "-n", "100", "-u", name)
		if err = classifyServiceLogError(err, stderr); err != nil {
			return "", err
		}
		return filteredBuildText(stdout, nil), nil
	}
	_, stderr, err := runServiceSession(client, "env", "LC_ALL=C", "systemctl", "--no-ask-password", action, name)
	return "", classifyServiceControlError(err, stderr)
}

func (a *App) serviceControlErrorMessage(unit string, err error) string {
	switch {
	case errors.Is(err, errServicePermissionDenied):
		return unit + " · " + a.t("当前 SSH 账号无权控制系统服务，请使用 root 账号或配置 systemd 权限。", "This SSH user cannot control system services. Use root or grant systemd permissions.")
	case errors.Is(err, errServiceSSH):
		return unit + " · " + a.t("SSH 连接失败，请检查主机连接。", "SSH connection failed. Check host connectivity.")
	default:
		return unit + " · " + a.t("操作失败，请检查服务状态或日志。", "Operation failed. Check service status or logs.")
	}
}

func (a *App) serviceState(state string) string {
	switch state {
	case "active":
		return a.t("运行中", "Active")
	case "inactive":
		return a.t("已停止", "Inactive")
	case "failed":
		return a.t("运行失败", "Failed")
	case "activating":
		return a.t("启动中", "Starting")
	case "deactivating":
		return a.t("停止中", "Stopping")
	case "reloading":
		return a.t("重新加载中", "Reloading")
	default:
		return state
	}
}

func (a *App) systemServices(h localstate.Host) {
	running := ui.NewSignal(serviceOperation{})
	refresh := ui.NewSignal(0)
	rows := ui.NewSignalFunc([]serviceRow{}, nil)
	loading := ui.NewSignal(true)
	failed := ui.NewSignal(false)
	view, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(func() {
		cancel()
		a.hosts.serviceLog.Set(nil)
	})
	ui.WatchFunc(refresh.Get, func(_, _ int) {
		ctx, stop := context.WithTimeout(view, 20*time.Second)
		ui.OnCleanup(stop)
		loading.Set(true)
		store := a.store
		go func() {
			data, err := serviceCommand(ctx, store, h, "", "list")
			mygo.RunOnMain(func() {
				if ctx.Err() == context.Canceled {
					return
				}
				rows.Set(managedServices(data))
				failed.Set(err != nil)
				loading.Set(false)
			})
		}()
	}, nil)
	run := func(unit, action, label string) {
		if a.releaseWorkInProgress() {
			return
		}
		if action == "logs" {
			a.hosts.serviceLog.Set(nil)
		}
		a.containerBusy.Set(true)
		store := a.store
		opts := mygo.MessageOptions{Title: label, Message: environmentHostLabel(h) + "\n" + unit, Buttons: []string{a.t("取消", "Cancel"), label}, CancelButton: 0, DefaultButton: 0}
		go func() {
			if action != "logs" {
				reply, err := a.confirmAction(opts, action)
				if err != nil || reply.Button != 1 || view.Err() != nil {
					mygo.RunOnMain(func() { a.containerBusy.Set(false) })
					return
				}
			}
			mygo.RunOnMain(func() { running.Set(serviceOperation{unit, action}) })
			parent, timeout := a.ctx, 2*time.Minute
			if action == "logs" {
				parent, timeout = view, serviceLogTimeout
			}
			ctx, done := context.WithTimeout(parent, timeout)
			defer done()
			text, err := serviceCommand(ctx, store, h, unit, action)
			mygo.RunOnMain(func() {
				running.Set(serviceOperation{})
				a.containerBusy.Set(false)
				if action == "logs" {
					if view.Err() == nil {
						if err != nil {
							text = ""
							a.notifyServiceLogFailure(unit, err)
						}
						a.hosts.serviceLog.Set(&serviceLogTarget{host: h, unit: unit, body: text, failed: err != nil, denied: errors.Is(err, errServiceLogDenied)})
					}
					return
				}
				if err != nil {
					a.notify(a.serviceControlErrorMessage(unit, err), false)
					return
				}
				a.notify(label+" · "+unit, true)
				if view.Err() == nil {
					refresh.Set(refresh.Get() + 1)
				}
			})
		}()
	}
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(a.t("由 devingPanel 安装的服务", "Services installed by devingPanel")).Style(s.Grow(1), s.BreakAll(true))
		a.secondaryIcon("refresh", "刷新服务", "Refresh services").Disabled(func() bool {
			return loading.Get() || running.Get().unit != ""
		}).OnClick(func() { refresh.Set(refresh.Get() + 1) })
	})
	ui.Dynamic(func() {
		if loading.Get() {
			a.loadingLine(func() string { return a.t("正在读取服务", "Loading services") })
			return
		}
		if failed.Get() {
			a.notice("无法读取服务，请检查 SSH 和 systemd。", "Check SSH and systemd to load services.")
			return
		}
		if len(rows.Get()) == 0 {
			a.notice("此主机还没有托管服务。", "No managed services on this host.")
			return
		}
		for _, item := range rows.Get() {
			ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(8), s.Padding(8, 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(120), s.Gap(4)).Children(func() {
					ui.Text(item.name).Style(s.BreakAll(true))
					ui.Text(func() string { return a.serviceState(item.state) }).Style(muted)
				})
				a.serviceActions(item, running, run)
			})
		}
	})
}

func (a *App) serviceActions(item serviceRow, running *ui.Signal[serviceOperation], run func(string, string, string)) {
	for _, op := range []struct{ action, label, working string }{
		{"start", a.t("启动", "Start"), a.t("启动中", "Starting")},
		{"stop", a.t("停止", "Stop"), a.t("停止中", "Stopping")},
		{"restart", a.t("重启", "Restart"), a.t("重启中", "Restarting")},
		{"logs", a.t("日志", "Logs"), a.t("正在读取日志", "Loading logs")},
	} {
		if op.action == "start" && item.state == "active" || op.action == "stop" && item.state == "inactive" {
			continue
		}
		target := serviceOperation{item.name, op.action}
		visible := delayedBusy(func() bool { return running.Get() == target })
		label := func() string {
			if visible() {
				return op.working
			}
			return op.label
		}
		ui.Button("").Label(label).Disabled(a.releaseWorkInProgress).Style(s.Dynamic(func() s.Attr {
			if visible() {
				return s.Disabled(s.Opacity(1))
			}
			return s.Of()
		})).OnClick(func() {
			run(item.name, op.action, op.label)
		}).Children(func() {
			// 原文字占位，等待图标不会改变按钮宽度或挤动相邻操作。
			ui.Text(op.label).Style(s.Dynamic(func() s.Attr {
				if visible() {
					return s.Opacity(0)
				}
				return s.Of()
			}))
			ui.Show(visible, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Dynamic(func() { loadingIndicator(label, a.theme.Get().Text) })
				})
			})
		})
	}
}

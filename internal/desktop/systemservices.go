package desktop

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type serviceRow struct{ name, state string }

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
		return "", errors.New("ssh")
	}
	defer closeConn()
	if action == "list" {
		data, err := remoteCommand(client, "sh", "-ec", listUnits)
		return string(data), err
	}
	if _, err := remoteCommand(client, "sh", "-ec", `f=/etc/systemd/system/$1;test ! -L "$f";grep -q '^Description=devingPanel ' "$f";test "$(systemctl show --value -p FragmentPath "$1")" = "$f"`, "check", name); err != nil {
		return "", err
	}
	if action == "logs" {
		session, err := client.NewSession()
		if err != nil {
			return "", err
		}
		defer session.Close()
		var tail containerLogTail
		session.Stdout = &tail
		err = session.Run(remoteShellCommand([]string{"journalctl", "--no-pager", "-n", "100", "-u", name}))
		return filteredBuildText(tail.data, nil), err
	}
	_, err = remoteCommand(client, "systemctl", action, name)
	return "", err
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
	refresh := ui.NewSignal(0)
	rows := ui.NewSignalFunc([]serviceRow{}, nil)
	loading := ui.NewSignal(true)
	failed := ui.NewSignal(false)
	logs := ui.NewSignal("")
	view, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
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
			ctx, done := context.WithTimeout(a.ctx, 2*time.Minute)
			defer done()
			text, err := serviceCommand(ctx, store, h, unit, action)
			mygo.RunOnMain(func() {
				a.containerBusy.Set(false)
				if err != nil {
					a.notify(unit+" · "+a.t("操作失败，请检查 SSH 和服务权限。", "Check SSH and service permissions."), false)
					return
				}
				if action != "logs" {
					a.notify(label+" · "+unit, true)
				}
				if view.Err() != nil {
					return
				}
				if action == "logs" {
					logs.Set(unit + "\n" + text)
				} else {
					refresh.Set(refresh.Get() + 1)
				}
			})
		}()
	}
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(a.t("由 devingPanel 安装的服务", "Services installed by devingPanel")).Style(s.Grow(1), s.BreakAll(true))
		a.secondaryIcon("refresh", "刷新服务", "Refresh services").Disabled(loading).OnClick(func() { refresh.Set(refresh.Get() + 1) })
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
				for _, op := range [][3]string{{"start", "启动", "Start"}, {"stop", "停止", "Stop"}, {"restart", "重启", "Restart"}, {"logs", "日志", "Logs"}} {
					if op[0] == "start" && item.state == "active" || op[0] == "stop" && item.state == "inactive" {
						continue
					}
					label := a.t(op[1], op[2])
					ui.Button(label).Disabled(a.releaseWorkInProgress).OnClick(func() { run(item.name, op[0], label) })
				}
			})
		}
	})
	ui.Show(func() bool { return logs.Get() != "" }, func() {
		a.secondaryIcon("close", "关闭日志", "Close logs").OnClick(func() { logs.Set("") })
		ui.ScrollView().Style(s.Height(260), s.Padding(12), s.Background(s.Palette.Surface)).Children(func() { ui.Text(logs.Get).Selectable().Style(s.Font("monospace"), s.BreakAll(true)) })
	})
}

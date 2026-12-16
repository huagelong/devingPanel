package desktop

import (
	"context"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

const jumpMode = "jump"

func hostConnectionMode(host localstate.Host) string {
	if host.JumpIDs != "" {
		return jumpMode
	}
	return host.ProxyKind
}

func (a *App) validateHostJump(form *hostForm, host localstate.Host) bool {
	if form.proxyKind.Get() != jumpMode {
		return true
	}
	chain, ok := orderedJumpHosts(host, a.hosts.entries.Get())
	if !ok || len(chain) == 0 {
		form.message.Set("invalid-jump")
		return false
	}
	return true
}

func orderedJumpHosts(target localstate.Host, hosts []localstate.Host) ([]localstate.Host, bool) {
	seen := map[int64]bool{target.ID: true}
	addresses := map[hostcheck.Endpoint]bool{target.Endpoint: true}
	var chain []localstate.Host
	var visit func(string) bool
	visit = func(ids string) bool {
		if ids == "" {
			return true
		}
		for _, value := range strings.Split(ids, ",") {
			id, err := strconv.ParseInt(value, 10, 64)
			index := slices.IndexFunc(hosts, func(host localstate.Host) bool { return host.ID == id })
			if err != nil || seen[id] || index < 0 {
				return false
			}
			host := hosts[index]
			if addresses[host.Endpoint] {
				return false
			}
			seen[id], addresses[host.Endpoint] = true, true
			if !visit(host.JumpIDs) {
				return false
			}
			if host.ProxyKind != "" && len(chain) != 0 {
				return false
			}
			chain = append(chain, host)
		}
		return true
	}
	if !visit(target.JumpIDs) {
		return nil, false
	}
	return chain, true
}

func (a *App) hostJumpFields(form *hostForm) {
	ui.Dynamic(func() {
		hosts := a.hosts.entries.Get()
		ids := form.jumpIDs.Get()
		for index, value := range strings.Split(ids, ",") {
			if value == "" {
				break
			}
			label := a.t("主机已删除", "Host removed")
			for _, host := range hosts {
				if strconv.FormatInt(host.ID, 10) == value {
					label = environmentHostLabel(host)
					break
				}
			}
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Text(strconv.Itoa(index+1) + ". " + label)
				a.secondaryIcon("close", "移除跳板主机", "Remove jump host").
					Disabled(form.busy).OnClick(func() {
					items := strings.Split(form.jumpIDs.Get(), ",")
					form.jumpIDs.Set(strings.Join(slices.Delete(items, index, index+1), ","))
				})
			})
		}
		if len(hosts) > hostPickerThreshold {
			options := []string{}
			values := map[string]string{}
			bound := strings.Split(ids, ",")
			for _, host := range hosts {
				value := strconv.FormatInt(host.ID, 10)
				if host.ID == form.record.ID || slices.Contains(bound, value) {
					continue
				}
				label := environmentHostLabel(host) + " · " + a.hostGroupLabel(host.Group) + " · #" + value
				options = append(options, label)
				values[label] = value
			}
			choice := ui.NewSignal("")
			label := a.t("添加跳板主机", "Add jump host")
			ui.Combobox(choice, options).Placeholder(label).Label(label).Disabled(func() bool { return form.busy.Get() || len(options) == 0 }).OnChange(func() {
				value := values[choice.Peek()]
				if value != "" {
					form.jumpIDs.Set(strings.TrimPrefix(ids+","+value, ","))
				}
			})
			return
		}
		a.secondaryIcon("plus", "添加跳板主机", "Add jump host").
			Disabled(form.busy).Style(s.AlignSelf(s.Start)).PopoverMenuButton(func(menu *ui.Menu) {
			for _, host := range hosts {
				value := strconv.FormatInt(host.ID, 10)
				if host.ID == form.record.ID || slices.Contains(strings.Split(ids, ","), value) {
					continue
				}
				menu.Item(environmentHostLabel(host)).OnClick(func() {
					if ids != "" {
						value = ids + "," + value
					}
					form.jumpIDs.Set(value)
				})
			}
		})
	})
}

func readJumpHosts(ctx context.Context, store *localstate.Store, target localstate.Host) ([]localstate.Host, bool) {
	if target.JumpIDs == "" {
		return nil, true
	}
	hosts, err := store.Hosts(ctx)
	if err != nil {
		return nil, false
	}
	return orderedJumpHosts(target, hosts)
}

func jumpRoute(chain []localstate.Host) ([]hostcheck.Jump, []hostcheck.Proxy, hostcheck.Status) {
	proxy, ok := hostProxyRoute(chain[0], "")
	if !ok {
		return nil, nil, hostcheck.JumpCredential
	}
	jumps := make([]hostcheck.Jump, 0, len(chain))
	for _, host := range chain {
		if host.Fingerprint == "" {
			return nil, nil, hostcheck.JumpFingerprint
		}
		auth, err := hostAuth(host, "", hostKey{})
		if err != nil {
			return nil, nil, hostcheck.JumpCredential
		}
		jumps = append(jumps, hostcheck.Jump{Endpoint: host.Endpoint, Fingerprint: host.Fingerprint, Auth: auth})
	}
	return jumps, proxy, hostcheck.Ready
}

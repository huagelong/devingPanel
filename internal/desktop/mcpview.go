package desktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func mcpClientConfig(client, token string) string {
	if client == "Codex" {
		return fmt.Sprintf("[mcp_servers.devingPanel]\nurl = %q\nhttp_headers = { Authorization = %q }\n", mcpURL, "Bearer "+token)
	}
	return fmt.Sprintf(`{"type":"http","url":%q,"headers":{"Authorization":%q}}`, mcpURL, "Bearer "+token)
}

func (a *App) toggleMCP() {
	if a.mcp.changing.Get() || a.store == nil {
		return
	}
	enable := a.mcp.server.Get() == nil && !a.mcp.failed.Get()
	a.mcp.changing.Set(true)
	store := a.store
	if !enable {
		a.stopMCP()
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		old, err := store.MCPTokenRef(ctx)
		var token, ref string
		if enable && err == nil {
			token, ref = rand.Text()+rand.Text(), "mcp-"+rand.Text()
			err = mygo.Secrets.Set(ref, []byte(token))
		}
		if err == nil {
			err = store.SetMCPTokenRef(ctx, ref)
		}
		if err == nil && strings.HasPrefix(old, "mcp-") {
			_ = mygo.Secrets.Delete(old)
		}
		if err != nil && ref != "" {
			_ = mygo.Secrets.Delete(ref)
		}
		mygo.RunOnMain(func() {
			a.mcp.changing.Set(false)
			if err != nil {
				a.mcp.failed.Set(true)
				a.notify(a.t("无法保存 MCP 设置。请检查本机数据库和系统凭据管理器。", "Could not save MCP settings. Check the local database and system credential manager."), false)
			} else if enable {
				if a.startMCP(token) != nil {
					a.mcp.failed.Set(true)
					a.notify(a.t("无法监听本机端口 19746。请关闭占用该端口的程序，停用 MCP 后重新启用。", "Cannot listen on port 19746. Free the port, then turn MCP off and on again."), false)
				} else {
					a.notify(a.t("MCP 已启用。", "MCP enabled."), true)
				}
			} else {
				a.notify(a.t("MCP 已停用，旧连接令牌已失效。", "MCP disabled. The old token is no longer valid."), true)
			}
		})
	}()
}

func (a *App) mcpSettings() {
	locked := func() bool { return a.settingsLocked() || a.mcp.changing.Get() || a.store == nil }
	ui.Column().Style(panel).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(func() string { return a.t("MCP 本机连接", "Local MCP connection") }).Style(section, s.Grow(1))
			a.actionButton(ui.Button(""), "save", func() string {
				if a.mcp.server.Get() != nil || a.mcp.failed.Get() {
					return a.t("停用 MCP", "Disable MCP")
				}
				return a.t("启用 MCP", "Enable MCP")
			}, func() string { return a.t("正在保存", "Saving") }, a.mcp.changing, a.toggleMCP).Disabled(locked)
		})
		ui.Text(func() string {
			if a.mcp.failed.Get() {
				return a.t("连接不可用。请检查系统凭据和端口 19746，停用后重新启用。", "Connection unavailable. Check credentials and port 19746, then disable and re-enable MCP.")
			}
			if a.mcp.server.Get() != nil {
				return mcpURL
			}
			return a.t("已停用。启用后，仅本机持有令牌的 AI 工具可以连接。", "Off. When enabled, only local AI tools with the token can connect.")
		}).Style(muted, s.BreakAll(true))
		ui.Show(func() bool { return a.mcp.server.Get() != nil }, func() {
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				for _, client := range []string{"Codex", "Claude Code"} {
					a.namedAction(ui.Button(""), "copy", func() string { return fmt.Sprintf(a.t("复制 %s 配置", "Copy %s config"), client) }).Disabled(locked).OnClick(func() {
						server := a.mcp.server.Get()
						if server == nil {
							return
						}
						if mygo.Clipboard.Write(transfer.TextData(mcpClientConfig(client, server.token))) != nil {
							a.notify(a.t("复制失败，请检查剪贴板。", "Could not copy. Check your clipboard."), false)
						} else {
							a.notify(a.t("配置已复制，含访问令牌。请只粘贴到本机客户端。", "Copied with access token. Paste only in your local client."), true)
						}
					})
				}
			})
			ui.Text(func() string {
				return a.t("配置含令牌，所有客户端共用下方权限。请勿粘贴到聊天中或提交到仓库。锁屏后拒绝新请求，已受理的任务继续执行。", "The config contains a token. Clients share the permissions below. Keep it out of chats and repositories. Locking blocks new requests. Accepted tasks continue.")
			}).Style(muted)
		})
	})
	a.mcpPermissions(locked)
}

type mcpRow struct {
	target   mcpTarget
	label    string
	grant    localstate.MCPGrant
	snapshot mcpSnapshot
}

func readMCPRows(ctx context.Context, store *localstate.Store) ([]mcpRow, error) {
	projects, err := store.Projects(ctx)
	if err != nil {
		return nil, err
	}
	hosts, err := store.Hosts(ctx)
	if err != nil {
		return nil, err
	}
	grants, err := store.MCPGrants(ctx)
	if err != nil {
		return nil, err
	}
	var rows []mcpRow
	for _, project := range projects {
		ids, err := store.ProjectTargets(ctx, project.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			t := mcpTarget{project.ID, id}
			v, readErr := readMCPSnapshot(ctx, store, t)
			label := fmt.Sprintf("#%d %s", project.ID, projectName(projectSummary{Project: project, name: v.manifest.Name}))
			for _, h := range hosts {
				if h.ID == id {
					label += fmt.Sprintf(" → #%d %s", id, environmentHostLabel(h))
				}
			}
			g := mcpGrantFor(grants, t)
			if g.Permissions != 0 {
				switch checkMCPGrant(ctx, store, g, v, readErr) {
				case errMCPStorage:
					return nil, errMCPStorage
				case errMCPChanged:
					g.Digest = ""
				}
			}
			rows = append(rows, mcpRow{t, label, g, v})
		}
	}
	return rows, ctx.Err()
}

func (a *App) mcpPermissions(locked func() bool) {
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	store := a.store
	rows := ui.NewSignalFunc([]mcpRow{}, nil)
	loading, failed := ui.NewSignal(false), ui.NewSignal(false)
	load := func() {
		if store == nil || loading.Peek() {
			return
		}
		loading.Set(true)
		go func() {
			items, err := readMCPRows(ctx, store)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				loading.Set(false)
				failed.Set(err != nil)
				rows.Set(items)
			})
		}()
	}
	ui.OnCleanup(ui.Current().After(0, load))
	disabled := func() bool {
		return locked() || loading.Get() || a.releaseWorkInProgress() || a.unsavedProject() || a.projects.busy.Get()
	}
	save := func(row mcpRow, permissions int64) {
		if disabled() {
			return
		}
		a.mcp.changing.Set(true)
		go func() {
			request, stop := context.WithTimeout(a.ctx, 15*time.Second)
			defer stop()
			grant := row.grant
			grant.Permissions = permissions
			var err error
			if permissions != 0 {
				var latest mcpSnapshot
				latest, err = readMCPSnapshot(request, store, row.target)
				if err == nil && latest.digest != row.snapshot.digest {
					err = errMCPChanged
				}
				grant.Digest = latest.digest
			}
			if err == nil {
				err = store.SaveMCPGrant(request, grant)
			}
			mygo.RunOnMain(func() {
				a.mcp.changing.Set(false)
				if ctx.Err() != nil {
					return
				}
				load()
				if err != nil {
					a.notify(a.t("授权未保存。请刷新并核对项目配置和主机。", "Permissions not saved. Refresh and check the project and host."), false)
				} else if permissions == 0 {
					a.notify(a.t("已撤销该主机的项目授权。", "Access revoked for this project and host."), true)
				} else {
					a.notify(a.t("已按当前配置授权。", "Authorized for the current configuration."), true)
				}
			})
		}()
	}
	ui.Column().Style(panel).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(func() string { return a.t("项目与主机权限", "Project and host permissions") }).Style(section, s.Grow(1), s.MinWidth(0))
			a.toolIcon("refresh", "刷新权限", "Refresh permissions").Disabled(func() bool { return loading.Get() || locked() }).OnClick(load)
		})
		ui.Text(func() string {
			return a.t("授权后，AI 可直接执行勾选的操作。构建命令会在本机运行，也可能调用源码中的脚本。只授权你信任的项目。", "AI can run selected operations without further approval. Builds run locally and may execute scripts from the source tree. Only authorize trusted projects.")
		}).Style(muted)
		ui.Show(delayedBusy(loading.Get), func() { a.loadingLine(func() string { return a.t("正在核对配置", "Checking configuration") }) })
		ui.Show(func() bool { return !loading.Get() && len(rows.Get()) == 0 }, func() {
			ui.Text(func() string {
				if failed.Get() {
					return a.t("权限读取失败，请刷新重试。", "Could not load permissions. Refresh to retry.")
				}
				return a.t("请先在项目中绑定主机。", "Bind a host to a project first.")
			}).Style(muted)
		})
		ui.Dynamic(func() {
			for _, row := range rows.Get() {
				a.mcpPermissionRow(row, disabled, func(bits int64) { save(row, bits) })
			}
		})
	})
}

func (a *App) mcpPermissionRow(row mcpRow, disabled func() bool, save func(int64)) {
	v, g := row.snapshot, row.grant
	ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
	ui.Text(func() string {
		if a.compact.Get() {
			return strings.Replace(row.label, " → ", "\n→ ", 1)
		}
		return row.label
	}).Style(s.FontWeight(s.Semibold), s.BreakAll(true))
	ui.Text(func() string {
		if v.digest == "" {
			return a.t("不可授权。请检查项目配置、变量和 SSH 指纹。", "Unavailable. Check configuration, variables and SSH fingerprints.")
		}
		if g.Permissions == 0 {
			return a.t("尚未授权", "No access")
		}
		if v.digest != g.Digest {
			return a.t("配置已变化，旧授权不可用。请核对后重新授权。", "Configuration changed. Review and authorize again.")
		}
		return a.t("已授权，配置一致", "Authorized. Configuration matches.")
	}).Style(muted)
	options := []struct {
		bit    int64
		zh, en string
	}{{mcpRead, "查询", "Read"}, {mcpDeploy, "发布", "Deploy"}, {mcpRollback, "回滚", "Roll back"}, {mcpService, "服务控制", "Control services"}}
	checks := make([]*ui.Signal[bool], len(options))
	for i, item := range options {
		checks[i] = ui.NewSignal(g.Permissions&item.bit != 0)
	}
	selected := func() int64 {
		var bits int64
		for i, item := range options {
			if checks[i].Get() {
				bits |= item.bit
			}
		}
		return bits
	}
	ui.DynamicOn(a.english.Get, func(bool) {
		ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
			for i, item := range options {
				ui.Checkbox(checks[i], a.t(item.zh, item.en)).Disabled(func() bool { return disabled() || v.digest == "" })
			}
		})
	})
	ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
		a.namedAction(ui.PrimaryButton(""), "check", func() string {
			if g.Permissions != 0 && g.Digest != v.digest {
				return a.t("重新授权", "Reauthorize")
			}
			return a.t("保存授权", "Save permissions")
		}).Disabled(func() bool {
			return disabled() || v.digest == "" || selected() == 0 || selected() == g.Permissions && g.Digest == v.digest
		}).OnClick(func() {
			bits := selected()
			detail := v.project.Directory
			for _, c := range v.manifest.Components {
				detail += "\n" + c.Name + " → " + c.Directory
				if c.Service() {
					detail += " · " + c.Unit + ".service"
				}
				if bits&mcpDeploy != 0 {
					detail += "\n" + c.Command
				}
			}
			for _, build := range v.manifest.Builds {
				detail += "\n" + build.Dockerfile + " → " + build.Image
			}
			for _, file := range v.manifest.Deploy.Compose.Files {
				detail += "\n" + file
			}
			var names []string
			for _, item := range options {
				if bits&item.bit != 0 {
					names = append(names, a.t(item.zh, item.en))
				}
			}
			a.showConfirmation(mygo.MessageOptions{Title: a.t("确认 MCP 授权", "Confirm MCP permissions"), Message: row.label + "\n" + strings.Join(names, " · "), Detail: detail + "\n\n" + a.t("AI 将直接执行以上操作。配置变化后需要重新授权，源码和脚本变化不会使授权失效。", "AI can perform these operations directly. Configuration changes require new approval. Source and script changes do not."), Buttons: []string{a.t("取消", "Cancel"), a.t("确认授权", "Authorize")}, DestructiveButtons: []int{1}}, []string{"check"}, func(i int) {
				if i == 1 {
					save(bits)
				}
			})
		})
		if g.Permissions != 0 {
			a.namedAction(ui.Button(""), "delete", func() string { return a.t("撤销授权", "Revoke") }).Disabled(disabled).OnClick(func() { save(0) })
		}
	})
}

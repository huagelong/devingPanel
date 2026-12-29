package desktop

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) registrySettings() {
	ctx, cancel := context.WithCancel(a.ctx)
	store := a.store
	ui.OnCleanup(cancel)
	address, username, token := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	busy, loaded := ui.NewSignal(false), ui.NewSignal(false)
	operation := ui.NewSignal("load")
	message := ui.NewSignal("")
	saved := ui.NewSignal(localstate.RegistrySettings{})
	remove := ui.NewSignal(false)
	ui.OnCleanup(func() { token.Set("") })
	run := func(job func(context.Context) error, finish func(error)) {
		busy.Set(true)
		message.Set("")
		go func() {
			request, stop := context.WithTimeout(ctx, 30*time.Second)
			defer stop()
			err := job(request)
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					busy.Set(false)
					finish(err)
				}
			})
		}()
	}
	load := func() {
		if store == nil {
			return
		}
		var config localstate.RegistrySettings
		run(func(request context.Context) error {
			var err error
			config, err = store.RegistrySettings(request)
			return err
		}, func(err error) {
			if err != nil {
				message.Set(a.t("无法读取仓库配置。", "Could not load registry settings."))
				return
			}
			address.Set(config.Address)
			username.Set(config.Username)
			saved.Set(config)
			loaded.Set(true)
		})
	}
	load()
	locked := func() bool { return busy.Get() || !loaded.Get() || a.settingsLocked() || a.releaseWorkInProgress() }
	dirty := func() bool {
		return address.Get() != saved.Get().Address || username.Get() != saved.Get().Username || token.Get() != ""
	}
	save := func(action string) {
		if locked() {
			return
		}
		old := saved.Peek()
		config := old
		typed := token.Peek()
		if action == "test" || action == "save" {
			var err error
			config.Address, err = registryAddress(address.Peek())
			config.Username = strings.TrimSpace(username.Peek())
			if err != nil {
				message.Set(a.t("请输入 HTTPS 仓库域名，可包含端口。", "Enter an HTTPS registry host with an optional port."))
				return
			}
		}
		switch action {
		case "remove":
			config = localstate.RegistrySettings{}
		case "toggle":
			config.Enabled = !old.Enabled
		}
		operation.Set(action)
		run(func(request context.Context) error {
			if action == "test" || action == "save" {
				secret := []byte(typed)
				if len(secret) == 0 {
					if config.Address != old.Address || config.Username != old.Username || old.CredentialRef == "" {
						return errRegistryConfig
					}
					var err error
					secret, err = mygo.Secrets.Get(old.CredentialRef)
					if err != nil {
						return err
					}
				}
				defer clear(secret)
				if action == "test" {
					return testRegistry(request, store, config, secret)
				}
				validated, err := registryDockerConfig(config, secret)
				clear(validated)
				if err != nil {
					return err
				}
				if typed != "" {
					config.CredentialRef = "container-registry-ref-" + rand.Text()
					if err := mygo.Secrets.Set(config.CredentialRef, secret); err != nil {
						return err
					}
				}
			}
			if err := store.SaveRegistrySettings(request, config, old); err != nil {
				if config.CredentialRef != "" && config.CredentialRef != old.CredentialRef {
					_ = mygo.Secrets.Delete(config.CredentialRef)
				}
				return err
			}
			removeQueuedHostCredentials(request, store, removeHostCredential)
			return nil
		}, func(err error) {
			if err != nil {
				a.notify(a.t("仓库操作失败。请检查配置、凭据和进行中的发布。", "Registry operation failed. Check settings, credentials, and active releases."), false)
				return
			}
			if action == "test" {
				a.notify(a.t("镜像仓库登录成功。", "Registry login succeeded."), true)
				return
			}
			if action != "toggle" {
				address.Set(config.Address)
				username.Set(config.Username)
				token.Set("")
			}
			saved.Set(config)
			a.notify(a.t("镜像仓库设置已保存。", "Registry settings saved."), true)
		})
	}
	ui.Column().Style(panel, s.Gap(12)).Children(func() {
		ui.Text(func() string { return a.t("镜像仓库（可选）", "Image registry (optional)") }).Style(section)
		ui.Text(func() string {
			return a.t("开启后由客户端推送镜像，目标主机拉取镜像。", "When enabled, the app pushes images and target hosts pull them.")
		}).Style(muted, settingsDivider)
		field := func(label func() string, value *ui.Signal[string], masked bool) {
			ui.Column().Style(s.Gap(6), s.Width(s.Fill), s.MaxWidth(640)).Children(func() {
				ui.Text(label)
				placeholder := func() string {
					if value == address {
						return "registry.example.com"
					}
					if !masked {
						return ""
					}
					config := saved.Get()
					if config.CredentialRef != "" && config.Address == address.Get() && config.Username == username.Get() {
						return a.t("已保存，留空沿用", "Saved. Leave blank to reuse.")
					}
					return a.t("请输入访问令牌", "Enter an access token")
				}
				ui.TextInput(value).Password(masked).Placeholder(placeholder).Label(label).Disabled(locked).Style(a.projectFieldStyle(), s.Width(s.Fill))
			})
		}
		field(func() string { return a.t("Registry 地址", "Registry address") }, address, false)
		window := ui.Current().Size()
		ui.DynamicOn(func() bool { return window.Get().Width >= 1024 }, func(wide bool) {
			columns := 1
			if wide {
				columns = 2
			}
			ui.Box().Style(s.Columns(s.Repeat(columns, s.Fr(1).Min(0))), s.Gap(12), s.MaxWidth(640)).Children(func() {
				field(func() string { return a.t("用户名", "Username") }, username, false)
				field(func() string { return a.t("访问令牌", "Access token") }, token, true)
			})
		})
		ui.Text(func() string {
			return a.t("令牌保存在系统凭据管理器。地址和用户名不变时，留空可沿用已有令牌。", "Tokens are stored in the system credential manager. Leave the token blank to reuse it with the same address and username.")
		}).Style(muted)
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			a.actionButton(ui.Button(""), "test", func() string { return a.t("测试登录", "Test login") }, func() string { return a.t("正在测试登录", "Testing login") }, busy, func() { save("test") }).Disabled(locked)
			a.actionButton(ui.PrimaryButton(""), "save", func() string { return a.t("保存配置", "Save configuration") }, func() string { return a.t("正在保存配置", "Saving configuration") }, busy, func() { save("save") }).Disabled(locked)
			ui.Show(func() bool { return saved.Get().CredentialRef != "" }, func() {
				a.toolIcon("delete", "移除配置", "Remove configuration").Disabled(locked).OnClick(func() { remove.Set(true) })
			})
		})
		ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
		ui.DynamicOn(a.english.Get, func(bool) {
			enabled := ui.NewSignal(saved.Get().Enabled)
			ui.Effect(func() { enabled.Set(saved.Get().Enabled) })
			ui.Checkbox(enabled, a.t("发布使用镜像仓库", "Use registry for releases")).
				Disabled(func() bool { return locked() || dirty() || saved.Get().CredentialRef == "" }).
				OnChange(func() { enabled.Set(saved.Peek().Enabled); save("toggle") })
		})
		ui.Show(dirty, func() {
			ui.Text(func() string {
				return a.t("请先保存仓库修改，再切换发布方式。", "Save changes before switching the release method.")
			}).Style(muted)
		})
		ui.Show(func() bool { return saved.Get().Enabled }, func() {
			ui.Text(func() string { return a.t("当前发布仓库 · ", "Active registry · ") + saved.Get().Address }).Style(s.BreakAll(true))
		})
		ui.Show(delayedBusy(busy.Get), func() {
			a.loadingLine(func() string {
				switch operation.Get() {
				case "load":
					return a.t("正在读取仓库配置", "Loading registry settings")
				case "test":
					return a.t("正在测试仓库登录", "Testing registry login")
				case "remove":
					return a.t("正在移除仓库配置", "Removing registry settings")
				default:
					return a.t("正在保存仓库配置", "Saving registry settings")
				}
			})
		})
		ui.Text(func() string {
			if busy.Get() {
				return ""
			}
			if message.Get() != "" {
				return message.Get()
			}
			if saved.Get().CredentialRef != "" {
				return a.t("已配置", "Configured")
			}
			return a.t("尚未配置，发布使用 SSH 直传。", "SSH transfer is active. No registry is configured.")
		}).Style(muted)
	})
	ui.Dialog(remove, func(body ui.Element) {
		a.renderDialog(body, dialogLayout{
			title: func() string { return a.t("移除仓库配置？", "Remove registry configuration?") }, close: func() { remove.Set(false) },
			content: func() {
				dialogTarget(saved.Peek().Address)
				dialogWarning(a.t("移除后，发布将使用 SSH 直传。", "Releases will use SSH transfer after removal."), "")
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "delete", func() string { return a.t("确认移除", "Confirm removal") }).Style(destructiveAction).Disabled(locked).OnClick(func() { remove.Set(false); save("remove") })
			},
		})
	})
}

func (a *App) registryReviewAction(task localstate.ReleaseTask) {
	confirm := ui.NewSignal(false)
	ui.Text(func() string { return a.releaseError(task.Phase) }).Style(muted)
	a.secondaryIcon("check", "确认已核对并结束", "Finish after checking").
		Style(s.AlignSelf(s.Start)).Disabled(a.releaseWorkInProgress).OnClick(func() { confirm.Set(true) })
	ui.Dialog(confirm, func(panelElement ui.Element) {
		a.renderDialog(panelElement, dialogLayout{
			title: func() string {
				return a.t("已核对仓库标签和目标主机？", "Have you checked the registry tags and target host?")
			},
			close: func() { confirm.Set(false) },
			content: func() {
				dialogTarget(task.Project, task.Host, task.Tag)
				ui.Text(func() string {
					return a.t("任务将记为未完成发布，仓库标签和目标主机数据保持原样。", "This records an unsuccessful release. Registry tags and host data stay intact.")
				}).Style(muted)
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "check", func() string { return a.t("确认结束", "Confirm finish") }).Disabled(a.releaseWorkInProgress).OnClick(func() {
					if a.store == nil || a.releaseWorkInProgress() {
						return
					}
					confirm.Set(false)
					a.release.verifying.Set(task.ID)
					store := a.store
					go func() {
						ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
						defer cancel()
						err := store.CloseRegistryReview(ctx, task.ID)
						mygo.RunOnMain(func() {
							a.release.verifying.Set(0)
							if err != nil {
								a.notify(a.t("无法结束任务，请刷新历史后重试。", "Could not finish the task. Refresh history and try again."), false)
								return
							}
							task.Phase, task.Result = "registry-reviewed", "failed"
							a.replaceReleaseTask(task)
							a.notify(a.t("任务已结束。", "Task closed."), true)
						})
					}()
				})
			},
		})
	})
}

package desktop

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type componentInput struct {
	kind                                      string
	expanded                                  *ui.Signal[bool]
	serviceMode                               *ui.Signal[bool]
	Name, Workdir, Command, Output, Directory *ui.Signal[string]
	Unit, User, Runtime, Entry, Options, Args *ui.Signal[string]
	Environment, Health, Timeout              *ui.Signal[string]
	Persist, PreStart, PostStart              *ui.Signal[string]
	advancedOpen                              *ui.Signal[bool]
	testStatus, testSummary, testLog          *ui.Signal[string]
	testCancel                                context.CancelFunc
}

var validUnitPrefix = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,95}$`)

func applicationPrefix(name, directory string) string {
	if validUnitPrefix.MatchString(name) {
		return name
	}
	digest := sha256.Sum256([]byte(name + "\x00" + directory))
	return fmt.Sprintf("project-%x", digest[:6])
}

func parsePreStartLines(raw string) []string {
	var lines []string
	normalized := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(raw)
	for line := range strings.SplitSeq(normalized, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

func componentInputs(items []projectconfig.Component) []*componentInput {
	var rows []*componentInput
	for _, c := range items {
		rows = append(rows, &componentInput{
			kind: c.Kind, expanded: ui.NewSignal(false), serviceMode: ui.NewSignal(c.Service()), Name: ui.NewSignal(c.Name),
			Workdir: ui.NewSignal(c.Workdir), Command: ui.NewSignal(c.Command), Output: ui.NewSignal(c.Output),
			Directory: ui.NewSignal(c.Directory), Unit: ui.NewSignal(c.Unit), User: ui.NewSignal(c.User),
			Runtime: ui.NewSignal(c.Runtime), Entry: ui.NewSignal(c.Entry), Options: ui.NewSignal(c.Options),
			Args: ui.NewSignal(c.Args), Environment: ui.NewSignal(c.Environment), Health: ui.NewSignal(c.Health),
			Timeout:      ui.NewSignal(c.Timeout),
			Persist:      ui.NewSignal(c.Persist),
			PreStart:     ui.NewSignal(strings.Join(c.PreStart, "\n")),
			PostStart:    ui.NewSignal(strings.Join(c.PostStart, "\n")),
			advancedOpen: ui.NewSignal(c.Persist != "" || len(c.PreStart) > 0 || len(c.PostStart) > 0),
			testStatus:   ui.NewSignal(""),
			testSummary:  ui.NewSignal(""),
			testLog:      ui.NewSignal(""),
		})
	}
	return rows
}

func (row *componentInput) value() projectconfig.Component {
	unit, user := row.Unit.Get(), row.User.Get()
	if row.kind == "custom" && row.serviceMode != nil && !row.serviceMode.Get() {
		unit, user = "", ""
	}
	return projectconfig.Component{
		Kind: row.kind, Name: row.Name.Get(), Workdir: row.Workdir.Get(),
		Command: row.Command.Get(), Output: row.Output.Get(), Directory: row.Directory.Get(),
		Unit: unit, User: user, Runtime: row.Runtime.Get(),
		Entry: row.Entry.Get(), Options: row.Options.Get(), Args: row.Args.Get(),
		Environment: row.Environment.Get(), Persist: strings.TrimSpace(row.Persist.Get()),
		PreStart:  parsePreStartLines(row.PreStart.Get()),
		PostStart: parsePreStartLines(row.PostStart.Get()),
		Health:    row.Health.Get(), Timeout: row.Timeout.Get(),
	}
}

func (e *projectEditor) componentChanges() bool {
	return e.dockerIndex.Get() != e.manifest.DockerIndex || !slices.EqualFunc(e.components.Get(), e.manifest.Components, func(row *componentInput, c projectconfig.Component) bool { return row.value().Equal(c) })
}

func (e *projectEditor) applyComponents(m *projectconfig.Manifest) {
	m.Components = nil
	for _, row := range e.components.Get() {
		m.Components = append(m.Components, row.value())
	}
	m.DockerIndex = 0
	if len(m.Components) > 0 {
		if len(m.Builds) == 0 {
			m.Deploy.Compose.Files = nil
		} else {
			m.DockerIndex = e.dockerIndex.Get()
		}
	}
	if len(m.Builds) > 0 && len(m.Deploy.Compose.Files) == 0 {
		m.Deploy.Compose.Files = e.composeFiles()
	}
}

func newApplication(kind string) projectconfig.Component {
	c := projectconfig.Component{Name: kind, Kind: kind, Workdir: ".", Timeout: "60", User: "nobody", Unit: kind}
	switch kind {
	case "java":
		c.Command = "mvn clean package"
		c.Output = "target/app.jar"
		c.Runtime = "/usr/bin/java"
	case "go":
		c.Command = "go build -o dist/app ."
		c.Output = "dist/app"
	case "node":
		c.Command = "npm ci && npm run build"
		c.Output = "dist"
		c.Entry = "server.js"
		c.Runtime = "/usr/bin/node"
	case "static":
		c.Command = "npm ci && npm run build"
		c.Output = "dist"
		c.Unit = ""
		c.User = ""
	case "custom":
		c.Output = "dist"
		c.Entry = "app"
	}
	return c
}

func (a *App) buildCommandField(value *ui.Signal[string], zh, en string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MinWidth(0)).Children(func() {
		label := func() string { return a.t(zh, en) }
		ui.Text(label)
		ui.TextArea(value).Label(label).Disabled(a.projectChangesBlocked).
			Style(controlMotion, s.Width(s.Fill), s.Height(104), s.NoShrink(true), s.Padding(8, 10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.TextMuted), s.Focused(s.BorderColor(s.Palette.Focus)), s.Radius(6), s.Font("monospace"), s.FontSize(13))
		ui.Text(func() string {
			return a.t("长命令自动折行显示；多步命令请用 && 连接（不含换行符）。", "Long commands wrap automatically. Chain steps with && on one line.")
		}).Style(muted, s.FontSize(12))
	})
}

func (a *App) componentTestLogDialog() {
	ui.DialogFor(a.projects.testLogDialog, func(row *componentInput, body ui.Element) {
		closeDialog := func() { a.projects.testLogDialog.Set(nil) }
		a.renderDialog(body, dialogLayout{
			terminal:    true,
			title:       func() string { return a.t("测试构建日志", "Test build logs") + " · " + row.Name.Get() },
			cancelLabel: func() string { return a.t("关闭", "Close") },
			close:       closeDialog,
			summary: func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
						switch row.testStatus.Get() {
						case "success":
							return s.Palette.Success
						case "error":
							return s.Palette.Danger
						default:
							return s.Palette.Warning
						}
					}))
					ui.Text(row.testSummary.Get).Style(s.FontWeight(s.Medium), s.FontSize(13), s.Grow(1), s.MinWidth(0), s.BreakAll(true))
				})
			},
			content: func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(12, 14), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Children(func() {
					ui.Text(func() string {
						text := row.testLog.Get()
						if text == "" && row.testStatus.Get() == "running" {
							return a.t("等待输出…", "Waiting for output…")
						}
						return text
					}).Style(s.Font("monospace"), s.FontSize(12), s.BreakAll(true))
				})
			},
			actions: func() {
				ui.Show(func() bool { return row.testStatus.Get() == "running" }, func() {
					a.namedAction(ui.Button(""), "close", func() string { return a.t("终止", "Stop") }).
						OnClick(func() {
							if row.testCancel != nil {
								row.testCancel()
							}
						})
				}, func() {
					ui.Show(func() bool { return row.testLog.Get() != "" }, func() {
						ui.Button(func() string { return a.t("复制日志", "Copy logs") }).
							OnClick(func() {
								if err := mygo.Clipboard.Write(transfer.TextData(row.testLog.Peek())); err != nil {
									a.notify(a.t("无法复制日志，请检查剪贴板。", "Could not copy logs. Check the clipboard."), false)
									return
								}
								a.notify(a.t("已复制测试日志。", "Test log copied."), true)
							})
					})
					ui.Button(func() string { return a.t("清空", "Clear") }).
						OnClick(func() {
							row.testStatus.Set("")
							row.testSummary.Set("")
							row.testLog.Set("")
							closeDialog()
						})
				})
			},
		})
	})
}

func (a *App) componentTestControls(dir string, row *componentInput) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true), s.MinWidth(0)).Children(func() {
		a.namedAction(ui.Button(""), "verify", func() string { return a.t("测试构建", "Test build") }).
			Disabled(func() bool { return a.projectChangesBlocked() || dir == "" }).
			OnClick(func() { a.testComponent(dir, row) })
		ui.Show(func() bool {
			return row.testStatus != nil && (row.testStatus.Get() != "" || row.testLog.Get() != "")
		}, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.MinWidth(0), s.Grow(1)).Children(func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
					switch row.testStatus.Get() {
					case "success":
						return s.Palette.Success
					case "error":
						return s.Palette.Danger
					default:
						return s.Palette.Warning
					}
				}))
				ui.Text(row.testSummary.Get).Style(muted, s.FontSize(12), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
			})
			ui.ButtonBase().Label(func() string { return a.t("查看日志", "View logs") }).
				Style(ghostStyle, s.Padding(0, 10)).
				OnClick(func() { a.projects.testLogDialog.Set(row) }).
				Children(func() { ui.Text(func() string { return a.t("查看日志", "View logs") }).Style(s.TextColor(a.linkColor())) })
		})
	})
}

func (a *App) componentForm(e *projectEditor) {
	ui.Text(func() string { return a.t("发布组件", "Release components") }).Style(section)
	ui.Text(func() string {
		return a.t("使用本机命令构建。相同工作目录、命令和目标平台只执行一次。配置中不要填写密钥。", "Build locally. Identical working directories, commands and platforms share one build. Keep secrets out of commands.")
	}).Style(muted)
	ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
		for _, item := range [][3]string{{"java", "Java JAR", "Java JAR"}, {"go", "Go 程序", "Go binary"}, {"node", "Node.js 服务", "Node.js server"}, {"static", "静态网站", "Static site"}, {"custom", "自定义程序", "Custom binary"}} {
			a.namedAction(ui.Button(""), "plus", func() string { return a.t(item[1], item[2]) }).Disabled(func() bool { return a.projectChangesBlocked() || len(e.components.Get()) >= 30 }).OnClick(func() {
				c := newApplication(item[0])
				prefix := applicationPrefix(e.name.Get(), e.record.Directory)
				for n := 1; ; n++ {
					c.Name = item[0] + "-" + strconv.Itoa(n)
					if !slices.ContainsFunc(e.components.Get(), func(row *componentInput) bool { return row.Name.Get() == c.Name }) {
						break
					}
				}
				if c.Service() {
					c.Unit = prefix + "-" + c.Name
				}
				c.Directory = "/opt/apps/" + prefix + "/" + c.Name
				row := componentInputs([]projectconfig.Component{c})[0]
				row.expanded.Set(true)
				e.components.Set(append(slices.Clone(e.components.Get()), row))
			})
		}
	})
	ui.Dynamic(func() {
		rows := e.components.Get()
		showDocker := e.releaseMode.Get() == "mixed"
		if len(rows) == 0 && !showDocker {
			return
		}
		dockerPos := min(max(e.dockerIndex.Get(), 0), len(rows))
		for i := 0; i <= len(rows); i++ {
			if showDocker && i == dockerPos {
				ui.Column().Style(panel, s.Padding(14), s.MinWidth(0), s.Gap(12)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
						ui.Text(func() string {
							detail := fmt.Sprintf(a.t("%d 个服务 · %d 个文件", "%d services · %d files"), len(e.builds.Get()), len(e.compose.Get()))
							return strconv.Itoa(dockerPos+1) + " · Docker Compose · " + detail
						}).Style(s.FontWeight(s.Semibold), s.Grow(1), s.MinWidth(0), s.BreakAll(true))
						ui.Button(func() string {
							if e.dockerExpanded.Get() {
								return a.t("收起", "Collapse")
							}
							return a.t("编辑", "Edit")
						}).Label(func() string {
							if e.dockerExpanded.Get() {
								return a.t("收起 Docker Compose", "Collapse Docker Compose")
							}
							return a.t("编辑 Docker Compose", "Edit Docker Compose")
						}).OnClick(func() { e.dockerExpanded.Set(!e.dockerExpanded.Get()) })
						projectRowButton(projectUp, func() string { return a.t("提前部署 Compose", "Move Compose earlier") }).Disabled(func() bool { return dockerPos == 0 || a.projectChangesBlocked() }).OnClick(func() { e.dockerIndex.Set(dockerPos - 1) })
						projectRowButton(projectDown, func() string { return a.t("推后部署 Compose", "Move Compose later") }).Disabled(func() bool { return dockerPos >= len(rows) || a.projectChangesBlocked() }).OnClick(func() { e.dockerIndex.Set(dockerPos + 1) })
						projectRowButton(projectRemove, func() string { return a.t("移除 Docker Compose", "Remove Docker Compose") }).Disabled(func() bool { return len(rows) == 0 || a.projectChangesBlocked() }).OnClick(func() {
							e.builds.Set(nil)
							e.compose.Set(nil)
							e.dockerIndex.Set(0)
							e.dockerExpanded.Set(false)
							e.releaseMode.Set("direct")
						})
					})
					ui.Show(e.dockerExpanded.Get, func() {
						a.projectDockerComposeContent(e)
					})
				})
			}
			if i >= len(rows) {
				continue
			}
			row := rows[i]
			ui.Column().Style(panel, s.Padding(14), s.MinWidth(0), s.Gap(10)).Children(func() {
				move := func(to int) {
					items := slices.Clone(rows)
					items[i], items[to] = items[to], items[i]
					e.components.Set(items)
				}
				ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
					ui.Text(func() string {
						n := i + 1
						if showDocker && i >= dockerPos {
							n++
						}
						return strconv.Itoa(n) + " · " + row.Name.Get() + " / " + row.kind
					}).Style(s.Grow(1), s.BreakAll(true))
					ui.Button(func() string {
						if row.expanded.Get() {
							return a.t("收起", "Collapse")
						}
						return a.t("编辑", "Edit")
					}).OnClick(func() { row.expanded.Set(!row.expanded.Get()) })
					projectRowButton(projectUp, func() string { return a.t("上移组件", "Move component up") }).Disabled(func() bool { return i == 0 || a.projectChangesBlocked() }).OnClick(func() { move(i - 1) })
					projectRowButton(projectDown, func() string { return a.t("下移组件", "Move component down") }).Disabled(func() bool { return i+1 == len(rows) || a.projectChangesBlocked() }).OnClick(func() { move(i + 1) })
					projectRowButton(projectRemove, func() string { return a.t("移除组件", "Remove component") }).Disabled(a.projectChangesBlocked).OnClick(func() {
						if i < e.dockerIndex.Get() {
							e.dockerIndex.Set(e.dockerIndex.Get() - 1)
						}
						e.components.Set(slices.Delete(slices.Clone(rows), i, i+1))
					})
				})
				ui.Show(row.expanded.Get, func() {
					a.buildField(row.Name, "组件名称", "Component name")
					a.buildField(row.Workdir, "项目内工作目录", "Working directory in project")
					if row.kind == "java" || row.kind == "static" || row.kind == "node" {
						ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
							presets := [][2]string{{"npm", "npm ci && npm run build"}, {"pnpm", "pnpm install --frozen-lockfile && pnpm run build"}, {"Yarn", "yarn install --frozen-lockfile && yarn build"}}
							if row.kind == "java" {
								presets = [][2]string{{"Maven", "mvn clean package"}, {"Gradle", "gradle clean build"}}
							}
							for _, preset := range presets {
								ui.Button(preset[0]).Disabled(a.projectChangesBlocked).OnClick(func() { row.Command.Set(preset[1]) })
							}
						})
					}
					a.buildCommandField(row.Command, "本机构建命令", "Local build command")
					a.buildField(row.Output, "产物路径（相对于工作目录）", "Output relative to working directory")
					a.buildField(row.Directory, "远端部署目录", "Deployment directory")
					if row.kind == "static" {
						ui.Text(func() string {
							return a.t("网站根目录设为 ", "Set the web root to ") + row.Directory.Get() + "/current/app"
						}).Style(muted, s.BreakAll(true))
					} else {
						if row.kind == "custom" {
							ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MinWidth(0), s.NoShrink(true)).Children(func() {
								ui.Text(func() string { return a.t("运行模式", "Run mode") })
								modeBtnStyle := func(selected bool) s.Attr {
									if selected {
										return s.Of(controlMotion, s.MinHeight(34), s.Padding(6, 12), s.Radius(6),
											s.BorderWidth(1), s.BorderColor(a.linkColor()), s.Background(a.theme.Get().Background.Mix(a.linkColor(), .12)),
											s.TextColor(a.linkColor()), s.FontWeight(s.Semibold), s.FontSize(13))
									}
									return s.Of(controlMotion, s.MinHeight(34), s.Padding(6, 12), s.Radius(6),
										s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Background),
										s.TextColor(s.Palette.TextMuted), s.FontSize(13))
								}
								ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.MinWidth(0)).Children(func() {
									ui.ButtonBase().
										Label(func() string { return a.t("常驻服务（systemd）", "Daemon service (systemd)") }).
										Disabled(a.projectChangesBlocked).
										Style(s.Dynamic(func() s.Attr {
											return modeBtnStyle(row.serviceMode.Get())
										})).
										OnClick(func() {
											row.serviceMode.Set(true)
											if strings.TrimSpace(row.Unit.Peek()) == "" {
												prefix := applicationPrefix(e.name.Peek(), e.record.Directory)
												name := strings.TrimSpace(row.Name.Peek())
												if name == "" {
													name = "custom"
												}
												row.Unit.Set(prefix + "-" + name)
											}
											if strings.TrimSpace(row.User.Peek()) == "" {
												row.User.Set("nobody")
											}
										}).
										Children(func() {
											ui.Text(func() string { return a.t("常驻服务（systemd）", "Daemon service (systemd)") })
										})
									ui.ButtonBase().
										Label(func() string { return a.t("一次性脚本 / 任务（无 systemd）", "One-shot script / task (no systemd)") }).
										Disabled(a.projectChangesBlocked).
										Style(s.Dynamic(func() s.Attr {
											return modeBtnStyle(!row.serviceMode.Get())
										})).
										OnClick(func() {
											row.serviceMode.Set(false)
											row.Unit.Set("")
											row.User.Set("")
										}).
										Children(func() {
											ui.Text(func() string { return a.t("一次性脚本 / 任务（无 systemd）", "One-shot script / task (no systemd)") })
										})
								})
								ui.Show(func() bool { return !row.serviceMode.Get() }, func() {
									ui.Text(func() string {
										return a.t(
											"无 systemd 服务。切换版本后在远端执行一次启动文件，退出码为 0 即视为成功。",
											"No systemd service. Runs the entry once after switching current; exit code 0 counts as success.",
										)
									}).Style(muted, s.FontSize(12), s.Width(s.Fill), s.BreakAll(true))
								})
							})
							ui.Show(row.serviceMode.Get, func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.MinWidth(0), s.NoShrink(true)).Children(func() {
									a.buildField(row.Unit, "systemd 服务名", "systemd service name")
									a.buildField(row.User, "运行账号（须已存在）", "Existing service account")
								})
							})
						} else {
							a.buildField(row.Unit, "systemd 服务名", "systemd service name")
							a.buildField(row.User, "运行账号（须已存在）", "Existing service account")
						}
						if row.kind == "java" || row.kind == "node" {
							a.buildField(row.Runtime, "运行时绝对路径", "Runtime path")
							a.buildField(row.Options, "运行时参数", "Runtime options")
						}
						if row.kind == "custom" {
							a.buildField(row.Runtime, "运行时绝对路径（可选）", "Runtime path (optional)")
							a.buildField(row.Options, "运行时参数（可选）", "Runtime options (optional)")
							ui.Text(func() string {
								if !row.serviceMode.Get() {
									return a.t(
										"留空可直接执行脚本或 Linux 二进制（自动赋予可执行权限）；也可填写解释器路径（如 /bin/sh、/usr/bin/python3）。",
										"Leave blank to run a script or Linux binary directly (auto chmod 0755), or set an interpreter path (e.g. /bin/sh, /usr/bin/python3).",
									)
								}
								return a.t(
									"留空直接执行 Linux 二进制；填写解释器路径（如 /usr/bin/python3）可运行脚本程序。",
									"Leave blank to run a Linux binary directly, or set an interpreter path (e.g. /usr/bin/python3) for scripts.",
								)
							}).Style(muted, s.FontSize(12), s.Width(s.Fill), s.BreakAll(true))
						}
						if row.kind == "node" || row.kind == "custom" {
							a.buildField(row.Entry, "产物目录内的启动文件", "Entry in output folder")
						}
						a.buildField(row.Args, "程序参数（空格分隔）", "Arguments separated by spaces")
						ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MinWidth(0), s.NoShrink(true)).Children(func() {
							label := func() string { return a.t("注入环境变量（可选）", "Injected environment variables (optional)") }
							ui.Text(label)
							ui.TextInput(row.Environment).
								Placeholder(func() string { return a.t("如 LOG_LEVEL PORT=API_PORT", "e.g. LOG_LEVEL PORT=API_PORT") }).
								Style(a.projectFieldStyle()).
								Label(label).
								Disabled(a.projectChangesBlocked).
								Style(s.Width(s.Fill))
							ui.Text(func() string {
								return a.t(
									"只填变量名（不填值），多个用空格分隔；改名写成「程序变量名=分组变量名」。实际值在「基本信息 → 主机分组 → 编辑」中配置，留空表示不注入。",
									"Enter variable names only (no values), separated by spaces; rename with APP_KEY=GROUP_KEY. Values are configured under General → Host group → Edit. Leave blank to inject none.",
								)
							}).Style(muted, s.FontSize(12), s.Width(s.Fill), s.BreakAll(true))
						})
					}
					a.buildField(row.Health, "健康检查（可选）", "Health check (optional)")
					ui.Text("http://127.0.0.1:8080/health  ·  tcp://127.0.0.1:8080").Style(muted, s.BreakAll(true))
					a.buildField(row.Timeout, "超时秒数（1–600）", "Timeout in seconds (1–600)")
					isService := func() bool {
						return row.kind != "static" && (row.kind != "custom" || row.serviceMode.Get())
					}
					isOneShotCustom := func() bool {
						return row.kind == "custom" && !row.serviceMode.Get()
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.MinWidth(0), s.NoShrink(true)).Children(func() {
						ui.ButtonBase().Label(func() string { return a.t("高级启动选项", "Advanced startup options") }).
							Style(ghostStyle, s.Width(s.Fill), s.Height(0), s.MinHeight(36), s.Padding(6, 8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Align(s.Center), s.Gap(8)).
							OnClick(func() { row.advancedOpen.Set(!row.advancedOpen.Get()) }).
							Children(func() {
								ui.Text(func() string { return a.t("高级启动选项", "Advanced startup options") }).Style(s.FontWeight(s.Medium), s.FontSize(13), s.Grow(1), s.MinWidth(0))
								ui.Show(func() bool {
									return strings.TrimSpace(row.Persist.Get()) != "" || strings.TrimSpace(row.PreStart.Get()) != "" || strings.TrimSpace(row.PostStart.Get()) != ""
								}, func() {
									ui.Text(func() string { return a.t("已配置", "Configured") }).Style(muted, s.FontSize(12), s.NoShrink(true))
								})
								ui.Text(func() string {
									if row.advancedOpen.Get() {
										return a.t("收起", "Hide")
									}
									return a.t("展开", "Show")
								}).Style(s.TextColor(a.linkColor()), s.FontSize(12), s.NoShrink(true))
							})
						ui.Show(row.advancedOpen.Get, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.MinWidth(0), s.NoShrink(true), s.Padding(12), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MinWidth(0), s.NoShrink(true)).Children(func() {
									label := func() string { return a.t("持久化目录（可选）", "Persistent paths (optional)") }
									ui.Text(label)
									ui.TextInput(row.Persist).
										Placeholder(func() string {
											if !isService() {
												return a.t("如 uploads config", "e.g. uploads config")
											}
											return a.t("如 logs data uploads manifest/config", "e.g. logs data uploads manifest/config")
										}).
										Style(a.projectFieldStyle()).
										Label(label).
										Disabled(a.projectChangesBlocked).
										Style(s.Width(s.Fill))
									ui.Text(func() string {
										if !isService() {
											return a.t(
												"空格分隔相对路径。部署时软链到持久化目录 shared/，不涉及运行账号，发版与回滚不丢失。",
												"Space-separated relative paths. Linked to shared/ without changing ownership and preserved across releases and rollbacks.",
											)
										}
										return a.t(
											"空格分隔相对路径。部署时软链到持久化目录 shared/，归属运行账号可写，发版与回滚不丢失。",
											"Space-separated relative paths. Linked to shared/ owned by the service user and preserved across releases and rollbacks.",
										)
									}).Style(muted, s.FontSize(12), s.Width(s.Fill), s.BreakAll(true))
								})
								hookStyle := s.Of(controlMotion, s.Width(s.Fill), s.Height(84), s.NoShrink(true), s.Font("monospace"), s.FontSize(13),
									s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.TextMuted),
									s.Focused(s.BorderColor(s.Palette.Focus)), s.Radius(6), s.Padding(8, 10))
								ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MinWidth(0), s.NoShrink(true)).Children(func() {
									label := func() string {
										if !isService() {
											return a.t("切换前命令（可选，每行一条）", "Pre-switch commands (optional, one per line)")
										}
										return a.t("启动前命令（可选，每行一条）", "Pre-start commands (optional, one per line)")
									}
									ui.Text(label)
									ui.TextArea(row.PreStart).Label(label).Disabled(a.projectChangesBlocked).Style(hookStyle)
									ui.Text(func() string {
										if isOneShotCustom() {
											return a.t(
												"切换 current 软链与执行启动文件前按顺序执行，须以 ./ 或绝对路径开头；行首加 - 可忽略失败。",
												"Executed before switching current and running the entry. Start with ./ or an absolute path; prefix with - to ignore failure.",
											)
										}
										if !isService() {
											return a.t(
												"切换 current 软链前按顺序执行，须以 ./ 或绝对路径开头（如 /usr/sbin/nginx -t）；行首加 - 可忽略失败。",
												"Executed before switching current. Start with ./ or an absolute path (e.g. /usr/sbin/nginx -t); prefix with - to ignore failure.",
											)
										}
										return a.t(
											"按顺序写入 systemd ExecStartPre，须以 ./ 或绝对路径开头（如 ./app migrate:up）；行首加 - 可忽略失败（如 -./app unpack）。",
											"Written to systemd ExecStartPre in order. Start with ./ or an absolute path (e.g. ./app migrate:up); prefix with - to ignore failure (e.g. -./app unpack).",
										)
									}).Style(muted, s.FontSize(12), s.Width(s.Fill), s.BreakAll(true))
								})
								ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MinWidth(0), s.NoShrink(true)).Children(func() {
									label := func() string {
										if !isService() {
											return a.t("切换后命令（可选，每行一条）", "Post-switch commands (optional, one per line)")
										}
										return a.t("启动后命令（可选，每行一条）", "Post-start commands (optional, one per line)")
									}
									ui.Text(label)
									ui.TextArea(row.PostStart).Label(label).Disabled(a.projectChangesBlocked).Style(hookStyle)
									ui.Text(func() string {
										if isOneShotCustom() {
											return a.t(
												"启动文件执行成功后按顺序执行；失败会触发回滚（行首加 - 可忽略失败）。",
												"Executed after the entry succeeds. Failure triggers rollback (prefix with - to ignore failure).",
											)
										}
										if !isService() {
											return a.t(
												"切换 current 软链后按顺序执行（如 /usr/sbin/nginx -s reload）；失败会触发回滚（行首加 - 可忽略失败）。",
												"Executed after switching current (e.g. /usr/sbin/nginx -s reload). Failure triggers rollback (prefix with - to ignore failure).",
											)
										}
										return a.t(
											"按顺序写入 systemd ExecStartPost，须以 ./ 或绝对路径开头；行首加 - 可忽略失败。",
											"Written to systemd ExecStartPost in order. Start with ./ or an absolute path; prefix with - to ignore failure.",
										)
									}).Style(muted, s.FontSize(12), s.Width(s.Fill), s.BreakAll(true))
								})
							})
						})
					})
					a.componentTestControls(e.record.Directory, row)
				})
			})
		}
	})
}

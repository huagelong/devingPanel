package desktop

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type componentInput struct {
	kind                                      string
	expanded                                  *ui.Signal[bool]
	Name, Workdir, Command, Output, Directory *ui.Signal[string]
	Unit, User, Runtime, Entry, Options, Args *ui.Signal[string]
	Environment, Health, Timeout              *ui.Signal[string]
}

var validUnitPrefix = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,95}$`)

func applicationPrefix(name, directory string) string {
	if validUnitPrefix.MatchString(name) {
		return name
	}
	digest := sha256.Sum256([]byte(name + "\x00" + directory))
	return fmt.Sprintf("project-%x", digest[:6])
}

func componentInputs(items []projectconfig.Component) []*componentInput {
	var rows []*componentInput
	for _, c := range items {
		rows = append(rows, &componentInput{
			kind: c.Kind, expanded: ui.NewSignal(false), Name: ui.NewSignal(c.Name),
			Workdir: ui.NewSignal(c.Workdir), Command: ui.NewSignal(c.Command), Output: ui.NewSignal(c.Output),
			Directory: ui.NewSignal(c.Directory), Unit: ui.NewSignal(c.Unit), User: ui.NewSignal(c.User),
			Runtime: ui.NewSignal(c.Runtime), Entry: ui.NewSignal(c.Entry), Options: ui.NewSignal(c.Options),
			Args: ui.NewSignal(c.Args), Environment: ui.NewSignal(c.Environment), Health: ui.NewSignal(c.Health),
			Timeout: ui.NewSignal(c.Timeout),
		})
	}
	return rows
}

func (row *componentInput) value() projectconfig.Component {
	return projectconfig.Component{
		Kind: row.kind, Name: row.Name.Get(), Workdir: row.Workdir.Get(),
		Command: row.Command.Get(), Output: row.Output.Get(), Directory: row.Directory.Get(),
		Unit: row.Unit.Get(), User: row.User.Get(), Runtime: row.Runtime.Get(),
		Entry: row.Entry.Get(), Options: row.Options.Get(), Args: row.Args.Get(),
		Environment: row.Environment.Get(), Health: row.Health.Get(), Timeout: row.Timeout.Get(),
	}
}

func (e *projectEditor) componentChanges() bool {
	return e.dockerIndex.Get() != e.manifest.DockerIndex || !slices.EqualFunc(e.components.Get(), e.manifest.Components, func(row *componentInput, c projectconfig.Component) bool { return row.value() == c })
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
				// 新建项目自带一个空镜像占位行，首次添加普通组件时去掉它。
				if builds := e.builds.Get(); e.baseline == nil && len(builds) == 1 && builds[0].image.Get() == "" && builds[0].service.Get() == "web" && builds[0].dockerfile.Get() == "Dockerfile" && len(builds[0].args.Get()) == 0 && builds[0].platform.Get() == "auto" && slices.Equal(e.composeFiles(), []string{"compose.yaml"}) {
					e.builds.Set(nil)
					e.compose.Set(nil)
				}
			})
		}
	})
	ui.Dynamic(func() {
		rows := e.components.Get()
		if len(rows) == 0 {
			return
		}
		if len(e.builds.Get()) > 0 {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(func() string {
					return "Docker Compose · " + a.t("顺序 ", "Position ") + strconv.Itoa(e.dockerIndex.Get()+1)
				})
				projectRowButton(projectUp, func() string { return a.t("提前部署 Compose", "Move Compose earlier") }).Disabled(func() bool { return e.dockerIndex.Get() == 0 || a.projectChangesBlocked() }).OnClick(func() { e.dockerIndex.Set(e.dockerIndex.Get() - 1) })
				projectRowButton(projectDown, func() string { return a.t("推后部署 Compose", "Move Compose later") }).Disabled(func() bool { return e.dockerIndex.Get() >= len(rows) || a.projectChangesBlocked() }).OnClick(func() { e.dockerIndex.Set(e.dockerIndex.Get() + 1) })
			})
		}
		for i, row := range rows {
			ui.Column().Style(panel, s.Padding(14), s.MinWidth(0), s.Gap(10)).Children(func() {
				move := func(to int) {
					items := slices.Clone(rows)
					items[i], items[to] = items[to], items[i]
					e.components.Set(items)
				}
				ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
					ui.Text(func() string {
						n := i + 1
						if len(e.builds.Get()) > 0 && i >= e.dockerIndex.Get() {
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
					a.buildField(row.Command, "本机构建命令", "Local build command")
					a.buildField(row.Output, "产物路径（相对于工作目录）", "Output relative to working directory")
					a.buildField(row.Directory, "远端部署目录", "Deployment directory")
					if row.kind == "static" {
						ui.Text(func() string {
							return a.t("网站根目录设为 ", "Set the web root to ") + row.Directory.Get() + "/current/app"
						}).Style(muted, s.BreakAll(true))
					} else {
						a.buildField(row.Unit, "systemd 服务名", "systemd service name")
						a.buildField(row.User, "运行账号（须已存在）", "Existing service account")
						if row.kind == "java" || row.kind == "node" {
							a.buildField(row.Runtime, "运行时绝对路径", "Runtime path")
							a.buildField(row.Options, "运行时参数", "Runtime options")
						}
						if row.kind == "node" || row.kind == "custom" {
							a.buildField(row.Entry, "产物目录内的启动文件", "Entry in output folder")
						}
						a.buildField(row.Args, "程序参数（空格分隔）", "Arguments separated by spaces")
						a.buildField(row.Environment, "变量名或映射，如 PORT=API_PORT LOG_LEVEL", "Variable names or mappings, e.g. PORT=API_PORT LOG_LEVEL")
					}
					a.buildField(row.Health, "健康检查（可选）", "Health check (optional)")
					ui.Text("http://127.0.0.1:8080/health  ·  tcp://127.0.0.1:8080").Style(muted, s.BreakAll(true))
					a.buildField(row.Timeout, "超时秒数（1–600）", "Timeout in seconds (1–600)")
					a.secondaryIcon("verify", "测试构建", "Test build").Disabled(func() bool { return a.projectChangesBlocked() || e.record.Directory == "" }).OnClick(func() { a.testComponent(e.record.Directory, row.value()) })
				})
			})
		}
	})
}

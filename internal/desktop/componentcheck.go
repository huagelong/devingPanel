package desktop

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type componentSelection struct {
	source string
	names  []string
	checks []*ui.Signal[bool]
}

func selectComponents(m projectconfig.Manifest, source []byte) *componentSelection {
	p := &componentSelection{source: string(source)}
	for _, c := range m.Components {
		p.names = append(p.names, c.Name)
	}
	if len(m.Builds) > 0 {
		p.names = slices.Insert(p.names, m.DockerIndex, "compose")
	}
	for range p.names {
		p.checks = append(p.checks, ui.NewSignal(true))
	}
	return p
}

func (p *componentSelection) omitted() []string {
	var skip []string
	if p != nil {
		for i, check := range p.checks {
			if !check.Get() {
				skip = append(skip, p.names[i])
			}
		}
	}
	return skip
}

func (p *componentSelection) any() bool { return p == nil || len(p.omitted()) < len(p.names) }

func (a *App) componentPicker() {
	ui.DynamicOn(a.release.componentPlan.Get, func(p *componentSelection) {
		if p == nil {
			return
		}
		ui.Column().Style(reviewSection).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(a.t("发布组件", "Components")).Style(section, s.Grow(1))
				ui.Button(a.t("全选组件", "Select all")).OnClick(func() {
					for _, check := range p.checks {
						check.Set(true)
					}
				})
			})
			for i, name := range p.names {
				if name == "compose" {
					name = "Docker Compose"
				}
				ui.Checkbox(p.checks[i], name).Disabled(a.release.busy)
			}
			ui.Text(func() string {
				return fmt.Sprintf(a.t("已选 %d 个组件，共用下方 %d 台主机", "%d components share the %d hosts below"), len(p.names)-len(p.omitted()), len(a.release.batchHosts.Get()))
			}).Style(muted)
		})
	})
}

func (a *App) componentKindLabel(kind string) string {
	switch kind {
	case "java":
		return "Java"
	case "go":
		return "Go"
	case "node":
		return "Node.js"
	case "static":
		return a.t("静态网站", "Static")
	case "custom":
		return a.t("自定义", "Custom")
	default:
		return kind
	}
}

func (a *App) componentPreviewField(label string, content func()) {
	ui.Box().Style(s.MinWidth(0), s.Dynamic(func() s.Attr {
		if a.compact.Get() {
			return s.Of(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(2))
		}
		return s.Of(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12))
	})).Children(func() {
		ui.Text(label).Style(muted, s.FontSize(12), s.Dynamic(func() s.Attr {
			if a.compact.Get() {
				return s.Of()
			}
			return s.Of(s.Width(84), s.NoShrink(true), s.Padding(2, 0, 0, 0))
		}))
		ui.Column().Style(s.MinWidth(0), s.Gap(4), s.Dynamic(func() s.Attr {
			if a.compact.Get() {
				return s.Width(s.Fill)
			}
			return s.Grow(1)
		})).Children(content)
	})
}

func (a *App) componentPreview(r *releaseReview) {
	unitOpen := make([]*ui.Signal[bool], len(r.components))
	hasServices := false
	for i, c := range r.components {
		if c.Service() {
			unitOpen[i] = ui.NewSignal(false)
			hasServices = true
		}
	}
	allUnitsOpen := func() bool {
		for _, open := range unitOpen {
			if open != nil && !open.Get() {
				return false
			}
		}
		return hasServices
	}
	wrapCode := s.Dynamic(func() s.Attr {
		if a.compact.Get() {
			return s.BreakAll(true)
		}
		return s.Of()
	})
	seenBuild := make(map[commandKey]int)
	step := 0

	ui.Column().Style(reviewSection).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(a.t("构建命令与启动顺序", "Build commands and startup order")).Style(section, s.Grow(1), s.MinWidth(0))
			if hasServices {
				a.namedAction(ui.ButtonBase().Style(ghostStyle), "info", func() string {
					if allUnitsOpen() {
						return a.t("收起全部服务文件", "Collapse all unit files")
					}
					return a.t("展开全部服务文件", "Expand all unit files")
				}).OnClick(func() {
					next := !allUnitsOpen()
					for _, open := range unitOpen {
						if open != nil {
							open.Set(next)
						}
					}
				})
			}
		})
		for i := 0; i <= len(r.components); i++ {
			if len(r.check.images) > 0 && i == r.dockerIndex {
				step++
				stepLabel := strconv.Itoa(step)
				ui.Column().Style(panel, s.MinWidth(0), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Badge(stepLabel)
						ui.Text("Docker Compose").Style(s.FontWeight(s.Semibold), s.FontSize(15))
						ui.Badge(a.t("容器组", "Compose"))
					})
					ui.Text(fmt.Sprintf(a.t("共 %d 个容器镜像，详情见上方镜像清单", "%d container images listed above"), len(r.check.images))).Style(muted, s.FontSize(13))
				})
			}
			if i == len(r.components) {
				break
			}
			c := r.components[i]
			step++
			stepLabel := strconv.Itoa(step)
			open := unitOpen[i]
			key := componentCommand(c, r.check.platform)
			firstStep, reusedBuild := seenBuild[key]
			if !reusedBuild {
				seenBuild[key] = step
			}
			ui.Column().Style(panel, s.MinWidth(0), s.Gap(10)).Children(func() {
				ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Badge(stepLabel)
						ui.Text(c.Name).Style(s.FontWeight(s.Semibold), s.FontSize(15), s.BreakAll(true))
						ui.Badge(a.componentKindLabel(c.Kind))
					})
					ui.Text(c.Directory).Style(muted, s.Font("monospace"), s.FontSize(12), s.BreakAll(true))
				})
				ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
				if reusedBuild {
					a.componentPreviewField(a.t("构建命令", "Build command"), func() {
						ui.Text(fmt.Sprintf(a.t("与第 %d 项共用构建命令（工作目录 %s）", "Reuses build command from step %d (workdir %s)"), firstStep, c.Workdir)).Style(muted, s.FontSize(13))
					})
				} else {
					ui.Column().Style(s.Gap(4), s.MinWidth(0)).Children(func() {
						ui.Text(fmt.Sprintf(a.t("构建命令（工作目录 %s）", "Build command (workdir %s)"), c.Workdir)).Style(muted, s.FontSize(12))
						ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(8, 12), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
							ui.Text(c.Command).Style(s.Font("monospace"), s.FontSize(12), s.MinWidth(0), wrapCode).Selectable()
						})
					})
				}
				a.componentPreviewField(a.t("产物路径", "Output"), func() {
					ui.Text(c.Output).Style(s.Font("monospace"), s.FontSize(13), s.BreakAll(true))
				})
				if c.Service() {
					a.componentPreviewField(a.t("系统服务", "Service"), func() {
						ui.Text(fmt.Sprintf(a.t("%s.service · 运行账号 %s", "%s.service · user %s"), c.Unit, c.User)).Style(s.FontSize(13), s.BreakAll(true))
					})
				} else if c.Kind == "custom" {
					a.componentPreviewField(a.t("运行方式", "Run mode"), func() {
						ui.Text(a.t("一次性脚本 / 任务（无 systemd）", "One-shot script / task (no systemd)")).Style(s.FontSize(13), s.BreakAll(true))
					})
					a.componentPreviewField(a.t("执行命令", "Command"), func() {
						ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(6, 10), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
							ui.Text(formatCustomOneShotCommand(c)).Style(s.Font("monospace"), s.FontSize(12), s.MinWidth(0), wrapCode).Selectable()
						})
					})
				}
				if envNames := strings.Fields(c.Environment); len(envNames) > 0 {
					a.componentPreviewField(fmt.Sprintf(a.t("环境变量 (%d)", "Env vars (%d)"), len(envNames)), func() {
						ui.Row().Style(s.Wrap(true), s.Gap(6), s.MinWidth(0)).Children(func() {
							for _, name := range envNames {
								ui.Badge(name)
							}
						})
					})
				}
				if persistPaths, err := c.PersistPaths(); err == nil && len(persistPaths) > 0 {
					a.componentPreviewField(fmt.Sprintf(a.t("持久化目录 (%d)", "Persistent (%d)"), len(persistPaths)), func() {
						ui.Row().Style(s.Wrap(true), s.Gap(6), s.MinWidth(0)).Children(func() {
							for _, p := range persistPaths {
								ui.Badge(p)
							}
						})
					})
				}
				if len(c.PreStart) > 0 {
					preLabel := fmt.Sprintf(a.t("启动前命令 (%d)", "Pre-start (%d)"), len(c.PreStart))
					if !c.Service() {
						preLabel = fmt.Sprintf(a.t("切换前命令 (%d)", "Pre-switch (%d)"), len(c.PreStart))
					}
					a.componentPreviewField(preLabel, func() {
						ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(6, 10), s.Radius(6), s.Background(s.Palette.Surface), s.Gap(2)).Children(func() {
							for _, line := range c.PreStart {
								ui.Text(line).Style(s.Font("monospace"), s.FontSize(12), s.MinWidth(0), wrapCode).Selectable()
							}
						})
					})
				}
				if len(c.PostStart) > 0 {
					postLabel := fmt.Sprintf(a.t("启动后命令 (%d)", "Post-start (%d)"), len(c.PostStart))
					if !c.Service() {
						postLabel = fmt.Sprintf(a.t("切换后命令 (%d)", "Post-switch (%d)"), len(c.PostStart))
					}
					a.componentPreviewField(postLabel, func() {
						ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(6, 10), s.Radius(6), s.Background(s.Palette.Surface), s.Gap(2)).Children(func() {
							for _, line := range c.PostStart {
								ui.Text(line).Style(s.Font("monospace"), s.FontSize(12), s.MinWidth(0), wrapCode).Selectable()
							}
						})
					})
				}
				if c.Health != "" {
					a.componentPreviewField(a.t("健康检查", "Health check"), func() {
						ui.Text(fmt.Sprintf(a.t("%s（超时 %ds）", "%s (timeout %ds)"), c.Health, c.Seconds())).Style(s.Font("monospace"), s.FontSize(12), s.BreakAll(true))
					})
				}
				if c.Service() {
					a.namedAction(ui.ButtonBase().Style(ghostStyle), "info", func() string {
						if open.Get() {
							return a.t("收起 systemd 服务文件", "Hide systemd unit file")
						}
						return a.t("查看 systemd 服务文件", "View systemd unit file")
					}).Style(s.AlignSelf(s.Start)).OnClick(func() { open.Set(!open.Get()) })
					ui.Show(open.Get, func() {
						ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(10, 12), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
							ui.Text(strings.TrimSpace(systemdUnit(c))).Style(s.Font("monospace"), s.FontSize(12), s.MinWidth(0), wrapCode).Selectable()
						})
					})
				}
			})
		}
		ui.Column().Style(s.Gap(8), s.Padding(12, 16), s.Radius(8), s.Background(s.Palette.Surface)).Children(func() {
			ui.Checkbox(r.autoRollback, a.t("失败时恢复该主机已切换且有旧版本的组件", "Restore changed components on the affected host when an old version is available")).Disabled(a.release.busy)
			ui.Checkbox(r.approveCommands, a.t("我信任构建命令并确认远端配置", "I trust these local commands and approve these remote settings")).Disabled(a.release.busy)
		})
	})
}

func checkApplications(ctx context.Context, store *localstate.Store, p localstate.Project, m projectconfig.Manifest, h localstate.Host, tag string, mixed bool) releaseCheck {
	check := releaseCheck{phase: "ready"}
	if len(m.Builds) > 0 {
		check = checkDockerRelease(ctx, store, p, m, h, tag, mixed)
		if check.phase != "ready" {
			return check
		}
	}
	if h.Fingerprint == "" {
		return releaseCheck{phase: "fingerprint"}
	}
	for _, c := range m.Components {
		tool := strings.Fields(c.Command)[0]
		if !strings.ContainsAny(tool, "/\\\"'=") {
			if _, err := exec.LookPath(tool); err != nil && slices.Contains([]string{"go", "mvn", "gradle", "pnpm", "npm", "yarn", "node"}, tool) {
				return releaseCheck{phase: "component-local", problem: c.Name + " · " + tool}
			}
		}
		if !filepath.IsLocal(c.Workdir) {
			return releaseCheck{phase: "manifest"}
		}
	}
	auth, err := hostAuth(h, "", hostKey{})
	if err != nil {
		return releaseCheck{phase: "credentials"}
	}
	chain, ok := readJumpHosts(ctx, store, h)
	if !ok {
		return releaseCheck{phase: "host-changed"}
	}
	client, closeConn, status, err := connectSSHRoute(ctx, h, h.Fingerprint, auth, chain)
	if err != nil || client == nil {
		return releaseCheck{phase: "remote", status: status}
	}
	defer closeConn()
	if check.dockerID != "" && !matchesReleaseDocker(client, check) {
		return releaseCheck{phase: "docker-changed"}
	}
	platform := linuxPlatform(client)
	if platform == "" || check.platform != "" && check.platform != platform {
		return releaseCheck{phase: "platform"}
	}
	check.platform = platform
	check.jumpHosts = chain
	if len(m.Builds) == 0 {
		check.environment, err = effectiveProjectEnvironment(ctx, store, p.ID, h.ID)
		if err != nil {
			return releaseCheck{phase: "environment"}
		}
	}
	for _, c := range m.Components {
		if _, err := applicationEnvironment(c, check.environment); err != nil {
			return releaseCheck{phase: "environment", problem: c.Name}
		}
		if phase := checkRemoteComponent(client, c); phase != "" {
			return releaseCheck{phase: phase, problem: c.Name}
		}
		check.services = append(check.services, c.Name)
	}
	return check
}

func linuxPlatform(client *ssh.Client) string {
	data, err := remoteCommand(client, "uname", "-sm")
	fields := strings.Fields(string(data))
	if err != nil || len(fields) != 2 || fields[0] != "Linux" {
		return ""
	}
	return releasePlatform(fields[1])
}

func checkRemoteComponent(client *ssh.Client, c projectconfig.Component) string {
	_, err := remoteCommand(client, "sh", "-ec", `
 for t in tar sha256sum readlink realpath bash; do command -v "$t" >/dev/null; done
 test "$(realpath -m "$1")" = "$1"
 d=$1; while ! test -e "$d"; do d=$(dirname "$d"); done
 test -d "$d" && test -w "$d" || exit 1
 case "$2" in [Tt][Cc][Pp]:*) command -v bash; command -v timeout;; [Hh][Tt][Tt][Pp]*) command -v curl;; esac
 `, "check", c.Directory, c.Health)
	if err != nil {
		return "component-tools"
	}
	var absHooks []string
	if !c.Service() && c.Runtime != "" {
		absHooks = append(absHooks, c.Runtime)
	}
	if cmds, parseErr := c.PreStartCommands(); parseErr == nil {
		for _, cmd := range cmds {
			if strings.HasPrefix(cmd.Executable, "/") {
				absHooks = append(absHooks, cmd.Executable)
			}
		}
	}
	if cmds, parseErr := c.PostStartCommands(); parseErr == nil {
		for _, cmd := range cmds {
			if strings.HasPrefix(cmd.Executable, "/") {
				absHooks = append(absHooks, cmd.Executable)
			}
		}
	}
	if c.Service() {
		checkArgs := append([]string{"sh", "-ec", `
 test "$(id -u)" = 0
 uid=$(id -u "$1"); test "$uid" != 0
 # 防止普通账号替换由 root 安装的服务文件。
 d="$3/releases"
 while test "$d" != /; do
   if test -e "$d"; then
     test "$(stat -c %u "$d")" = 0
     test "$((0$(stat -c %a "$d") & 022))" = 0
   fi
   d=$(dirname "$d")
 done
 if test -e "$3/shared" || test -L "$3/shared"; then
   test ! -L "$3/shared" && test -d "$3/shared"
 fi
 test -w /etc/systemd/system
 test -d /run/systemd/system
 command -v systemctl
 if test -n "$2"; then test -x "$2"; fi
 shift 3
 for exe in "$@"; do
   test -x "$exe"
 done
 `, "check", c.User, c.Runtime, c.Directory}, absHooks...)
		_, err = remoteCommand(client, checkArgs...)
		if err != nil {
			return "component-runtime"
		}
	} else if persistPaths, _ := c.PersistPaths(); len(persistPaths) > 0 || len(absHooks) > 0 {
		checkArgs := append([]string{"sh", "-ec", `
 d=$1
 shift
 if test -e "$d/shared" || test -L "$d/shared"; then
   test ! -L "$d/shared" && test -d "$d/shared"
 fi
 for exe in "$@"; do
   test -x "$exe"
 done
 `, "check", c.Directory}, absHooks...)
		_, err = remoteCommand(client, checkArgs...)
		if err != nil {
			return "component-runtime"
		}
	}
	_, err = remoteCommand(client, "sh", "-ec", `
 d=$1
 test ! -L "$d/releases"
 if test -e "$d/current" || test -L "$d/current"; then
 test -L "$d/current"
 test "$(dirname "$(readlink -f "$d/current")")" = "$d/releases"
 test "$(cat "$d/current/owner")" = "$2"
 fi
 if test -n "$3"; then
 f=/etc/systemd/system/$3.service
 if test -e "$f" || test -L "$f"; then
 test ! -L "$f"
 cmp -s "$d/current/unit" "$f"
 else
 test "$(systemctl show -p LoadState --value "$3.service")" = not-found
 fi
 fi
 `, "check", c.Directory, componentOwner(c), c.Unit)
	if err != nil {
		return "component-conflict"
	}
	return ""
}

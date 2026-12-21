package desktop

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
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

func (a *App) componentPreview(r *releaseReview) {
	ui.Column().Style(reviewSection).Children(func() {
		ui.Text(a.t("构建命令与启动顺序", "Build commands and startup order")).Style(section)
		for i := 0; i <= len(r.components); i++ {
			if len(r.check.images) > 0 && i == r.dockerIndex {
				ui.Text("Docker Compose").Style(section)
			}
			if i == len(r.components) {
				break
			}
			c := r.components[i]
			ui.Text(c.Name + " · " + c.Kind + " · " + c.Directory).Style(s.BreakAll(true))
			ui.Text(c.Workdir+" > "+c.Command+" → "+c.Output).Style(muted, s.Font("monospace"), s.BreakAll(true))
			if c.Service() {
				ui.Text(strings.TrimSuffix(c.Unit+".service · "+c.Environment, " · ")).Style(s.BreakAll(true))
				ui.Text(systemdUnit(c)).Style(s.Font("monospace"), s.FontSize(12), s.BreakAll(true)).Selectable()
			}
			if c.Health != "" {
				ui.Text(c.Health).Style(muted, s.BreakAll(true))
			}
		}
		ui.Checkbox(r.autoRollback, a.t("失败时恢复该主机已切换且有旧版本的组件", "Restore changed components on the affected host when an old version is available")).Disabled(a.release.busy)
		ui.Checkbox(r.approveCommands, a.t("我信任构建命令并确认远端配置", "I trust these local commands and approve these remote settings")).Disabled(a.release.busy)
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
	if c.Service() {
		_, err = remoteCommand(client, "sh", "-ec", `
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
 test -w /etc/systemd/system
 test -d /run/systemd/system
 command -v systemctl
 if test -n "$2"; then test -x "$2"; fi
 `, "check", c.User, c.Runtime, c.Directory)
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

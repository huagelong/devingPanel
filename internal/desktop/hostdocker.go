package desktop

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"golang.org/x/crypto/ssh"
)

const dockerSigningKey = "9DC858229FC7DD38854AE2D88D81803C0EBFCD88"
const dockerPackages = "docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin"

const dockerPrerequisites = `set -eu
export LC_ALL=C
stage=41
work=''
trap 'code=$?; if [ -n "$work" ]; then rm -rf -- "$work"; fi; if [ "$code" != 0 ]; then exit "$stage"; fi' EXIT
test "$(id -u)" = 0
. /etc/os-release
test "$ID" = debian && test "$VERSION_ID" = 13 || exit 1
test -d /run/systemd/system
stage=42
for tool in apt-get apt-cache dpkg dpkg-query curl gpg systemctl awk mktemp df; do command -v "$tool" >/dev/null; done
case "$(dpkg --print-architecture)" in amd64|arm64) ;; *) exit 1 ;; esac
stage=43
test "$(df -Pk / | awk 'END {print $4}')" -ge 2097152
stage=44
if command -v docker >/dev/null || command -v dockerd >/dev/null; then exit 1; fi
key=/etc/apt/keyrings/devingpanel-docker.asc
sourcefile=/etc/apt/sources.list.d/devingpanel-docker.sources
pref=/etc/apt/preferences.d/devingpanel-docker.pref
for file in "$key" "$sourcefile" "$pref" /etc/docker/daemon.json /var/run/docker.sock; do
  test ! -e "$file" && test ! -L "$file" || exit 1
done
for pkg in ` + dockerPackages + ` docker.io containerd runc podman-docker; do
  if state=$(dpkg-query -W -f='${Status}' "$pkg" 2>/dev/null); then
    case "$state" in *' not-installed') ;; *) exit 1 ;; esac
  else
    test "$?" = 1
  fi
done
`

const installDocker = dockerPrerequisites + `
umask 022
repo="$1"
domain="$2"
stage=45
work=$(mktemp -d /tmp/devingpanel-XXXXXXXX)
export GNUPGHOME="$work"
curl --proto '=https' --max-time 45 --fail --silent --show-error "$repo/gpg" -o "$work/key.asc"
stage=46
keys=$(gpg --batch --with-colons --show-keys "$work/key.asc")
test "$(printf '%s\n' "$keys" | awk -F: '$1=="pub" {primary=1} $1=="fpr" && primary {print $10;primary=0}')" = '` + dockerSigningKey + `'
stage=47
mkdir -p /etc/apt/keyrings /etc/apt/preferences.d /etc/apt/sources.list.d
set -C
cat "$work/key.asc" > "$key"
printf 'Types: deb\nURIs: %s\nSuites: trixie\nComponents: stable\nArchitectures: %s\nSigned-By: %s\n' "$repo" "$(dpkg --print-architecture)" "$key" > "$sourcefile"
printf 'Package: ` + dockerPackages + `\nPin: origin "%s"\nPin-Priority: 990\n' "$domain" > "$pref"
export DEBIAN_FRONTEND=noninteractive
stage=48
apt-get -o APT::Update::Error-Mode=any update >/dev/null
stage=49
set --
for pkg in ` + dockerPackages + `; do
  version=$(apt-cache policy "$pkg" | awk '/Candidate:/ {print $2}')
  test -n "$version" && test "$version" != '(none)' || exit 1
  apt-cache madison "$pkg" | awk -v repo="$repo" -v version="$version" '$3==version {if ($5==repo) found=1; else other=1} END {exit !(found && !other)}'
  set -- "$@" "$pkg=$version"
done
stage=50
apt-get --no-remove --no-install-recommends -y install "$@" >/dev/null
stage=51
systemctl is-active --quiet docker
test -S /var/run/docker.sock
docker --host unix:///var/run/docker.sock info --format '{{.ID}} {{.Architecture}}'
`

func (a *App) installationFailure(err error) string {
	var exit *ssh.ExitError
	if !errors.As(err, &exit) {
		return ""
	}
	stages := [][2]string{
		{"需要 Debian 13、root 和 systemd。", "Requires Debian 13, root and systemd."},
		{"请检查 apt、curl、gpg 等工具和系统架构。", "Check apt, curl, gpg and CPU architecture."},
		{"根目录至少需要 2 GiB 可用空间。", "Free at least 2 GiB on the root filesystem."},
		{"检测到已有安装、配置或残留文件。请人工核对软件包、密钥和源文件。", "Existing installation or files detected. Inspect packages, keys and sources manually."},
		{"密钥下载失败，请检查临时目录和软件源连接。", "Key download failed. Check temporary storage and repository connectivity."},
		{"签名密钥验证失败，已停止安装。", "Signing key verification failed. Installation stopped."},
		{"写入密钥、软件源或优先级文件失败。", "Could not write the key, source or preferences."},
		{"更新软件包索引失败，请检查源和签名。", "Index update failed. Check sources and signatures."},
		{"无法确认候选软件包来自所选源。", "Could not verify the package source."},
		{"安装软件包失败，请检查 apt 和 dpkg 状态。", "Package installation failed. Check apt and dpkg."},
		{"服务验证失败，请检查 Docker 服务和本机套接字。", "Check the Docker service and local socket."},
	}
	index := exit.ExitStatus() - 41
	if index < 0 || index >= len(stages) {
		return ""
	}
	detail := a.t(stages[index][0], stages[index][1])
	if exit.ExitStatus() >= 47 {
		detail += a.t("可能已部分安装，请人工核对后再操作。", "Setup may be incomplete. Inspect the host before retrying.")
	}
	return detail
}

func (a *App) dockerInstallPanel(host localstate.Host) {
	ui.Text(a.t("远端未安装 Docker。自动安装仅支持 Debian 13 的 root 用户，需要至少 2 GiB 可用空间。", "Docker is missing. Automatic setup requires Debian 13, root and 2 GiB free space.")).Style(muted)
	ui.Link(a.t("查看 Docker 官方安装指南", "Docker installation guide"), "https://docs.docker.com/engine/install/")
	if host.User != "root" || host.Fingerprint == "" {
		return
	}
	ui.Button(a.t("检查并安装 Docker", "Check and install Docker")).Style(s.AlignSelf(s.Start)).Disabled(a.releaseWorkInProgress).OnClick(func() { a.requestDockerInstall(host) })
}

func (a *App) requestDockerInstall(host localstate.Host) {
	if host.User != "root" || host.Fingerprint == "" || a.store == nil || a.releaseWorkInProgress() || a.currentHostObservation(host).result.Status != hostcheck.DockerMissing {
		return
	}
	store := a.store
	a.maintenanceBusy.Set(true)
	target := host.Name + " · " + host.NetworkAddress()
	a.hosts.message.Set(target + a.t(" · 正在检查安装条件", " · Checking prerequisites"))
	options := mygo.MessageOptions{Title: a.t("选择软件源并确认安装 Docker", "Choose a source and install Docker"), Message: target,
		Detail:  dockerPackages + "\nmirrors.cloud.tencent.com / download.docker.com\nGPG · " + dockerSigningKey + "\n\n" + a.t("将在目标主机添加软件源和签名密钥，安装软件包并启动服务。安装会占用磁盘空间，可能改变网络和防火墙规则。", "Adds an apt source and signing key, installs packages and starts services. Installation uses disk space and may change networking and firewall rules."),
		Buttons: []string{a.t("取消", "Cancel"), a.t("腾讯云安装", "Use Tencent"), a.t("官方源安装", "Use Docker")}, DestructiveButtons: []int{1, 2}}
	go func() {
		result := "check"
		var failure error
		defer func() {
			mygo.RunOnMain(func() {
				a.maintenanceBusy.Set(false)
				if reason := a.installationFailure(failure); reason != "" {
					a.hosts.message.Set(target + " · " + reason)
					return
				}
				switch result {
				case "cancel":
					a.hosts.message.Set("")
				case "check":
					a.hosts.message.Set(target + a.t(" · 请检查 SSH、Debian 13、root、systemd、apt、curl、gpg、磁盘空间及已有 Docker 配置。", " · Check SSH, Debian 13, root, systemd, apt, curl, gpg, disk space and existing Docker settings."))
				case "installed":
					a.hosts.message.Set(target + a.t(" · Docker 和 Compose 已就绪。", " · Docker and Compose are ready."))
					a.refreshHostRow(host)
				default:
					a.hosts.message.Set(target + a.t(" · 未确认安装成功。请人工检查 devingpanel-docker 的密钥、软件源、优先级文件、软件包和服务状态。", " · Installation unconfirmed. Inspect the devingpanel-docker key, apt source, preferences, packages and service status."))
				}
			})
		}()
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		client, closeClient, err := connectDiskCleanupHost(ctx, store, host)
		if err == nil {
			_, err = remoteCommand(client, "sh", "-c", dockerPrerequisites)
			failure = err
			closeClient()
		}
		cancel()
		if err != nil {
			return
		}
		result = "cancel"
		reply, err := a.waitForConfirmation(&confirmation{options: options, icons: []string{"download", "download"}})
		if err != nil || reply.Button < 1 || reply.Button > 2 {
			return
		}
		domain, path := "mirrors.cloud.tencent.com", "/docker-ce/linux/debian"
		if reply.Button == 2 {
			domain, path = "download.docker.com", "/linux/debian"
		}
		result = "install"
		mygo.RunOnMain(func() {
			a.hosts.message.Set(target + a.t(" · 正在核对密钥并安装 Docker", " · Verifying the key and installing Docker"))
		})
		ctx, cancel = context.WithTimeout(a.ctx, 15*time.Minute)
		defer cancel()
		client, closeClient, err = connectDiskCleanupHost(ctx, store, host)
		if err != nil {
			return
		}
		defer closeClient()
		data, err := remoteCommand(client, "sh", "-c", installDocker, "install", "https://"+domain+path, domain)
		if err != nil {
			failure = err
			return
		}
		mygo.RunOnMain(func() {
			a.hosts.message.Set(target + a.t(" · 正在核对 Docker 和 Compose", " · Verifying Docker and Compose"))
		})
		checked := hostcheck.InspectDocker(client)
		if checked.Status == hostcheck.Ready && checked.Architecture != "" && strings.TrimSpace(string(data)) == checked.DockerID+" "+checked.Architecture {
			result = "installed"
		}
	}()
}

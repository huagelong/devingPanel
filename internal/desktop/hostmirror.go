package desktop

import (
	"context"
	"encoding/hex"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

const mirrorScript = `import hashlib, json, os, stat, subprocess, sys, tempfile
folder = '/etc/docker'
path = folder + '/daemon.json'
lock = folder + '/.devingpanel-mirror.lock'
mirror, expected = sys.argv[1:]
engine = ['docker','--host','unix:///var/run/docker.sock']
def run(*args):
    return subprocess.check_output(args, stderr=subprocess.DEVNULL, timeout=45).decode().strip()
def unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs): raise ValueError()
    return obj
def read():
    if not os.path.lexists(path): return None
    meta = os.lstat(path)
    if not stat.S_ISREG(meta.st_mode) or meta.st_size > 65536: raise ValueError()
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW), 'rb') as source:
        data = source.read(65537)
        if len(data)>65536: raise ValueError()
        return data
def info():
    identity = run(*engine,'info','--format','{{.ID}}')
    if not identity: raise ValueError()
    mirrors = json.loads(run(*engine,'info','--format','{{json .RegistryConfig.Mirrors}}')) or []
    return identity, [address.rstrip('/') for address in mirrors]
def preview():
    raw = read()
    config = json.loads(raw,object_pairs_hook=unique) if raw is not None else {}
    if type(config) is not dict: raise ValueError()
    identity, active = info()
    if config.get('registry-mirrors') in ([mirror],[mirror+'/']) and active == [mirror]: return 'same',None,None,None
    if run(*engine,'ps','-q'): return 'busy',None,None,None
    config['registry-mirrors'] = [mirror]
    data = json.dumps(config,allow_nan=False).encode()
    if len(data)>65536: raise ValueError()
    digest = hashlib.sha256(json.dumps([identity,active,mirror]).encode()+b'\x00'+(raw or b'')).hexdigest()
    return digest,raw,data,(identity,active)
def stage(data):
    with tempfile.NamedTemporaryFile(dir=folder, prefix='.devingpanel-',delete=False) as tmp:
        tmp.write(data)
        tmp.flush()
        os.fsync(tmp.fileno())
        return tmp.name
def apply():
    os.mkdir(lock,0o700)
    pending = None
    uncertain = False
    try:
        digest,raw,data,previous = preview()
        if digest != expected: return 'changed'
        pending = stage(data)
        run('dockerd','--validate','--config-file',pending)
        if preview()[0] != expected: return 'changed'
        if raw is not None:
            backup = stage(raw)
            os.replace(backup,backup+'.bak')
        if read()!=raw or run(*engine,'ps','-q'): return 'changed'
        uncertain = True
        os.replace(pending,path)
        pending = None
        try:
            run('systemctl','restart','docker')
            if info() != (previous[0],[mirror]): raise ValueError()
        except (subprocess.CalledProcessError,ValueError):
            if read()!=data: return 'uncertain'
            if raw is None: os.unlink(path)
            else: os.replace(stage(raw),path)
            run('systemctl','restart','docker')
            if info()!=previous: return 'uncertain'
            uncertain = False
            return 'restored'
        uncertain = False
        return 'ok'
    finally:
        if pending and os.path.exists(pending): os.unlink(pending)
        if not uncertain: os.rmdir(lock)
try:
    meta = os.lstat(folder)
    if os.getuid()!=0 or not stat.S_ISDIR(meta.st_mode) or meta.st_uid!=0 or meta.st_mode & 0o022: raise ValueError()
    if os.path.lexists(lock): print('locked')
    elif expected: print(apply())
    else: print(preview()[0])
except Exception:
    print('uncertain' if os.path.lexists(lock) else 'invalid')
`

func (a *App) mirrorPanel(host localstate.Host) {
	address := ui.NewSignal("")
	ui.Column().Style(panel).Children(func() {
		ui.Text(a.t("Docker Hub 镜像源", "Docker Hub mirror")).Style(section)
		ui.Text(a.t("仅填写可信的 HTTPS 地址。镜像源能看到拉取请求，也会影响镜像内容。远端需要 Python 3。", "Use a trusted HTTPS endpoint. Mirrors see pull requests and can affect image contents. Requires Python 3 on the host.")).Style(muted)
		ui.TextInput(address).Placeholder("https://mirror.example.com").Label(a.t("镜像源地址", "Mirror URL")).Disabled(a.releaseWorkInProgress)
		ui.Button(a.t("检查并配置镜像源", "Check and configure mirror")).Style(s.AlignSelf(s.Start)).Disabled(a.releaseWorkInProgress).OnClick(func() {
			value := strings.TrimSuffix(strings.TrimSpace(address.Get()), "/")
			domain, err := registryAddress(value)
			if err != nil || !strings.HasPrefix(value, "https://") {
				a.notify(a.t("请输入 HTTPS 镜像源地址，不含路径和凭据。", "Enter an HTTPS mirror URL without a path or credentials."), false)
				return
			}
			a.configureMirror(host, "https://"+domain)
		})
	})
}

func (a *App) configureMirror(host localstate.Host, mirror string) {
	if a.store == nil || a.releaseWorkInProgress() || host.User != "root" || host.Fingerprint == "" || a.currentHostObservation(host).result.Status != hostcheck.Ready {
		return
	}
	store := a.store
	a.maintenanceBusy.Set(true)
	target := environmentHostLabel(host)
	a.hosts.message.Set(target + a.t(" · 正在检查镜像源配置", " · Checking mirror configuration"))
	options := mygo.MessageOptions{Parent: a.window, Title: a.t("替换镜像源并重启 Docker？", "Replace mirrors and restart Docker?"), Message: target + "\n" + mirror,
		Detail: a.t("将替换全部 registry-mirrors，保留其他配置并重启 Docker。镜像源能看到拉取请求并影响镜像内容。请确认地址可信，且无人同时修改配置。", "Replaces all registry-mirrors, keeps other settings and restarts Docker. The mirror sees pull requests and can affect content. Verify trust and exclusive access."), Buttons: []string{a.t("取消", "Cancel"), a.t("替换并重启", "Replace and restart")}, DestructiveButtons: []int{1}}
	go func() {
		request := func(expected string) string {
			ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
			defer cancel()
			client, closeClient, err := connectDiskCleanupHost(ctx, store, host)
			if err != nil {
				return "invalid"
			}
			defer closeClient()
			output, err := remoteCommand(client, "python3", "-I", "-c", mirrorScript, mirror, expected)
			if err != nil {
				if expected != "" {
					return "uncertain"
				}
				return "invalid"
			}
			return strings.TrimSpace(string(output))
		}
		result := request("")
		if _, err := hex.DecodeString(result); len(result) == 64 && err == nil {
			reply, err := a.confirmAction(options, "refresh")
			if err == nil && reply.Button == 1 && a.ctx.Err() == nil {
				mygo.RunOnMain(func() {
					a.hosts.message.Set(target + a.t(" · 正在验证配置并重启 Docker", " · Validating settings and restarting Docker"))
				})
				result = request(result)
			} else {
				result = "cancel"
			}
		}
		mygo.RunOnMain(func() {
			a.maintenanceBusy.Set(false)
			message := a.t("检查失败，请核对 SSH、Python 3、Docker 和 /etc/docker/daemon.json。", "Check SSH, Python 3, Docker and /etc/docker/daemon.json.")
			switch result {
			case "cancel":
				a.hosts.message.Set("")
				return
			case "same":
				message = a.t("镜像源已生效，无需重启。", "Mirror already active. No restart needed.")
			case "busy":
				message = a.t("存在运行中的容器，已阻止重启。", "Containers are running. Restart blocked.")
			case "changed":
				message = a.t("主机状态或配置已变化，已停止。", "Host state or settings changed. Stopped.")
			case "ok":
				message = a.t("已重启 Docker 并核对镜像源。", "Docker restarted and mirror verified.")
				a.refreshHostRow(host)
			case "restored":
				message = a.t("镜像源变更失败，已恢复原配置并重启。", "Change failed. Restored previous settings and restarted Docker.")
			case "locked", "uncertain":
				message = a.t("操作未确认，请人工核对 Docker 和 /etc/docker 下的配置、备份及 .devingpanel-mirror.lock。", "Check Docker and the configuration, backup and .devingpanel-mirror.lock under /etc/docker manually.")
			}
			a.hosts.message.Set("")
			a.notify(target+" · "+message, result == "same" || result == "ok")
		})
	}()
}

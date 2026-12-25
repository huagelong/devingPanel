package desktop

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func applicationEnvironment(c projectconfig.Component, values map[string]string) (string, error) {
	vars, err := c.Variables()
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, key := range slices.Sorted(maps.Keys(vars)) {
		v, ok := values[vars[key]]
		if !ok || strings.ContainsAny(v, "\x00\r\n") {
			return "", errors.New("missing or multiline variable")
		}
		fmt.Fprintf(&out, "%s=\"%s\"\n", key, strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(v))
	}
	return out.String(), nil
}

func componentOwner(c projectconfig.Component) string { return "devingPanel/" + c.Name + "/" + c.Unit }

func formatSystemdHookLines(directive string, cmds []projectconfig.PreStartCommand, dir string, escape *strings.Replacer) string {
	var out strings.Builder
	for _, cmd := range cmds {
		exe := cmd.Executable
		if strings.HasPrefix(exe, "./") {
			exe = dir + "/app/" + strings.TrimPrefix(exe, "./")
		}
		prefix := ""
		if cmd.IgnoreFailure {
			prefix = "-"
		}
		line := prefix + exe
		for _, arg := range cmd.Args {
			line += " \"" + escape.Replace(arg) + "\""
		}
		out.WriteString(directive + "=" + line + "\n")
	}
	return out.String()
}

func customOneShotCommand(c projectconfig.Component) projectconfig.PreStartCommand {
	if c.Runtime != "" {
		args := append(append(strings.Fields(c.Options), "./"+c.Entry), strings.Fields(c.Args)...)
		return projectconfig.PreStartCommand{Executable: c.Runtime, Args: args}
	}
	return projectconfig.PreStartCommand{Executable: "./" + c.Entry, Args: strings.Fields(c.Args)}
}

func formatCustomOneShotCommand(c projectconfig.Component) string {
	cmd := customOneShotCommand(c)
	return strings.Join(append([]string{cmd.Executable}, cmd.Args...), " ")
}

func formatStaticHookFile(cmds []projectconfig.PreStartCommand) string {
	if len(cmds) == 0 {
		return ""
	}
	var out strings.Builder
	for _, cmd := range cmds {
		ignore := "0"
		if cmd.IgnoreFailure {
			ignore = "1"
		}
		out.WriteString(ignore + "\t" + cmd.Executable)
		for _, arg := range cmd.Args {
			out.WriteString("\t" + arg)
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func systemdUnit(c projectconfig.Component) string {
	dir := c.Directory + "/current"
	executable := dir + "/app/app"
	var args []string
	var stopPolicy string
	switch c.Kind {
	case "java":
		// JVM 收到 systemd 的 SIGTERM 后可能以 143 退出，正常停服不应标记为失败。
		stopPolicy = "SuccessExitStatus=143\n"
		executable = c.Runtime
		args = append(strings.Fields(c.Options), "-jar", "app.jar")
	case "node":
		executable = c.Runtime
		args = append(strings.Fields(c.Options), "./"+c.Entry)
	case "custom":
		if c.Runtime != "" {
			executable = c.Runtime
			args = append(strings.Fields(c.Options), "./"+c.Entry)
		} else {
			executable = dir + "/app/" + c.Entry
		}
	}
	// systemd 自行解析参数，此处不通过 shell，转义变量和说明符。
	escape := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%", "$", "$$")
	var preStartLines, postStartLines string
	if preStarts, err := c.PreStartCommands(); err == nil {
		preStartLines = formatSystemdHookLines("ExecStartPre", preStarts, dir, escape)
	}
	if postStarts, err := c.PostStartCommands(); err == nil {
		postStartLines = formatSystemdHookLines("ExecStartPost", postStarts, dir, escape)
	}
	for _, arg := range append(args, strings.Fields(c.Args)...) {
		executable += " \"" + escape.Replace(arg) + "\""
	}
	return fmt.Sprintf(`[Unit]
Description=devingPanel %s
After=network.target

[Service]
Type=exec
User=%s
WorkingDirectory=%s/app
Environment=HOME=%s/shared
EnvironmentFile=%s/env
%sExecStart=%s
%s%sRestart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
`, c.Name, c.User, dir, c.Directory, dir, preStartLines, executable, postStartLines, stopPolicy)
}

var versionToken = regexp.MustCompile(`^[A-Za-z0-9_-]{20,64}$`)

func versionPath(v localstate.ComponentVersion) string {
	return path.Join(v.Directory, "releases", v.Version)
}

func currentVersion(client *ssh.Client, dir string) (string, error) {
	data, err := remoteCommand(client, "sh", "-ec", `
 if test -L "$1/current"; then readlink -f "$1/current";else test ! -e "$1/current";fi`, "current", dir)
	if err != nil {
		return "", err
	}
	target := strings.TrimSpace(string(data))
	if target == "" {
		return "", nil
	}
	if path.Dir(target) != dir+"/releases" || !versionToken.MatchString(path.Base(target)) {
		return "", errors.New("unknown current link")
	}
	return path.Base(target), nil
}

// 在目标机计算解包后的目录摘要，包含权限、服务文件、环境文件和链接目标。
func componentDigest(client *ssh.Client, v localstate.ComponentVersion) (string, error) {
	if !versionToken.MatchString(v.Version) {
		return "", errors.New("invalid release directory")
	}
	data, err := remoteCommand(client, "bash", "-euo", "pipefail", "-c", `
 test "$(realpath "$1")" = "$1"
 cd "$1"
 tar --sort=name --mtime=@0 --numeric-owner --owner=0 --group=0 -cf - . | sha256sum`, "digest", versionPath(v))
	fields := strings.Fields(string(data))
	if err != nil || len(fields) != 2 || len(fields[0]) != 64 {
		return "", errors.New("cannot verify deployed files")
	}
	return fields[0], nil
}

func uploadComponent(client *ssh.Client, files *sftp.Client, c projectconfig.Component, b componentBundle, v *localstate.ComponentVersion, values map[string]string, report func(int)) error {
	if phase := checkRemoteComponent(client, c); phase != "" {
		return errors.New(phase)
	}
	env, err := applicationEnvironment(c, values)
	if err != nil {
		return err
	}
	dir := versionPath(*v)
	if _, err := remoteCommand(client, "sh", "-ec", `
 umask 022
 mkdir -p "$1/releases"
 test "$(realpath "$1/releases")" = "$1/releases"
 umask 077
 mkdir "$2"
 umask 022
 mkdir "$2/app"
 `, "stage", c.Directory, dir); err != nil {
		return err
	}
	f, err := os.Open(b.file)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := uploadFile(files, dir+"/package.tgz", f, &archiveUploadProgress{size: b.size, report: report}); err != nil {
		return err
	}
	unit := ""
	uploads := map[string]string{"env": env, "owner": componentOwner(c)}
	if c.Service() {
		unit = systemdUnit(c)
	} else {
		preCmds, err := c.PreStartCommands()
		if err != nil {
			return err
		}
		postCmds, err := c.PostStartCommands()
		if err != nil {
			return err
		}
		if c.Kind == "custom" {
			uploads["run"] = formatStaticHookFile([]projectconfig.PreStartCommand{customOneShotCommand(c)})
		}
		if text := formatStaticHookFile(preCmds); text != "" {
			uploads["pre_start"] = text
		}
		if text := formatStaticHookFile(postCmds); text != "" {
			uploads["post_start"] = text
		}
	}
	uploads["unit"] = unit
	for file, text := range uploads {
		if err := uploadFile(files, dir+"/"+file, strings.NewReader(text), nil); err != nil {
			return err
		}
	}
	_, err = remoteCommand(client, "sh", "-ec", `
 cd "$1"
 printf '%s  package.tgz\n' "$2" | sha256sum -c -
 umask 022
 tar --no-same-owner --no-same-permissions -xzf package.tgz -C app
 rm -- package.tgz
 chmod 755 .
 `, "extract", dir, b.digest)
	if err != nil {
		return err
	}
	persistPaths, err := c.PersistPaths()
	if err != nil {
		return err
	}
	if c.Service() {
		cmdArgs := append([]string{"sh", "-ec", `
 d=$1; rel=$2; user=$3
 shift 3
 shared="$d/shared"
 app="$rel/app"
 uid=$(id -u "$user")
 gid=$(id -g "$user")
 mkdir -p "$shared"
 test ! -L "$shared"
 chown "$uid:$gid" "$shared"
 shared_real=$(realpath "$shared")
 for p in "$@"; do
   target="$shared/$p"
   link="$app/$p"
   test ! -L "$target"
   case "$(realpath -m "$target")" in "$shared_real/"*) ;; *) exit 1;; esac
   if test ! -e "$target"; then
     mkdir -p "$target"
     if test -d "$link" && test ! -L "$link"; then
       cp -a "$link/." "$target/"
     fi
     chown -R "$uid:$gid" "$target"
   else
     test -d "$target" && test ! -L "$target"
     chown "$uid:$gid" "$target"
   fi
   parent=$(dirname "$p")
   while test "$parent" != "." && test "$parent" != "/"; do
     chown "$uid:$gid" "$shared/$parent"
     parent=$(dirname "$parent")
   done
   if test -e "$link" || test -L "$link"; then
     rm -rf -- "$link"
   fi
   mkdir -p "$(dirname "$link")"
   ln -s "$target" "$link"
 done
 `, "persist", c.Directory, dir, c.User}, persistPaths...)
		if _, err := remoteCommand(client, cmdArgs...); err != nil {
			return err
		}
	} else if len(persistPaths) > 0 {
		cmdArgs := append([]string{"sh", "-ec", `
 d=$1; rel=$2
 shift 2
 shared="$d/shared"
 app="$rel/app"
 mkdir -p "$shared"
 test ! -L "$shared"
 shared_real=$(realpath "$shared")
 for p in "$@"; do
   target="$shared/$p"
   link="$app/$p"
   test ! -L "$target"
   case "$(realpath -m "$target")" in "$shared_real/"*) ;; *) exit 1;; esac
   if test ! -e "$target"; then
     mkdir -p "$target"
     if test -d "$link" && test ! -L "$link"; then
       cp -a "$link/." "$target/"
     fi
   else
     test -d "$target" && test ! -L "$target"
   fi
   if test -e "$link" || test -L "$link"; then
     rm -rf -- "$link"
   fi
   mkdir -p "$(dirname "$link")"
   ln -s "$target" "$link"
 done
 `, "persist", c.Directory, dir}, persistPaths...)
		if _, err := remoteCommand(client, cmdArgs...); err != nil {
			return err
		}
	}
	v.FilesDigest, err = componentDigest(client, *v)
	return err
}

func componentIntact(client *ssh.Client, v localstate.ComponentVersion) bool {
	digest, err := componentDigest(client, v)
	return err == nil && digest == v.FilesDigest
}

var errComponentChanged = errors.New("component files changed")

func switchComponent(client *ssh.Client, v localstate.ComponentVersion, previous string) error {
	if !versionToken.MatchString(v.Version) || v.FilesDigest == "" {
		return errComponentChanged
	}
	old := ""
	if previous != "" {
		old = v.Directory + "/releases/" + previous
	}
	_, err := remoteCommand(client, "bash", "-euo", "pipefail", "-c", `
 d=$1; next=$2; unit=$3; old=$4; expected=$5; timeout_sec=$6
 test "$(realpath "$next")" = "$next"
 if test -n "$unit"; then
   test "$(id -u)" = 0
   p="$d/releases"
   while test "$p" != /; do
     if test -e "$p"; then
       test "$(stat -c %u "$p")" = 0
       test "$((0$(stat -c %a "$p") & 022))" = 0
     fi
     p=$(dirname "$p")
   done
   test "$(stat -c %u "$next")" = 0
   test "$(stat -c %u "$next/unit")" = 0
 fi
 got=$(cd "$next" && tar --sort=name --mtime=@0 --numeric-owner --owner=0 --group=0 -cf - . | sha256sum)
 test "${got%% *}" = "$expected" || exit 42
 if test -n "$old"; then
   test -L "$d/current"
   test "$(readlink -f "$d/current")" = "$old"
   cmp "$next/owner" "$old/owner"
 else
   test ! -e "$d/current"
   test ! -L "$d/current"
 fi
 if test -n "$unit"; then
   file="/etc/systemd/system/$unit.service"
   test ! -L "$file"
   if test -e "$file"; then
     test -n "$old"
     cmp -s "$file" "$old/unit" || cmp -s "$file" "$next/unit" || exit 1
   else
     test "$(systemctl show -p LoadState --value "$unit.service")" = not-found
   fi
 fi
 run_hooks() {
   local hook_file="$1" workdir="$2" env_file="$3" shared_dir="$4" timeout_sec="$5"
   test -f "$hook_file" || return 0
   while IFS=$'\t' read -r -a parts; do
     test "${#parts[@]}" -ge 2 || continue
     local ignore="${parts[0]}"
     local exe="${parts[1]}"
     run_one() {
       cd "$workdir" || return 1
       if test -d "$shared_dir"; then
         export HOME="$shared_dir"
       fi
       if test -s "$env_file"; then
         local line k v
         while IFS= read -r line; do
           test -n "$line" || continue
           k="${line%%=*}"
           v="${line#*=}"
           v="${v#\"}"
           v="${v%\"}"
           IFS= read v <<< "$v"
           export "$k=$v"
         done < "$env_file"
       fi
       if test -n "$timeout_sec" && command -v timeout >/dev/null 2>&1; then
         if test "${#parts[@]}" -gt 2; then
           timeout "$timeout_sec" "$exe" "${parts[@]:2}"
         else
           timeout "$timeout_sec" "$exe"
         fi
       else
         if test "${#parts[@]}" -gt 2; then
           "$exe" "${parts[@]:2}"
         else
           "$exe"
         fi
       fi
     }
     if test "$ignore" = "1"; then
       (run_one) || true
     else
       (run_one)
     fi
   done < "$hook_file"
 }
 if test -z "$unit"; then
   run_hooks "$next/pre_start" "$next/app" "$next/env" "$d/shared" "$timeout_sec"
 fi
 tmp="$d/.current-$$"
 ln -s "$next" "$tmp"
 mv -Tf "$tmp" "$d/current"
 if test -n "$unit"; then
   if ! cmp -s "$next/unit" "$file"; then
     if ! install -m 0644 "$next/unit" "$file"; then
       if test -n "$old"; then
         ln -s "$old" "$tmp" && mv -Tf "$tmp" "$d/current"
       else
         rm -f "$d/current"
       fi
       exit 1
     fi
     systemctl daemon-reload
   fi
   systemctl is-enabled --quiet "$unit.service" || systemctl enable "$unit.service"
   systemctl restart "$unit.service"
 else
   run_hooks "$next/run" "$d/current/app" "$next/env" "$d/shared" "$timeout_sec"
   run_hooks "$next/post_start" "$d/current/app" "$next/env" "$d/shared" "$timeout_sec"
 fi
 `, "activate", v.Directory, versionPath(v), v.Unit, old, v.FilesDigest, strconv.Itoa(max(1, v.Timeout)))
	var exit *ssh.ExitError
	if errors.As(err, &exit) && exit.ExitStatus() == 42 {
		return errComponentChanged
	}
	return err
}

func applicationProbe(v localstate.ComponentVersion) []string {
	if v.Health == "" {
		return nil
	}
	if strings.HasPrefix(strings.ToLower(v.Health), "tcp://") {
		u, err := url.Parse(v.Health)
		if err != nil {
			return []string{"false"}
		}
		return []string{"timeout", "3", "bash", "-c", `exec 3<>"/dev/tcp/$1/$2"`, "probe", u.Hostname(), u.Port()}
	}
	return []string{"curl", "-q", "-g", "--proto", "=http,https", "--noproxy", "*", "--fail", "--silent", "--max-time", "3", "--output", "/dev/null", "--", v.Health}
}

func checkApplication(client *ssh.Client, v localstate.ComponentVersion) error {
	data, err := currentVersion(client, v.Directory)
	if err != nil {
		return err
	}
	if data != v.Version {
		return errors.New("version mismatch")
	}
	if v.Unit != "" {
		_, err := remoteCommand(client, "sh", "-ec", `
 systemctl is-active --quiet "$1.service"
 cmp -s "/etc/systemd/system/$1.service" "$2/unit"
 pid=$(systemctl show -p MainPID --value "$1.service")
 test "$(readlink -f "/proc/$pid/cwd")" = "$2/app"
 `, "verify", v.Unit, versionPath(v))
		if err != nil {
			return err
		}
	}
	if cmd := applicationProbe(v); len(cmd) > 0 {
		_, err = remoteCommand(client, cmd...)
	}
	return err
}

func waitForApplication(ctx context.Context, client *ssh.Client, v localstate.ComponentVersion) error {
	deadline := time.Now().Add(time.Duration(v.Timeout) * time.Second)
	for {
		err := checkApplication(client, v)
		var exit *ssh.ExitError
		if err == nil || !errors.As(err, &exit) || !time.Now().Before(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func cleanupApplication(ctx context.Context, store *localstate.Store, item localstate.RetentionVersion, hosts []localstate.Host, remove bool) cleanupOutcome {
	v := *item.Component
	i := slices.IndexFunc(hosts, func(h localstate.Host) bool {
		return h.ID == item.HostID && h.Fingerprint != "" && h.Fingerprint == item.ComponentHostKey
	})
	if i < 0 || !versionToken.MatchString(v.Version) || v.State != "healthy" {
		return cleanupSkipped
	}
	if pending, err := store.PendingDeployment(ctx, item.ProjectID, item.HostID); pending || err != nil {
		return cleanupSkipped
	}
	h := hosts[i]
	auth, err := hostAuth(h, "", hostKey{})
	if err != nil {
		return cleanupRetry
	}
	client, disconnect, _, err := connectSSHHost(ctx, store, h, h.Fingerprint, auth)
	if err != nil || client == nil {
		return cleanupRetry
	}
	defer disconnect()
	return cleanupConnectedApplication(ctx, store, client, item, remove)
}

func cleanupConnectedApplication(ctx context.Context, store *localstate.Store, client *ssh.Client, item localstate.RetentionVersion, remove bool) cleanupOutcome {
	v := *item.Component
	active, err := currentVersion(client, v.Directory)
	if err != nil || active == "" || active == v.Version || !componentIntact(client, v) {
		return cleanupSkipped
	}
	// readlink -f 也会返回已失效链接的目标名。清理前确认当前目录存在且仍属于同一组件。
	owner := "devingPanel/" + v.Name + "/" + v.Unit
	if _, err := remoteCommand(client, "sh", "-ec", `
 test -d "$1/current/app"
 test "$(cat "$1/current/owner")" = "$2"
 `, "active", v.Directory, owner); err != nil {
		return cleanupSkipped
	}
	if !remove {
		return cleanupComplete
	}
	// 仅移除客户端记录且内容未被改动的独立版本目录。再次确认当前版本和进程工作目录。
	_, err = remoteCommand(client, "sh", "-ec", `
 d=$1; target="$1/releases/$2"
 test "$(realpath "$target")" = "$target"
 test "$(cat "$target/owner")" = "$3"
 test -L "$d/current"
 test -d "$d/current/app"
 test "$(cat "$d/current/owner")" = "$3"
 test "$(readlink -f "$d/current")" = "$d/releases/$4"
 test "$2" != "$4"
 if test -n "$5"; then
   pid=$(systemctl show -p MainPID --value "$5.service")
   if test "$pid" != 0; then
     cwd=$(readlink -f "/proc/$pid/cwd")
     case "$cwd/" in "$target/"*) exit 1;; esac
   fi
 fi
 rm -r --one-file-system -- "$target"
 `, "clean", v.Directory, v.Version, owner, active, v.Unit)
	if err != nil || store.MarkComponentRemoved(ctx, item.ID, v.Version) != nil {
		return cleanupRetry
	}
	return cleanupComplete
}

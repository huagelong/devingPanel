package projectconfig

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

type Component struct {
	Name        string `yaml:"name,omitempty" json:"name"`
	Kind        string `yaml:"kind,omitempty" json:"kind"`
	Workdir     string `yaml:"workdir,omitempty" json:"workdir"`
	Command     string `yaml:"command,omitempty" json:"command"`
	Output      string `yaml:"output,omitempty" json:"output"`
	Directory   string `yaml:"directory,omitempty" json:"directory"`
	Unit        string `yaml:"unit,omitempty" json:"unit"`
	User        string `yaml:"user,omitempty" json:"user"`
	Runtime     string `yaml:"runtime,omitempty" json:"runtime"`
	Entry       string `yaml:"entry,omitempty" json:"entry"`
	Options     string `yaml:"options,omitempty" json:"options"`
	Args        string `yaml:"args,omitempty" json:"args"`
	Environment string `yaml:"environment,omitempty" json:"environment"`
	Health      string `yaml:"health,omitempty" json:"health"`
	Timeout     string `yaml:"timeout,omitempty" json:"timeout"`
}

var (
	linuxPath = regexp.MustCompile(`^/[A-Za-z0-9_./+-]+$`)
	linuxUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	unitName  = regexp.MustCompile(`^[a-zA-Z][A-Za-z0-9_.-]{0,119}$`)
)

func (c Component) Service() bool { return c.Kind != "static" }
func (c Component) Seconds() int {
	if c.Timeout == "" {
		return 60
	}
	n, _ := strconv.Atoi(c.Timeout)
	return n
}

// 环境变量只保存映射。例 DB_URL=ORDER_DB_URL 从项目或主机变量取值。
func (c Component) Variables() (map[string]string, error) {
	result := map[string]string{}
	for _, pair := range strings.Fields(c.Environment) {
		key, name, has := strings.Cut(pair, "=")
		if !has {
			name = key
		}
		if !variableName.MatchString(key) || !variableName.MatchString(name) || result[key] != "" {
			return nil, errors.New("环境变量请填写变量名或 名称=引用名，用空格分隔")
		}
		result[key] = name
	}
	return result, nil
}

func (c Component) Validate() error {
	if !unitName.MatchString(c.Name) || strings.EqualFold(c.Name, "compose") {
		return errors.New("组件名须以字母开头，不能使用 compose")
	}
	if c.Workdir != "." && !validProjectPath(c.Workdir) || !validProjectPath(c.Output) || !validText(c.Command) || strings.ContainsAny(c.Command, "\x00\r\n") {
		return errors.New("请检查工作目录、单行构建命令和产物相对路径")
	}
	if !linuxPath.MatchString(c.Directory) || path.Clean(c.Directory) != c.Directory || strings.Count(c.Directory, "/") < 2 {
		return errors.New("部署目录须为独立的 Linux 绝对路径，如 /opt/apps/api")
	}
	switch c.Kind {
	case "java", "go", "node", "custom":
		if !unitName.MatchString(c.Unit) || strings.HasSuffix(c.Unit, ".service") || !linuxUser.MatchString(c.User) || c.User == "root" {
			return errors.New("请填写服务名（不含 .service）和非 root 运行账号")
		}
		if (c.Kind == "go" && (c.Runtime != "" || c.Options != "" || c.Entry != "")) ||
			(c.Kind == "java" && c.Entry != "") ||
			(c.Kind == "custom" && (c.Runtime != "" || c.Options != "")) {
			return errors.New("当前组件类型不支持填写未使用的运行时、参数或入口字段")
		}
		if (c.Kind == "java" || c.Kind == "node") && (!linuxPath.MatchString(c.Runtime) || path.Clean(c.Runtime) != c.Runtime) {
			return errors.New("请填写 Java 或 Node 的绝对路径")
		}
		if (c.Kind == "node" || c.Kind == "custom") && (!validProjectPath(c.Entry) || !linuxPath.MatchString("/"+c.Entry)) {
			return errors.New("请填写产物目录内的启动文件")
		}
		if strings.ContainsAny(c.Options+c.Args, "\r\n\x00") {
			return errors.New("启动参数不能换行")
		}
		if _, err := c.Variables(); err != nil {
			return err
		}
	case "static":
		if c.Environment != "" || c.Unit != "" || c.User != "" || c.Runtime != "" || c.Options != "" || c.Args != "" || c.Entry != "" {
			return errors.New("静态网站不使用服务配置")
		}
	default:
		return errors.New("不支持的组件类型")
	}
	if c.Seconds() < 1 || c.Seconds() > 600 {
		return errors.New("检查超时应为 1–600 秒")
	}
	if c.Health != "" {
		u, err := url.Parse(c.Health)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
			return errors.New("请使用目标主机的本地 HTTP 或 TCP 地址，不含凭据和查询参数")
		}
		if u.Scheme == "tcp" {
			h, p, err := net.SplitHostPort(u.Host)
			n, _ := strconv.Atoi(p)
			if err != nil || h == "::1" || n < 1 || n > 65535 || u.Path != "" {
				return errors.New("示例 tcp://127.0.0.1:8080")
			}
		} else if u.Scheme != "http" && u.Scheme != "https" {
			return errors.New("检查地址仅支持 http、https 和 tcp")
		}
		if !strings.HasPrefix(c.Health, u.Scheme+"://") {
			return errors.New("检查地址协议须使用小写")
		}
		if strings.ContainsAny(u.Path, "[]{}") || strings.ContainsAny(c.Health, "{}") {
			return errors.New("检查地址不能包含通配符字符")
		}
	}
	return nil
}

func (m Manifest) validateComponents() error {
	if len(m.Components) > 30 {
		return errors.New("应用组件不能超过 30 个")
	}
	if m.DockerIndex < 0 || m.DockerIndex > len(m.Components) {
		return errors.New("Compose 的执行位置须在 0 和应用组件数量之间")
	}
	for i, c := range m.Components {
		if err := c.Validate(); err != nil {
			return fmt.Errorf("第 %d 个组件 %s：%w", i+1, c.Name, err)
		}
		for _, other := range m.Components[:i] {
			if strings.EqualFold(c.Name, other.Name) || c.Service() && c.Unit == other.Unit || strings.HasPrefix(c.Directory+"/", other.Directory+"/") || strings.HasPrefix(other.Directory+"/", c.Directory+"/") {
				return fmt.Errorf("组件 %s 与 %s 的名称、服务名或部署路径冲突", other.Name, c.Name)
			}
		}
	}
	return nil
}

// Compose 作为整体勾选，过滤组件后保持相对执行顺序。
func (m Manifest) Selected(skip []string) Manifest {
	if len(skip) == 0 {
		return m
	}
	omitted := map[string]bool{}
	for _, name := range skip {
		omitted[name] = true
	}
	result := m
	result.Components = nil
	result.DockerIndex = 0
	if omitted["compose"] {
		result.Builds = nil
		result.Deploy = Deploy{}
	}
	for i, c := range m.Components {
		if omitted[c.Name] {
			continue
		}
		if i < m.DockerIndex && len(result.Builds) > 0 {
			result.DockerIndex++
		}
		result.Components = append(result.Components, c)
	}
	return result
}

package projectconfig

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"slices"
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
	Args        string   `yaml:"args,omitempty" json:"args"`
	Environment string   `yaml:"environment,omitempty" json:"environment"`
	Persist     string   `yaml:"persist,omitempty" json:"persist,omitempty"`
	PreStart    []string `yaml:"pre_start,omitempty" json:"pre_start,omitempty"`
	PostStart   []string `yaml:"post_start,omitempty" json:"post_start,omitempty"`
	Health      string   `yaml:"health,omitempty" json:"health"`
	Timeout     string   `yaml:"timeout,omitempty" json:"timeout"`
}

type PreStartCommand struct {
	IgnoreFailure bool
	Executable    string
	Args          []string
}

func (c Component) Equal(other Component) bool {
	return c.Name == other.Name &&
		c.Kind == other.Kind &&
		c.Workdir == other.Workdir &&
		c.Command == other.Command &&
		c.Output == other.Output &&
		c.Directory == other.Directory &&
		c.Unit == other.Unit &&
		c.User == other.User &&
		c.Runtime == other.Runtime &&
		c.Entry == other.Entry &&
		c.Options == other.Options &&
		c.Args == other.Args &&
		c.Environment == other.Environment &&
		c.Persist == other.Persist &&
		slices.Equal(c.PreStart, other.PreStart) &&
		slices.Equal(c.PostStart, other.PostStart) &&
		c.Health == other.Health &&
		c.Timeout == other.Timeout
}

var (
	linuxPath = regexp.MustCompile(`^/[A-Za-z0-9_./+-]+$`)
	linuxUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	unitName  = regexp.MustCompile(`^[a-zA-Z][A-Za-z0-9_.-]{0,119}$`)
)

func (c Component) Service() bool {
	if c.Kind == "static" {
		return false
	}
	if c.Kind == "custom" {
		return c.Unit != ""
	}
	return true
}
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

func isDisallowedPersistSegment(seg string) bool {
	base := strings.ToLower(seg)
	return base == ".git" || base == ".npmrc" || base == ".env" || strings.HasPrefix(base, ".env.")
}

// PersistPaths 返回经过校验的相对持久化目录路径列表（空格分隔）。
func (c Component) PersistPaths() ([]string, error) {
	tokens := strings.Fields(c.Persist)
	if len(tokens) > 20 {
		return nil, errors.New("持久化路径不能超过 20 个")
	}
	entry := ""
	if c.Entry != "" {
		entry = path.Clean(strings.TrimPrefix(c.Entry, "./"))
	}
	result := make([]string, 0, len(tokens))
	for _, raw := range tokens {
		if strings.ContainsAny(raw, "\\:\x00\r\n") {
			return nil, errors.New("持久化路径必须为安全相对路径，如 logs data manifest")
		}
		p := path.Clean(strings.TrimPrefix(raw, "./"))
		if !validProjectPath(p) || !linuxPath.MatchString("/"+p) {
			return nil, errors.New("持久化路径必须为安全相对路径，如 logs data manifest")
		}
		for seg := range strings.SplitSeq(p, "/") {
			if isDisallowedPersistSegment(seg) {
				return nil, errors.New("持久化路径不能包含 .git、.env 或 .npmrc")
			}
		}
		if (c.Kind == "go" && p == "app") || (c.Kind == "java" && p == "app.jar") ||
			(entry != "" && (p == entry || strings.HasPrefix(entry+"/", p+"/"))) {
			return nil, errors.New("持久化路径不能与组件启动文件冲突")
		}
		for _, existing := range result {
			if p == existing || strings.HasPrefix(p+"/", existing+"/") || strings.HasPrefix(existing+"/", p+"/") {
				return nil, errors.New("持久化路径不能重复或互相嵌套")
			}
		}
		result = append(result, p)
	}
	return result, nil
}

// parseHookCommands 解析并校验启动/切换前后命令列表。
func parseHookCommands(commands []string, label string) ([]PreStartCommand, error) {
	if len(commands) > 10 {
		return nil, fmt.Errorf("%s不能超过 10 条", label)
	}
	result := make([]PreStartCommand, 0, len(commands))
	for _, raw := range commands {
		if strings.ContainsAny(raw, "\r\n\x00") {
			return nil, fmt.Errorf("每条%s不能包含换行符", label)
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			return nil, fmt.Errorf("%s不能为空行", label)
		}
		ignoreFailure := false
		if strings.HasPrefix(line, "-") {
			ignoreFailure = true
			line = strings.TrimSpace(line[1:])
		}
		tokens := strings.Fields(line)
		if len(tokens) == 0 {
			return nil, fmt.Errorf("%s须以 ./ 或绝对路径开头，如 ./app migrate:up", label)
		}
		exe := tokens[0]
		switch {
		case strings.HasPrefix(exe, "./"):
			rel := path.Clean(strings.TrimPrefix(exe, "./"))
			if !validProjectPath(rel) || !linuxPath.MatchString("/"+rel) {
				return nil, fmt.Errorf("%s的相对路径不合法，如 ./app migrate:up", label)
			}
			exe = "./" + rel
		case strings.HasPrefix(exe, "/"):
			if !linuxPath.MatchString(exe) || path.Clean(exe) != exe {
				return nil, fmt.Errorf("%s的绝对路径不合法", label)
			}
		default:
			return nil, fmt.Errorf("%s须以 ./ 或绝对路径开头，如 ./app migrate:up", label)
		}
		result = append(result, PreStartCommand{
			IgnoreFailure: ignoreFailure,
			Executable:    exe,
			Args:          tokens[1:],
		})
	}
	return result, nil
}

// PreStartCommands 解析并校验启动/切换前命令。
func (c Component) PreStartCommands() ([]PreStartCommand, error) {
	return parseHookCommands(c.PreStart, "启动前命令")
}

// PostStartCommands 解析并校验启动/切换后命令。
func (c Component) PostStartCommands() ([]PreStartCommand, error) {
	return parseHookCommands(c.PostStart, "启动后命令")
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
		if c.Service() {
			if !unitName.MatchString(c.Unit) || strings.HasSuffix(c.Unit, ".service") || !linuxUser.MatchString(c.User) || c.User == "root" {
				return errors.New("请填写服务名（不含 .service）和非 root 运行账号")
			}
		} else if c.User != "" {
			return errors.New("无 systemd 服务的自定义任务不能填写运行账号")
		}
		if (c.Kind == "go" && (c.Runtime != "" || c.Options != "" || c.Entry != "")) ||
			(c.Kind == "java" && c.Entry != "") {
			return errors.New("当前组件类型不支持填写未使用的运行时、参数或入口字段")
		}
		if c.Kind == "custom" && c.Runtime == "" && c.Options != "" {
			return errors.New("填写运行时参数前请先填写运行时绝对路径")
		}
		if (c.Kind == "java" || c.Kind == "node" || (c.Kind == "custom" && c.Runtime != "")) && (!linuxPath.MatchString(c.Runtime) || path.Clean(c.Runtime) != c.Runtime) {
			return errors.New("请填写运行时的绝对路径")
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
		if _, err := c.PersistPaths(); err != nil {
			return err
		}
		if _, err := c.PreStartCommands(); err != nil {
			return err
		}
		if _, err := c.PostStartCommands(); err != nil {
			return err
		}
	case "static":
		if c.Environment != "" || c.Unit != "" || c.User != "" || c.Runtime != "" || c.Options != "" || c.Args != "" || c.Entry != "" {
			return errors.New("静态网站不使用服务配置")
		}
		if _, err := c.PersistPaths(); err != nil {
			return err
		}
		if _, err := c.PreStartCommands(); err != nil {
			return err
		}
		if _, err := c.PostStartCommands(); err != nil {
			return err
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
			if strings.EqualFold(c.Name, other.Name) || c.Service() && other.Service() && c.Unit == other.Unit || strings.HasPrefix(c.Directory+"/", other.Directory+"/") || strings.HasPrefix(other.Directory+"/", c.Directory+"/") {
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

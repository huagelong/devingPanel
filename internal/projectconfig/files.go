package projectconfig

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

var ErrChanged = errors.New("项目配置文件已被外部修改、创建或删除，请重新读取项目目录")

var commitMu sync.Mutex

// DiscoveredConfig 表示在项目目录内扫描到的有效 devingPanel 配置文件。
type DiscoveredConfig struct {
	Path string
	Name string
	Mode string
}

var envCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// NormalizeEnvCode 校验并规范化主机组环境代号（空值表示根目录默认配置）。
func NormalizeEnvCode(code string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(code))
	if normalized == "" {
		return "", nil
	}
	if !envCodePattern.MatchString(normalized) {
		return "", errors.New("环境代号须为 1–32 位小写字母、数字、连字符或下划线，且以字母或数字开头")
	}
	return normalized, nil
}

// ModeConfigFile 返回指定环境代号和发布方式对应的固定配置文件相对路径。
func ModeConfigFile(envCode, mode string) string {
	filename := DockerFilename
	switch mode {
	case "direct":
		filename = DirectFilename
	case "mixed":
		filename = MixedFilename
	}
	if envCode == "" {
		return filename
	}
	return path.Join(EnvDir, envCode, filename)
}

// ResolveModeConfigFile 查找对应发布方式的配置文件；Docker 模式兼容回退到旧版 devingpanel.yaml。
func ResolveModeConfigFile(directory, envCode, mode string) (string, bool) {
	primary := ModeConfigFile(envCode, mode)
	root, err := os.OpenRoot(directory)
	if err != nil {
		return primary, false
	}
	defer root.Close()
	if info, statErr := root.Stat(primary); statErr == nil && info.Mode().IsRegular() {
		return primary, true
	}
	if mode == "" || mode == "docker" {
		fallback := Filename
		if envCode != "" {
			fallback = path.Join(EnvDir, envCode, Filename)
		}
		if info, statErr := root.Stat(fallback); statErr == nil && info.Mode().IsRegular() {
			return fallback, true
		}
	}
	return primary, false
}

// DiscoverEnvConfig 按 docker、direct、mixed 顺序查找环境目录中已存在的配置文件。
func DiscoverEnvConfig(directory, envCode string) (mode, configFile string, found bool) {
	for _, candidate := range []string{"docker", "direct", "mixed"} {
		if file, exists := ResolveModeConfigFile(directory, envCode, candidate); exists {
			return candidate, file, true
		}
	}
	return "docker", ModeConfigFile(envCode, "docker"), false
}

// NormalizeConfigFile 校验并规范化项目内相对配置文件路径，空值默认使用 devingpanel.yaml。
func NormalizeConfigFile(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return Filename, nil
	}
	ext := strings.ToLower(path.Ext(trimmed))
	if !validProjectPath(trimmed) || (ext != ".yaml" && ext != ".yml") {
		return "", errors.New("配置文件须使用项目内 YAML 相对路径（如 devingpanel.prod.yaml 或 deploy/prod.yaml）")
	}
	return trimmed, nil
}

// Load 返回默认配置文件的配置和保存时用于检查外部改动的原始内容。
func Load(directory string) (Manifest, []byte, error) {
	return LoadFile(directory, Filename)
}

// LoadFile 读取项目目录内指定相对路径的配置文件，并返回用于检查外部改动的原始内容。
func LoadFile(directory, configFile string) (Manifest, []byte, error) {
	configFile, err := NormalizeConfigFile(configFile)
	if err != nil {
		return Manifest{}, nil, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("无法打开项目目录: %w", err)
	}
	defer root.Close()
	_, source, err := readManifest(root, configFile)
	if err != nil {
		return Manifest{}, nil, err
	}
	manifest, err := Parse(source)
	if err != nil {
		return Manifest{}, nil, err
	}
	if err := manifest.validateFiles(root); err != nil {
		return Manifest{}, nil, err
	}
	return manifest, source, nil
}

// Save 使用读取时的原始内容作为基准保存到默认配置文件。首次创建时 expected 为 nil。
func Save(directory string, expected []byte, manifest Manifest) ([]byte, error) {
	return SaveFile(directory, Filename, expected, manifest)
}

// SaveFile 使用读取时的原始内容作为基准保存到指定相对路径。首次创建时 expected 为 nil。
func SaveFile(directory, configFile string, expected []byte, manifest Manifest) ([]byte, error) {
	configFile, err := NormalizeConfigFile(configFile)
	if err != nil {
		return nil, err
	}
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	source, err := yaml.Marshal(manifest)
	if err != nil || len(source) > maxManifestSize {
		return nil, ErrFormat
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, fmt.Errorf("无法打开项目目录: %w", err)
	}
	defer root.Close()
	mode := fs.FileMode(0644)
	if expected != nil {
		var current []byte
		mode, current, err = readManifest(root, configFile)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !bytes.Equal(current, expected)) {
			return nil, ErrChanged
		}
		if err != nil {
			return nil, err
		}
	}
	// 临时文件与目标文件放在同一目录，保证原子替换。
	name := ".devingpanel-" + rand.Text() + ".tmp"
	if parent := path.Dir(configFile); parent != "." {
		if err := root.MkdirAll(parent, 0755); err != nil {
			return nil, fmt.Errorf("无法创建配置目录 %q: %w", parent, err)
		}
		name = path.Join(parent, name)
	}
	staged, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return nil, fmt.Errorf("无法创建项目配置临时文件: %w", err)
	}
	defer root.Remove(name)
	writeErr := writeAndClose(staged, source)
	if writeErr != nil {
		return nil, fmt.Errorf("无法写入项目配置: %w", writeErr)
	}

	commitMu.Lock()
	defer commitMu.Unlock()
	if expected == nil {
		if _, statErr := root.Lstat(configFile); statErr == nil {
			return nil, ErrChanged
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return nil, statErr
		}
	}
	committed := false
	for i, file := range manifest.Deploy.Compose.Files {
		if strings.EqualFold(file, configFile) {
			return nil, fmt.Errorf("Compose 文件不能使用项目配置路径 %q", file)
		}
		if _, statErr := root.Lstat(file); !errors.Is(statErr, fs.ErrNotExist) {
			continue // 由下方的完整校验报告读取错误。
		}
		services := map[string]map[string]string{}
		if i == 0 {
			for _, build := range manifest.Builds {
				services[build.Service] = map[string]string{"image": build.Image}
			}
		}
		data, err := yaml.Marshal(map[string]any{"services": services})
		if err != nil {
			return nil, err
		}
		if err := root.MkdirAll(path.Dir(file), 0755); err != nil {
			return nil, fmt.Errorf("无法创建 Compose 目录 %q: %w", path.Dir(file), err)
		}
		tmp := ".devingpanel-" + rand.Text() + ".tmp"
		staged, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return nil, err
		}
		defer root.Remove(tmp)
		if err := writeAndClose(staged, data); err != nil {
			return nil, err
		}
		if err := root.Link(tmp, file); errors.Is(err, fs.ErrExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("无法创建 Compose 文件 %q: %w", file, err)
		}
		defer func() {
			if committed {
				return
			}
			original, err := root.Stat(tmp)
			current, statErr := root.Lstat(file)
			if err == nil && statErr == nil && os.SameFile(original, current) && current.Size() == int64(len(data)) {
				if content, err := root.ReadFile(file); err == nil && bytes.Equal(content, data) {
					_ = root.Remove(file)
				}
			}
		}()
	}
	if err := manifest.validateFiles(root); err != nil {
		return nil, err
	}
	if expected == nil {
		// 链接完整文件，避免覆盖编辑期间由其他程序首次创建的配置。
		err = root.Link(name, configFile)
		if errors.Is(err, fs.ErrExist) {
			return nil, ErrChanged
		}
	} else {
		// 提交前再次读取，避免覆盖写临时文件期间的外部编辑。
		_, current, readErr := readManifest(root, configFile)
		if errors.Is(readErr, fs.ErrNotExist) || (readErr == nil && !bytes.Equal(current, expected)) {
			return nil, ErrChanged
		}
		if readErr != nil {
			return nil, readErr
		}
		err = root.Rename(name, configFile)
	}
	if err != nil {
		return nil, fmt.Errorf("无法提交项目配置: %w", err)
	}
	committed = true
	return source, nil
}

// DiscoverConfigFiles 在项目目录内有限深度扫描符合 devingPanel 格式的 YAML 配置文件。
func DiscoverConfigFiles(directory string) ([]DiscoveredConfig, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, fmt.Errorf("无法打开项目目录: %w", err)
	}
	defer root.Close()
	const (
		maxDiscoverDepth = 3
		maxCandidates    = 200
	)
	var (
		found      []DiscoveredConfig
		candidates int
	)
	skipDir := func(name string) bool {
		if name == EnvDir {
			return false
		}
		if strings.HasPrefix(name, ".") {
			return true
		}
		switch strings.ToLower(name) {
		case "node_modules", "vendor", "dist", "build", "target":
			return true
		}
		return false
	}
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		if candidates >= maxCandidates {
			return
		}
		dir, err := root.Open(rel)
		if err != nil {
			return
		}
		entries, err := dir.ReadDir(-1)
		_ = dir.Close()
		if err != nil {
			return
		}
		for _, entry := range entries {
			if candidates >= maxCandidates {
				return
			}
			name := entry.Name()
			child := name
			if rel != "." {
				child = path.Join(rel, name)
			}
			if entry.Type().IsDir() {
				if depth < maxDiscoverDepth && !skipDir(name) {
					walk(child, depth+1)
				}
				continue
			}
			if !entry.Type().IsRegular() {
				continue
			}
			ext := strings.ToLower(path.Ext(name))
			if ext != ".yaml" && ext != ".yml" {
				continue
			}
			candidates++
			_, source, readErr := readManifest(root, child)
			if readErr != nil {
				continue
			}
			manifest, parseErr := Parse(source)
			if parseErr != nil {
				continue
			}
			found = append(found, DiscoveredConfig{Path: child, Name: manifest.Name, Mode: manifest.ReleaseMode()})
		}
	}
	walk(".", 0)
	sortDiscoveredConfigs(found)
	return found, nil
}

func sortDiscoveredConfigs(items []DiscoveredConfig) {
	// 默认文件名排最前，其次是根目录文件，最后是子目录文件。
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && discoveredLess(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func discoveredLess(a, b DiscoveredConfig) bool {
	rank := func(p string) int {
		switch strings.ToLower(p) {
		case DockerFilename:
			return 0
		case Filename:
			return 1
		case DirectFilename:
			return 2
		case MixedFilename:
			return 3
		}
		if !strings.Contains(p, "/") {
			return 4
		}
		return 5
	}
	ra, rb := rank(a.Path), rank(b.Path)
	if ra != rb {
		return ra < rb
	}
	aLow, bLow := strings.ToLower(a.Path), strings.ToLower(b.Path)
	if aLow != bLow {
		return aLow < bLow
	}
	return a.Path < b.Path
}

func writeAndClose(file *os.File, source []byte) error {
	_, err := file.Write(source)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func readManifest(root *os.Root, configFile string) (fs.FileMode, []byte, error) {
	file, err := openRegular(root, configFile)
	if err != nil {
		return 0, nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, nil, err
	}
	source, err := io.ReadAll(io.LimitReader(file, maxManifestSize+1))
	if err != nil {
		return 0, nil, err
	}
	if len(source) > maxManifestSize {
		return 0, nil, ErrFormat
	}
	return info.Mode().Perm(), source, nil
}

func openRegular(root *os.Root, name string) (*os.File, error) {
	preflight, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !preflight.Mode().IsRegular() {
		return nil, fmt.Errorf("%q 须为普通文件", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && info.Mode().IsRegular() {
		return file, nil
	}
	_ = file.Close()
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%q 须为普通文件", name)
}

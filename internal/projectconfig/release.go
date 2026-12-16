package projectconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"gopkg.in/yaml.v3"
)

type ComposeSource struct {
	Path string
	Data []byte
}

var releaseTag = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

var ErrGitHead = errors.New("project has no readable Git HEAD commit")

func (m Manifest) ReleaseTag(directory string, now time.Time) (tag, commit string, err error) {
	tag = strings.ReplaceAll(m.Tag, "{timestamp}", now.UTC().Format("20060102-150405"))
	if strings.Contains(tag, "{git-sha}") {
		commit, err = GitHead(directory)
		if err != nil {
			return "", "", err
		}
		tag = strings.ReplaceAll(tag, "{git-sha}", commit)
	}
	if !releaseTag.MatchString(tag) {
		return "", "", errors.New("invalid or unsupported release tag rule")
	}
	return tag, commit, nil
}

func GitHead(directory string) (string, error) {
	repository, err := git.PlainOpenWithOptions(directory, &git.PlainOpenOptions{
		DetectDotGit:          true,
		EnableDotGitCommonDir: true,
	})
	if err != nil {
		return "", ErrGitHead
	}
	head, err := repository.Head()
	if err != nil {
		return "", ErrGitHead
	}
	if _, err := repository.CommitObject(head.Hash()); err != nil {
		return "", ErrGitHead
	}
	return head.Hash().String(), nil
}

func PlatformTag(tag, platform string) (string, error) {
	_, arch, _ := strings.Cut(platform, "/")
	tag += "-" + arch
	if (arch != "amd64" && arch != "arm64") || !releaseTag.MatchString(tag) {
		return "", errors.New("invalid architecture-specific release tag")
	}
	return tag, nil
}

// ComposeSources reads the files again for preflight and keeps the exact bytes
// that are passed to Compose. References to additional local files are rejected.
func (m Manifest) ComposeSources(directory string) ([]ComposeSource, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return m.composeSources(root)
}

func (m Manifest) composeSources(root *os.Root) ([]ComposeSource, error) {
	sources := make([]ComposeSource, 0, len(m.Deploy.Compose.Files))
	images := make(map[string]string, len(m.Builds))
	for _, name := range m.Deploy.Compose.Files {
		data, err := readComposeSource(root, name, images)
		if err != nil {
			return nil, fmt.Errorf("Compose 文件 %q %w", name, err)
		}
		sources = append(sources, ComposeSource{Path: name, Data: data})
	}
	releaseImages := map[string]map[string]string{}
	for _, build := range m.Builds {
		reference := "${" + ImageVariable(build.Service) + "}"
		switch images[build.Service] {
		case reference:
		case build.Image:
			releaseImages[build.Service] = map[string]string{"image": reference}
		default:
			return nil, fmt.Errorf("Compose 服务 %s 的镜像须使用 %s 或 %s", build.Service, build.Image, reference)
		}
	}
	// 发布副本通过最后一个覆盖文件应用本次构建标签，工作目录保留原始镜像名。
	if len(releaseImages) > 0 {
		data, err := yaml.Marshal(map[string]any{"services": releaseImages})
		if err != nil {
			return nil, err
		}
		name := ".devingpanel-release-images.yaml"
		for slices.ContainsFunc(m.Deploy.Compose.Files, func(file string) bool {
			top, _, _ := strings.Cut(file, "/")
			return strings.EqualFold(top, name)
		}) {
			name = "_" + name
		}
		sources = append(sources, ComposeSource{Path: name, Data: data})
	}
	return sources, nil
}

func readComposeSource(root *os.Root, name string, images map[string]string) ([]byte, error) {
	file, err := openRegular(root, name)
	if err != nil {
		return nil, errors.New("无法读取，请检查路径和权限")
	}
	defer file.Close()
	const maxComposeFileSize = 2 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxComposeFileSize+1))
	if err != nil {
		return nil, errors.New("无法读取，请检查路径和权限")
	}
	if len(data) > maxComposeFileSize {
		return nil, errors.New("超过 2 MiB")
	}
	var document struct {
		Services map[string]map[string]any `yaml:"services"`
		Fields   map[string]any            `yaml:",inline"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&document); err != nil {
		return nil, errors.New("YAML 格式无效")
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("须包含且仅包含一个 YAML 文档")
	}
	for _, key := range []string{"include", "configs", "secrets"} {
		if document.Fields[key] != nil {
			return nil, fmt.Errorf("包含远端发布不支持的字段 %s", key)
		}
	}
	for name, service := range document.Services {
		for _, key := range []string{"extends", "build", "develop", "label_file"} {
			if service[key] != nil {
				return nil, fmt.Errorf("包含远端发布不支持的服务字段 %s", key)
			}
		}
		if env := service["env_file"]; env != nil && !onlyReleaseEnvFile(env) {
			return nil, errors.New("的 env_file 只能引用发布目录中的 .env")
		}
		if value, exists := service["image"]; exists {
			images[name], _ = value.(string)
		}
	}
	return data, nil
}

func onlyReleaseEnvFile(value any) bool {
	switch item := value.(type) {
	case string:
		return item == ".env" || item == "./.env"
	case []any:
		for _, entry := range item {
			if !onlyReleaseEnvFile(entry) {
				return false
			}
		}
		return true
	case map[string]any:
		name, _ := item["path"].(string)
		return name == ".env" || name == "./.env"
	default:
		return false
	}
}

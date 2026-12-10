package projectconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const Filename = "devingpanel.yaml"

const maxManifestSize = 64 * 1024

type Manifest struct {
	Version int     `yaml:"version" json:"version"`
	Name    string  `yaml:"name" json:"name"`
	Tag     string  `yaml:"tag" json:"tag"`
	Builds  []Build `yaml:"builds" json:"builds"`
	Deploy  Deploy  `yaml:"deploy" json:"deploy"`
}

type Build struct {
	Service    string            `yaml:"service" json:"service"`
	Dockerfile string            `yaml:"dockerfile" json:"dockerfile"`
	Image      string            `yaml:"image" json:"image"`
	Platform   string            `yaml:"platform" json:"platform"`
	Args       map[string]string `yaml:"args" json:"args"`
}

type Deploy struct {
	Compose Compose `yaml:"compose" json:"compose"`
}

type Compose struct {
	Files []string `yaml:"files" json:"files"`
}

var (
	serviceName       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	variableName      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	windowsDeviceName = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|COM[1-9¹²³]|LPT[1-9¹²³])(?:[ .]|$)`)

	ErrFormat = errors.New("devingpanel.yaml 须为不超过 64 KiB 的 UTF-8 单文档")
	ErrFields = errors.New("devingpanel.yaml 的字段或类型无效，请检查 v2 配置")
)

func ImageVariable(service string) string {
	return "DEVINGPANEL_IMAGE_" + strings.ReplaceAll(strings.ToUpper(service), "-", "_")
}

func Parse(source []byte) (Manifest, error) {
	if len(source) > maxManifestSize || !utf8.Valid(source) {
		return Manifest{}, ErrFormat
	}
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		return Manifest{}, ErrFields
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return Manifest{}, ErrFormat
	}
	// 用 JSON 的类型检查保留 YAML 标量类型，避免把数字或布尔值转换成字符串。
	encoded, err := json.Marshal(document)
	if err != nil {
		return Manifest{}, ErrFields
	}
	if err := checkFieldNames(document); err != nil {
		return Manifest{}, err
	}
	strict := json.NewDecoder(bytes.NewReader(encoded))
	strict.DisallowUnknownFields()
	var manifest Manifest
	if err := strict.Decode(&manifest); err != nil {
		return Manifest{}, ErrFields
	}
	return manifest, manifest.Validate()
}

// JSON matches keys case-insensitively, so check the YAML spelling before decoding.
func checkFieldNames(document map[string]any) error {
	if !onlyFields(document, "version", "name", "tag", "builds", "deploy") {
		return ErrFields
	}
	if builds, ok := document["builds"].([]any); ok {
		for _, item := range builds {
			build, ok := item.(map[string]any)
			if !ok || !onlyFields(build, "service", "dockerfile", "image", "platform", "args") {
				return ErrFields
			}
			if build["args"] == nil {
				continue
			}
			args, ok := build["args"].(map[string]any)
			if !ok {
				return ErrFields
			}
			for _, value := range args {
				if _, ok := value.(string); !ok {
					return ErrFields
				}
			}
		}
	}
	deploy, ok := document["deploy"].(map[string]any)
	if !ok || !onlyFields(deploy, "compose") {
		return ErrFields
	}
	compose, ok := deploy["compose"].(map[string]any)
	if !ok || !onlyFields(compose, "files") {
		return ErrFields
	}
	return nil
}

func onlyFields(object map[string]any, allowed ...string) bool {
	for key := range object {
		valid := false
		for _, field := range allowed {
			if key == field {
				valid = true
				break
			}
		}
		if !valid {
			return false
		}
	}
	return true
}

func (m Manifest) Validate() error {
	if m.Version != 2 {
		return errors.New("devingpanel.yaml 仅支持 version: 2")
	}
	if !validText(m.Name) || !validText(m.Tag) {
		return errors.New("项目名和 Tag 规则不能为空")
	}
	if len(m.Builds) < 1 || len(m.Builds) > 30 {
		return errors.New("请配置 1–30 个构建服务")
	}
	variables := make(map[string]bool, len(m.Builds))
	images := make(map[string]bool, len(m.Builds))
	for i, build := range m.Builds {
		if !serviceName.MatchString(build.Service) || !validText(build.Image) {
			return fmt.Errorf("第 %d 个构建服务的服务名或镜像名无效", i+1)
		}
		if build.Platform != "auto" && build.Platform != "linux/amd64" && build.Platform != "linux/arm64" {
			return fmt.Errorf("第 %d 个构建服务的平台无效", i+1)
		}
		if !validProjectPath(build.Dockerfile) {
			return fmt.Errorf("第 %d 个构建服务的 Dockerfile 须使用项目内相对路径", i+1)
		}
		variable := ImageVariable(build.Service)
		image := strings.TrimSpace(build.Image)
		if variables[variable] || images[image] {
			return fmt.Errorf("第 %d 个构建服务的服务名、镜像名或镜像变量重复", i+1)
		}
		variables[variable], images[image] = true, true
		for key, value := range build.Args {
			if !variableName.MatchString(key) || !utf8.ValidString(value) {
				return fmt.Errorf("第 %d 个构建服务的构建参数无效", i+1)
			}
		}
	}
	files := m.Deploy.Compose.Files
	if len(files) < 1 || len(files) > 30 {
		return errors.New("请配置 1–30 个 Compose 文件")
	}
	paths := make(map[string]bool, len(files))
	for i, file := range files {
		ext := strings.ToLower(path.Ext(file))
		if !validProjectPath(file) || (ext != ".yml" && ext != ".yaml") {
			return fmt.Errorf("第 %d 个 Compose 文件须使用项目内 YAML 相对路径", i+1)
		}
		if i == 0 && strings.Contains(file, "/") {
			return errors.New("首个 Compose 文件须位于项目根目录")
		}
		if paths[file] {
			return fmt.Errorf("第 %d 个 Compose 文件路径重复", i+1)
		}
		paths[file] = true
	}
	return nil
}

func validText(value string) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) != ""
}

func validProjectPath(name string) bool {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:<>\u0022|?*") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || windowsDeviceName.MatchString(part) {
			return false
		}
		for _, char := range part {
			if char < 32 {
				return false
			}
		}
	}
	return true
}

func (m Manifest) validateFiles(root *os.Root) error {
	for _, build := range m.Builds {
		file, err := openRegular(root, build.Dockerfile)
		if err != nil {
			return fmt.Errorf("无法读取服务 %s 的 Dockerfile %q", build.Service, build.Dockerfile)
		}
		_ = file.Close()
	}
	_, err := m.composeSources(root)
	return err
}

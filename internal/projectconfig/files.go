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
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

var ErrChanged = errors.New("项目配置文件已被外部修改、创建或删除，请重新读取项目目录")

var commitMu sync.Mutex

// Load 返回配置和保存时用于检查外部改动的原始内容。
func Load(directory string) (Manifest, []byte, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("无法打开项目目录: %w", err)
	}
	defer root.Close()
	_, source, err := readManifest(root)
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

// Save 使用读取时的原始内容作为基准。首次创建时 expected 为 nil。
func Save(directory string, expected []byte, manifest Manifest) ([]byte, error) {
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
	name := ".devingpanel-" + rand.Text() + ".tmp"
	mode := fs.FileMode(0644)
	if expected != nil {
		var current []byte
		mode, current, err = readManifest(root)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !bytes.Equal(current, expected)) {
			return nil, ErrChanged
		}
		if err != nil {
			return nil, err
		}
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
		if _, statErr := root.Lstat(Filename); statErr == nil {
			return nil, ErrChanged
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return nil, statErr
		}
	}
	committed := false
	for i, file := range manifest.Deploy.Compose.Files {
		if strings.EqualFold(file, Filename) {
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
		err = root.Link(name, Filename)
		if errors.Is(err, fs.ErrExist) {
			return nil, ErrChanged
		}
	} else {
		// 提交前再次读取，避免覆盖写临时文件期间的外部编辑。
		_, current, readErr := readManifest(root)
		if errors.Is(readErr, fs.ErrNotExist) || (readErr == nil && !bytes.Equal(current, expected)) {
			return nil, ErrChanged
		}
		if readErr != nil {
			return nil, readErr
		}
		err = root.Rename(name, Filename)
	}
	if err != nil {
		return nil, fmt.Errorf("无法提交项目配置: %w", err)
	}
	committed = true
	return source, nil
}

func writeAndClose(file *os.File, source []byte) error {
	_, err := file.Write(source)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func readManifest(root *os.Root) (fs.FileMode, []byte, error) {
	file, err := openRegular(root, Filename)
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

package desktop

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type componentBundle struct {
	file, digest string
	size         int64
}

type commandKey struct {
	dir, command, platform string
	goBuild                bool
}

type buildCache struct {
	ran     map[commandKey]bool
	bundles map[struct{ name, platform string }]componentBundle
}

func newBuildCache() *buildCache {
	return &buildCache{ran: make(map[commandKey]bool), bundles: make(map[struct{ name, platform string }]componentBundle)}
}

func (b *buildCache) close() {
	for _, file := range b.bundles {
		_ = os.Remove(file.file)
	}
}

type streamingBuildWriter struct {
	mu      sync.Mutex
	pending []byte
	redact  *strings.Replacer
	emit    func(string)
}

func newStreamingBuildWriter(redact *strings.Replacer, emit func(string)) *streamingBuildWriter {
	return &streamingBuildWriter{redact: redact, emit: emit}
}

func (w *streamingBuildWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.pending = append(w.pending, p...)
	var chunk []byte
	if idx := bytesLastNewline(w.pending); idx >= 0 {
		chunk = slices.Clone(w.pending[:idx+1])
		w.pending = w.pending[idx+1:]
	} else if len(w.pending) >= 4096 {
		chunk = slices.Clone(w.pending)
		w.pending = nil
	}
	w.mu.Unlock()
	if len(chunk) > 0 && w.emit != nil {
		if safe := filteredBuildText(chunk, w.redact); safe != "" {
			w.emit(safe)
		}
	}
	return len(p), nil
}

func (w *streamingBuildWriter) Flush() {
	w.mu.Lock()
	rem := slices.Clone(w.pending)
	w.pending = nil
	w.mu.Unlock()
	if len(rem) > 0 && w.emit != nil {
		if safe := filteredBuildText(rem, w.redact); safe != "" {
			w.emit(safe)
		}
	}
}

func bytesLastNewline(data []byte) int {
	for i := len(data) - 1; i >= 0; i-- {
		if data[i] == '\n' || data[i] == '\r' {
			return i
		}
	}
	return -1
}

func localBuild(ctx context.Context, dir string, k commandKey, redact *strings.Replacer, log func(string)) error {
	cmd := buildShell(ctx, k.command)
	cmd.Dir = dir
	cmd.WaitDelay = 3 * time.Second
	cmd.Env = append(cmd.Environ(), "DEVINGPANEL_PLATFORM="+k.platform)
	if k.goBuild {
		cmd.Env = append(cmd.Env, "GOOS=linux", "GOARCH="+strings.TrimPrefix(k.platform, "linux/"))
	}
	writer := newStreamingBuildWriter(redact, log)
	cmd.Stdout, cmd.Stderr = writer, writer
	err := cmd.Run()
	writer.Flush()
	if err != nil {
		return errors.New("构建命令执行失败，请检查本机工具和命令")
	}
	return nil
}

func componentCommand(c projectconfig.Component, platform string) commandKey {
	if c.Kind == "java" || c.Kind == "static" {
		platform = "portable"
	}
	return commandKey{c.Workdir, c.Command, platform, c.Kind == "go"}
}

func (b *buildCache) build(ctx context.Context, base string, c projectconfig.Component, platform string, redact *strings.Replacer, log func(string)) (componentBundle, error) {
	if err := c.Validate(); err != nil {
		return componentBundle{}, err
	}
	k := componentCommand(c, platform)
	platform = k.platform
	id := struct{ name, platform string }{c.Name, platform}
	if bundle, ok := b.bundles[id]; ok {
		return bundle, nil
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return componentBundle{}, err
	}
	defer root.Close()
	work, err := root.OpenRoot(c.Workdir)
	if err != nil {
		return componentBundle{}, errors.New("工作目录不可用")
	}
	defer work.Close()
	if !b.ran[k] {
		log(c.Name + " · " + platform + " · build")
		if err := localBuild(ctx, filepath.Join(base, c.Workdir), k, redact, log); err != nil {
			return componentBundle{}, err
		}
		b.ran[k] = true
	}
	outputDir := filepath.Join(base, filepath.FromSlash(c.Workdir), filepath.FromSlash(c.Output))
	bundle, err := packApplicationAt(ctx, work, c, platform, outputDir)
	if err != nil {
		return componentBundle{}, err
	}
	b.bundles[id] = bundle
	log(fmt.Sprintf("%s · %d bytes · SHA-256 %s", c.Name, bundle.size, bundle.digest))
	return bundle, nil
}

func verifyELF(file *os.File, platform string) error {
	obj, err := elf.NewFile(file)
	if err != nil || obj.Class != elf.ELFCLASS64 || obj.Machine != map[string]elf.Machine{"linux/amd64": elf.EM_X86_64, "linux/arm64": elf.EM_AARCH64}[platform] {
		return errors.New("二进制或原生依赖与 Linux 目标架构不符")
	}
	return nil
}

// JAR 启动类只取主清单段，续行的第一个空格是格式标记。
func hasJarMainClass(contents []byte) bool {
	text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(contents))
	main, _, _ := strings.Cut(text, "\n\n")
	for line := range strings.SplitSeq(strings.ReplaceAll(main, "\n ", ""), "\n") {
		key, value, ok := strings.Cut(line, ": ")
		if ok && strings.EqualFold(key, "Main-Class") {
			return strings.TrimSpace(value) != ""
		}
	}
	return false
}

func isDisallowedOutputName(name string) bool {
	base := strings.ToLower(name)
	return base == ".git" || base == ".npmrc" || base == ".env" || strings.HasPrefix(base, ".env.")
}

func packApplication(ctx context.Context, work *os.Root, c projectconfig.Component, platform string) (componentBundle, error) {
	return packApplicationAt(ctx, work, c, platform, "")
}

func packApplicationAt(ctx context.Context, work *os.Root, c projectconfig.Component, platform, outputDir string) (componentBundle, error) {
	single := c.Kind == "go" || c.Kind == "java"
	if !single {
		for seg := range strings.SplitSeq(path.Clean(c.Output), "/") {
			if isDisallowedOutputName(seg) {
				return componentBundle{}, errors.New("请移除产物中的配置或凭据")
			}
		}
	}
	stat, err := work.Lstat(c.Output)
	if err != nil || single && (!stat.Mode().IsRegular() || stat.Size() == 0) || !single && !stat.IsDir() {
		return componentBundle{}, errors.New("请检查产物路径和类型，JAR 和 Go 需要文件，其他类型需要目录")
	}
	root := work
	if !single {
		root, err = work.OpenRoot(c.Output)
		if err != nil {
			return componentBundle{}, err
		}
		defer root.Close()
	}
	archive, err := os.CreateTemp("", "devingpanel-*.tar.gz")
	if err != nil {
		return componentBundle{}, err
	}
	keep := false
	defer func() {
		archive.Close()
		if !keep {
			_ = os.Remove(archive.Name())
		}
	}()
	gz := gzip.NewWriter(archive)
	tw := tar.NewWriter(gz)
	files := 0
	entry := c.Entry == ""
	hookExecs := map[string]bool{}
	if preCmds, parseErr := c.PreStartCommands(); parseErr == nil {
		for _, cmd := range preCmds {
			if strings.HasPrefix(cmd.Executable, "./") {
				hookExecs[strings.TrimPrefix(cmd.Executable, "./")] = true
			}
		}
	}
	if postCmds, parseErr := c.PostStartCommands(); parseErr == nil {
		for _, cmd := range postCmds {
			if strings.HasPrefix(cmd.Executable, "./") {
				hookExecs[strings.TrimPrefix(cmd.Executable, "./")] = true
			}
		}
	}
	resolveOutputLink := func(name, link string) (string, string, bool) {
		if runtime.GOOS == "windows" && outputDir != "" && filepath.IsAbs(link) {
			cleanedTarget := filepath.Clean(strings.TrimPrefix(link, `\\?\`))
			cleanedOut := filepath.Clean(strings.TrimPrefix(outputDir, `\\?\`))
			if relFromOut, relErr := filepath.Rel(cleanedOut, cleanedTarget); relErr == nil && filepath.IsLocal(relFromOut) {
				linkDir := filepath.Dir(filepath.Join(cleanedOut, filepath.FromSlash(name)))
				if relFromLink, relErr := filepath.Rel(linkDir, cleanedTarget); relErr == nil {
					link = filepath.ToSlash(relFromLink)
				}
			}
		}
		link = filepath.ToSlash(link)
		resolved := path.Join(path.Dir(name), link)
		if path.IsAbs(link) || !fs.ValidPath(resolved) || strings.ContainsAny(link, ":\\") {
			return "", "", false
		}
		return link, resolved, true
	}
	if !single && c.Kind == "custom" && c.Runtime == "" && c.Entry != "" {
		if entryInfo, lerr := root.Lstat(c.Entry); lerr == nil && entryInfo.Mode()&os.ModeSymlink != 0 {
			if link, rerr := root.Readlink(c.Entry); rerr == nil {
				if _, resolved, ok := resolveOutputLink(c.Entry, link); ok {
					hookExecs[resolved] = true
				}
			}
		}
	}
	add := func(name string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// 在跳过目录之前检查名称，避免子项目的 Git 元数据随产物上传。
		if !single && isDisallowedOutputName(path.Base(name)) {
			return errors.New("请移除产物中的配置或凭据")
		}
		if d != nil && d.IsDir() {
			return nil
		}
		target := name
		if single {
			target = "app"
			if c.Kind == "java" {
				target = "app.jar"
			}
		}
		if strings.ContainsAny(target, "\\\r\n") {
			return errors.New("请移除产物中的配置、凭据或非法路径")
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := root.Readlink(name)
			if err != nil {
				return errors.New("产物包含越界链接")
			}
			// Windows pnpm 在 node_modules 内会生成指向产物目录内部的绝对路径联接点。
			link, resolved, ok := resolveOutputLink(name, link)
			if !ok {
				return errors.New("产物包含越界链接")
			}
			targetInfo, err := root.Stat(resolved)
			if err != nil {
				return errors.New("产物链接无法在目录内解析")
			}
			if target == c.Entry {
				if !targetInfo.Mode().IsRegular() || targetInfo.Size() == 0 {
					return errors.New("产物目录为空或缺少启动文件")
				}
				if c.Kind == "custom" && c.Service() && c.Runtime == "" {
					f, err := root.Open(resolved)
					if err != nil {
						return err
					}
					err = verifyELF(f, platform)
					_ = f.Close()
					if err != nil {
						return err
					}
				}
				entry = true
			}
			if err := tw.WriteHeader(&tar.Header{Name: target, Mode: 0777, Typeflag: tar.TypeSymlink, Linkname: link}); err != nil {
				return err
			}
			files++
			return nil
		}
		if !info.Mode().IsRegular() {
			return errors.New("产物包含特殊文件")
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		mode := int64(0644)
		if info.Mode()&0111 != 0 || c.Kind == "go" || (c.Kind == "custom" && c.Runtime == "" && target == c.Entry) || hookExecs[target] {
			mode = 0755
		}
		if c.Kind == "go" || strings.HasSuffix(target, ".node") || (c.Kind == "custom" && c.Service() && c.Runtime == "" && target == c.Entry) {
			if err := verifyELF(f, platform); err != nil {
				return err
			}
		}
		if c.Kind == "java" {
			zr, err := zip.NewReader(f, info.Size())
			if err != nil {
				return errors.New("JAR 文件无效")
			}
			manifest, err := zr.Open("META-INF/MANIFEST.MF")
			if err != nil {
				return errors.New("JAR 缺少 META-INF/MANIFEST.MF")
			}
			contents, err := io.ReadAll(io.LimitReader(manifest, 1<<20))
			_ = manifest.Close()
			if err != nil || !hasJarMainClass(contents) {
				return errors.New("JAR 缺少 Main-Class 启动类")
			}
		}
		if target == c.Entry && info.Size() > 0 {
			entry = true
		}
		if err := tw.WriteHeader(&tar.Header{Name: target, Size: info.Size(), Mode: mode}); err != nil {
			return err
		}
		files++
		_, err = io.Copy(tw, f)
		return err
	}
	if single {
		err = add(c.Output, nil, nil)
	} else {
		err = fs.WalkDir(root.FS(), ".", add)
	}
	if err = errors.Join(err, tw.Close(), gz.Close(), archive.Close()); err != nil {
		return componentBundle{}, err
	}
	if files == 0 || !entry {
		return componentBundle{}, errors.New("产物目录为空或缺少启动文件")
	}
	digest, err := archiveDigest(archive.Name())
	if err != nil {
		return componentBundle{}, err
	}
	info, err := os.Stat(archive.Name())
	if err != nil {
		return componentBundle{}, err
	}
	keep = true
	return componentBundle{archive.Name(), digest, info.Size()}, nil
}

func (a *App) testComponent(dir string, row *componentInput) {
	c := row.value()
	if err := c.Validate(); err != nil {
		a.notify(err.Error(), false)
		return
	}
	a.showConfirmation(mygo.MessageOptions{
		Title:   a.t("测试本机构建", "Test local build"),
		Message: c.Name + " · linux/amd64",
		Detail:  filepath.Join(dir, c.Workdir) + "\n" + c.Command,
		Buttons: []string{a.t("取消", "Cancel"), a.t("运行命令", "Run command")},
	}, []string{"verify"}, func(choice int) {
		if choice != 1 || a.projectChangesBlocked() {
			return
		}
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
		row.testCancel = cancel
		header := "$ " + c.Command + "\n"
		if row.testStatus != nil {
			row.testStatus.Set("running")
		}
		if row.testSummary != nil {
			row.testSummary.Set(a.t("正在测试构建…", "Testing build…"))
		}
		if row.testLog != nil {
			row.testLog.Set(header)
		}
		a.projects.testLogDialog.Set(row)
		a.projects.busy.Set(true)
		a.projects.operation.Set(a.t("正在测试构建", "Testing build"))

		var logMu sync.Mutex
		var logBuf strings.Builder
		logBuf.WriteString(header)
		dirty := false
		done := false
		appendLog := func(chunk string) {
			logMu.Lock()
			defer logMu.Unlock()
			logBuf.WriteString(chunk)
			dirty = true
		}

		stopTick := make(chan struct{})
		tickDone := make(chan struct{})
		go func() {
			defer close(tickDone)
			ticker := time.NewTicker(120 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopTick:
					return
				case <-ticker.C:
					logMu.Lock()
					if !dirty || done {
						logMu.Unlock()
						continue
					}
					snapshot := logBuf.String()
					dirty = false
					logMu.Unlock()
					mygo.RunOnMain(func() {
						if row.testLog != nil && row.testStatus != nil && row.testStatus.Peek() == "running" {
							row.testLog.Set(snapshot)
						}
					})
				}
			}
		}()

		go func() {
			defer cancel()
			cache := newBuildCache()
			defer cache.close()
			bundle, err := cache.build(ctx, dir, c, "linux/amd64", nil, func(output string) {
				if output != "" {
					if !strings.HasSuffix(output, "\n") {
						output += "\n"
					}
					appendLog(output)
				}
			})
			logMu.Lock()
			done = true
			finalLog := logBuf.String()
			logMu.Unlock()
			close(stopTick)
			<-tickDone
			canceled := errors.Is(ctx.Err(), context.Canceled)
			mygo.RunOnMain(func() {
				row.testCancel = nil
				a.projects.busy.Set(false)
				a.projects.operation.Set("")
				if row.testLog != nil {
					row.testLog.Set(finalLog)
				}
				if canceled {
					if row.testStatus != nil {
						row.testStatus.Set("canceled")
					}
					if row.testSummary != nil {
						row.testSummary.Set(a.t("已终止测试构建", "Test build canceled"))
					}
					a.notify(c.Name+" · "+a.t("已终止测试构建", "Test build canceled"), false)
					return
				}
				if err != nil {
					if row.testStatus != nil {
						row.testStatus.Set("error")
					}
					if row.testSummary != nil {
						row.testSummary.Set(a.t("测试构建失败 · ", "Test build failed · ") + err.Error())
					}
					a.notify(c.Name+" · "+err.Error(), false)
					return
				}
				if row.testStatus != nil {
					row.testStatus.Set("success")
				}
				msg := fmt.Sprintf(a.t("测试构建成功 · %d bytes", "Test build succeeded · %d bytes"), bundle.size)
				if row.testSummary != nil {
					row.testSummary.Set(msg)
				}
				a.notify(c.Name+" · "+fmt.Sprintf("%d bytes", bundle.size), true)
			})
		}()
	})
}

func environmentRedactor(values map[string]string) *strings.Replacer {
	var items []string
	for _, value := range values {
		for line := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == '\r' || r == '\n' }) {
			if line != "" {
				items = append(items, line)
			}
		}
	}
	if len(items) == 0 {
		return nil
	}
	slices.SortFunc(items, func(left, right string) int { return len(right) - len(left) })
	items = slices.Compact(items)
	pairs := make([]string, 0, len(items)*2)
	for _, item := range items {
		pairs = append(pairs, item, "[redacted]")
	}
	return strings.NewReplacer(pairs...)
}

func filteredBuildText(data []byte, redact *strings.Replacer) string {
	var stream buildOutputStream
	filter := dockerBuildLog{redactArgs: redact}
	var output strings.Builder
	normalized := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	normalized = bytes.ReplaceAll(normalized, []byte("\r"), []byte("\n"))
	for rawLine := range bytes.SplitSeq(normalized, []byte("\n")) {
		line := string(decodeBuildOutput(rawLine))
		stream.pending = []byte(line)
		stream.oversized = len(line) > 65536
		body := line
		if i := strings.Index(line, ": "); i > 0 {
			body = line[i+2:]
		}
		if !stream.oversized && strings.TrimSpace(line) != "" && (diagnosticSecret.MatchString(line) || buildEnvironment.MatchString(body)) {
			stream.pending = nil
			output.WriteString("[redacted]\n")
			continue
		}
		if safe := filter.outputLine(0, &stream); safe != "" {
			trimmed := strings.TrimPrefix(safe, "Docker #0 · ")
			if diagnosticSecret.MatchString(trimmed) {
				trimmed = "[redacted]"
			}
			output.WriteString(trimmed + "\n")
		}
	}
	return output.String()
}

// 同一命令的产物一起打包，防止后续命令清空或覆盖输出目录。启动顺序仍按清单执行。
func (b *buildCache) buildAll(ctx context.Context, dir string, components []projectconfig.Component,
	platform string, packages map[string]componentBundle, redact *strings.Replacer, log func(string)) (string, error) {
	var order []commandKey
	groups := make(map[commandKey][]projectconfig.Component)
	for _, c := range components {
		key := componentCommand(c, platform)
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], c)
	}
	for _, key := range order {
		for _, c := range groups[key] {
			bundle, err := b.build(ctx, dir, c, platform, redact, log)
			if err != nil {
				return c.Name, err
			}
			packages[c.Name] = bundle
		}
	}
	return "", nil
}

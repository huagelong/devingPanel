package desktop

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func composeInputs(paths []string) []*ui.Signal[string] {
	inputs := make([]*ui.Signal[string], 0, len(paths))
	for _, path := range paths {
		inputs = append(inputs, ui.NewSignal(path))
	}
	return inputs
}

func (e *projectEditor) composeFiles() []string {
	fields := e.compose.Get()
	paths := make([]string, 0, len(fields))
	for _, field := range fields {
		paths = append(paths, field.Get())
	}
	return paths
}

// 首次添加镜像时使用默认文件，重新添加时保留已保存的文件顺序。
func (e *projectEditor) initialComposeFiles() []string {
	if len(e.manifest.Deploy.Compose.Files) > 0 {
		return e.manifest.Deploy.Compose.Files
	}
	return []string{"compose.yaml"}
}

func (a *App) projectComposeForm(editor *projectEditor) {
	ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
		ui.Text("Compose").Style(section)
		ui.Text(func() string {
			return a.t("按列表顺序合并。首个文件必须位于项目根目录。", "Files are merged in list order. The first file must be in the project root.")
		}).Style(muted)
		if len(editor.manifest.Builds) == 0 {
			ui.Text(func() string {
				return a.t("首次添加 Docker 时，点「保存」会同时保存「构建配置」页的修改。", "When adding Docker for the first time, Save also saves changes on the Build configuration tab.")
			}).Style(muted)
		}
		ui.Dynamic(func() {
			fields := editor.compose.Get()
			for index, field := range fields {
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					number := strconv.Itoa(index + 1)
					ui.Text(number + ".")
					ui.TextInput(field).Style(a.projectFieldStyle()).Label(func() string { return a.t("Compose 文件 ", "Compose file ") + number }).
						Disabled(a.projectChangesBlocked).Style(s.Grow(1), s.MinWidth(160))
					controls := ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Dynamic(func() s.Attr {
						if a.compact.Get() {
							return s.Width(s.Fill)
						}
						return s.Of()
					}))
					controls.Children(func() {
						projectRowButton(projectUp, func() string { return a.t("上移", "Move up") }).
							Disabled(func() bool { return index == 0 || a.projectChangesBlocked() }).
							OnClick(func() { moveComposeFile(editor, index, index-1) })
						projectRowButton(projectDown, func() string { return a.t("下移", "Move down") }).
							Disabled(func() bool { return index == len(fields)-1 || a.projectChangesBlocked() }).
							OnClick(func() { moveComposeFile(editor, index, index+1) })
						projectRowButton(projectRemove, func() string { return a.t("移除", "Remove") }).
							Disabled(func() bool { return len(fields) == 1 || a.projectChangesBlocked() }).
							OnClick(func() { editor.compose.Set(slices.Delete(slices.Clone(fields), index, index+1)) })
					})
				})
			}
		})
		a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加 Compose 文件", "Add Compose files") }).
			Disabled(func() bool { return editor.record.Directory == "" || a.projectChangesBlocked() }).
			Style(s.AlignSelf(s.Start)).OnClick(func() { a.pickComposeFiles(editor) })
		ui.Text(func() string {
			return a.t("桌面端保存时会按构建服务的镜像名创建缺失的 Compose 文件。发布时自动应用本次构建标签。", "The desktop app creates missing Compose files using the configured image names. Releases apply the current build tag.")
		}).Style(muted, s.Background(s.Palette.Surface), s.Radius(6), s.Padding(12, 16))
	})
}

func (a *App) projectComposeActionsBar(editor *projectEditor) {
	files := editor.initialComposeFiles()
	changed := func() bool { return !slices.Equal(editor.composeFiles(), files) }
	a.projectSaveButton(editor, func() {
		// 首次添加 Docker 时，镜像构建和 Compose 文件必须一起保存。
		if len(editor.manifest.Builds) == 0 {
			a.saveProjectBuilds(editor)
			return
		}
		manifest := editor.manifest
		manifest.Deploy.Compose.Files = editor.composeFiles()
		a.saveProjectManifest(editor, manifest)
	})
	ui.Show(changed, func() {
		a.secondaryIcon("undo", "放弃修改", "Discard changes").Disabled(a.projectChangesBlocked).OnClick(func() {
			editor.compose.Set(composeInputs(files))
			a.projects.message.Set(projectNoMessage)
		})
	})
}

func moveComposeFile(editor *projectEditor, from, to int) {
	fields := slices.Clone(editor.compose.Get())
	fields[from], fields[to] = fields[to], fields[from]
	editor.compose.Set(fields)
}

func (a *App) pickComposeFiles(editor *projectEditor) {
	if a.projectChangesBlocked() || editor.record.Directory == "" {
		return
	}
	a.projects.operation.Set(a.t("正在选择 Compose 文件", "Selecting Compose files"))
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	options := mygo.OpenDialogOptions{
		Parent: a.window, Title: a.t("选择 Compose 文件", "Select Compose files"),
		DefaultPath: editor.record.Directory, Multiple: true,
		Filters: []mygo.FileFilter{{Name: "Compose YAML", Extensions: []string{"yaml", "yml"}}},
	}
	go func() {
		paths, err := mygo.Dialog.Open(options)
		if err != nil {
			a.finishProject(nil, projectPickerError, "")
			return
		}
		for i, selected := range paths {
			relative, err := filepath.Rel(editor.record.Directory, selected)
			extension := strings.ToLower(filepath.Ext(relative))
			if err != nil || !filepath.IsLocal(relative) || (extension != ".yaml" && extension != ".yml") {
				a.finishProject(nil, projectComposePickerPath, "")
				return
			}
			paths[i] = filepath.ToSlash(relative)
		}
		mygo.RunOnMain(func() {
			current := editor.composeFiles()
			fields := slices.Clone(editor.compose.Get())
			for _, path := range paths {
				if !slices.Contains(current, path) {
					fields = append(fields, ui.NewSignal(path))
					current = append(current, path)
				}
			}
			editor.compose.Set(fields)
			a.projects.operation.Set("")
			a.projects.busy.Set(false)
		})
	}()
}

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

func (a *App) projectComposeForm(editor *projectEditor) {
	ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
		ui.Text("Compose").Style(section)
		ui.Text(func() string {
			return a.t("按列表顺序合并。首个文件必须位于项目根目录。", "Files are merged in list order. The first file must be in the project root.")
		}).Style(muted)
		ui.Dynamic(func() {
			fields := editor.compose.Get()
			for index, field := range fields {
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					number := strconv.Itoa(index + 1)
					ui.Text(number + ".")
					ui.TextInput(field).Style(a.projectFieldStyle()).Label(func() string { return a.t("Compose 文件 ", "Compose file ") + number }).
						Disabled(a.projectChangesBlocked).Style(s.Grow(1), s.MinWidth(160))
					controls := ui.Row().Style(s.Gap(8), s.Justify(s.End))
					if a.compact.Get() {
						controls.Style(s.Width(s.Fill))
					}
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
		ui.Button(func() string { return a.t("添加 Compose 文件", "Add Compose files") }).Style(a.actionButtonStyle()).
			Disabled(func() bool { return editor.record.Directory == "" || a.projectChangesBlocked() }).
			Style(s.AlignSelf(s.Start)).OnClick(func() { a.pickComposeFiles(editor) })
		ui.Text(func() string {
			return a.t("桌面端保存时会按构建服务的镜像名创建缺失的 Compose 文件。发布时自动应用本次构建标签。", "The desktop app creates missing Compose files using the configured image names. Releases apply the current build tag.")
		}).Style(muted, s.Background(s.Palette.Surface), s.Radius(6), s.Padding(12, 16))
	})
}

func (a *App) projectComposeActionsBar(editor *projectEditor) {
	unchanged := func() bool {
		return a.projectChangesBlocked() || slices.Equal(editor.composeFiles(), editor.manifest.Deploy.Compose.Files)
	}
	ui.PrimaryButton(func() string { return a.t("保存", "Save") }).Style(a.saveButtonStyle()).
		Disabled(func() bool { return a.projectChangesBlocked() || editor.record.Directory == "" }).OnClick(func() {
		manifest := editor.manifest
		manifest.Deploy.Compose.Files = editor.composeFiles()
		a.saveProjectManifest(editor, manifest)
	})
	ui.Show(func() bool { return !slices.Equal(editor.composeFiles(), editor.manifest.Deploy.Compose.Files) }, func() {
		ui.Button(func() string { return a.t("放弃修改", "Discard changes") }).Style(a.saveButtonStyle()).Disabled(unchanged).OnClick(func() {
			editor.compose.Set(composeInputs(editor.manifest.Deploy.Compose.Files))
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
			a.projects.busy.Set(false)
		})
	}()
}

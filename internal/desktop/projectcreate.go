package desktop

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type projectCreationDraft struct {
	name *ui.Signal[string]
	mode *ui.Signal[string]
}

type projectConfigPicker struct {
	directory string
	previous  *localstate.Project
	configs   []projectconfig.DiscoveredConfig
	imported  map[string]bool
	selected  *ui.Signal[string]
	issue     *ui.Signal[string]
}

func newProjectCreationDraft() *projectCreationDraft {
	return &projectCreationDraft{
		name: ui.NewSignal(""),
		mode: ui.NewSignal("docker"),
	}
}

func importedConfigMap(existing []localstate.Project, directory string, previous *localstate.Project) map[string]bool {
	imported := make(map[string]bool)
	targetDir := filepath.Clean(directory)
	for _, project := range existing {
		if previous != nil && project.ID == previous.ID {
			continue
		}
		if strings.EqualFold(filepath.Clean(project.Directory), targetDir) {
			imported[strings.ToLower(project.ManifestFile())] = true
		}
	}
	return imported
}

func (a *App) projectCreationDialog() {
	ui.DialogFor(a.projects.creation, func(draft *projectCreationDraft, dialog ui.Element) {
		a.renderDialog(dialog, dialogLayout{
			title: func() string { return a.t("新建项目", "New project") },
			close: func() { a.projects.creation.Set(nil) },
			content: func() {
				ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
					a.buildField(draft.name, "项目名", "Project name")
					ui.Column().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
						ui.Text(func() string { return a.t("发布方式", "Release mode") }).Style(s.FontWeight(s.Medium))
						a.releaseModeCards(draft.mode.Get, draft.mode.Set, a.projectChangesBlocked)
					})
				})
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "plus", func() string { return a.t("创建项目", "Create project") }).
					Disabled(func() bool {
						return a.projectChangesBlocked() || strings.TrimSpace(draft.name.Get()) == ""
					}).
					OnClick(func() {
						mode := draft.mode.Get()
						a.startProjectDraft(strings.TrimSpace(draft.name.Get()), projectconfig.ModeConfigFile("", mode), mode)
					})
			},
		})
	})
}

func (a *App) projectConfigPickerDialog() {
	ui.DialogFor(a.projects.configPicker, func(picker *projectConfigPicker, dialog ui.Element) {
		isRelink := picker.previous != nil
		titleText := func() string {
			if isRelink {
				return a.t("选择要关联的配置文件", "Select config file to relink")
			}
			return a.t("选择项目配置文件", "Select project config file")
		}
		confirmText := func() string {
			if isRelink {
				return a.t("确认关联", "Relink")
			}
			return a.t("确认导入", "Import")
		}
		configs := ui.NewSignalFunc(slices.Clone(picker.configs), slices.Equal)
		a.renderDialog(dialog, dialogLayout{
			title: titleText,
			close: func() { a.projects.configPicker.Set(nil) },
			content: func() {
				ui.Column().Style(s.Gap(12), s.MinWidth(0)).Children(func() {
					ui.Text(a.t("代码目录：", "Code directory: ") + picker.directory).Style(muted, s.FontSize(12), s.BreakAll(true))
					ui.Dynamic(func() {
						items := configs.Get()
						if len(items) == 0 {
							ui.Text(a.t("未自动发现有效的 devingPanel 配置文件，请手动选择目录内的 YAML 文件。", "No valid devingPanel config files were found automatically. Choose a YAML file inside this folder.")).Style(muted)
							return
						}
						list := func() {
							ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
								for _, item := range items {
									already := picker.imported[strings.ToLower(item.Path)]
									isSelected := func() bool { return picker.selected.Get() == item.Path }
									ui.ButtonBase().Label(item.Name + " " + item.Path).
										Disabled(func() bool { return already || a.projectChangesBlocked() }).
										Style(ghostStyle, s.Width(s.Fill), s.Justify(s.Start), s.Padding(10, 12), s.BorderWidth(1), s.Radius(6),
											s.Dynamic(func() s.Attr {
												if isSelected() {
													return s.Of(s.BorderColor(a.linkColor()), s.Background(a.theme.Get().Background.Mix(a.linkColor(), .10)))
												}
												return s.BorderColor(s.Palette.Border)
											})).
										OnClick(func() {
											picker.issue.Set("")
											picker.selected.Set(item.Path)
										}).
										Children(func() {
											ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
												ui.Text(item.Name).Style(s.FontWeight(s.Semibold), s.SingleLine(true)).TooltipTruncated()
												ui.Text(item.Path).Style(muted, s.FontSize(12), s.SingleLine(true)).TooltipTruncated()
											})
											if already {
												ui.Text(a.t("已导入", "Imported")).Style(muted, s.FontSize(12), s.NoShrink(true))
											} else {
												ui.Show(isSelected, func() {
													ui.Icon(actionIcon("check")).Style(s.Width(16), s.Height(16), s.NoShrink(true))
												})
											}
										})
								}
							})
						}
						if len(items) > 5 {
							ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(320)).Children(list)
						} else {
							list()
						}
					})
					a.secondaryIcon("folder", "选择目录内其他 YAML 文件", "Choose another YAML file in folder").
						Disabled(a.projectChangesBlocked).
						OnClick(func() { a.pickCustomConfigFile(picker, configs) })
					ui.Show(func() bool { return picker.issue.Get() != "" }, func() {
						ui.Text(picker.issue.Get).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
					})
				})
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "check", confirmText).
					Disabled(func() bool {
						sel := picker.selected.Get()
						return a.projectChangesBlocked() || sel == "" || picker.imported[strings.ToLower(sel)]
					}).
					OnClick(func() { a.confirmConfigSelection(picker, picker.selected.Get()) })
			},
		})
	})
}

func (a *App) pickCustomConfigFile(picker *projectConfigPicker, configs *ui.Signal[[]projectconfig.DiscoveredConfig]) {
	if a.projectChangesBlocked() {
		return
	}
	options := mygo.OpenDialogOptions{
		Parent:      a.window,
		Title:       a.t("选择配置文件", "Select config file"),
		DefaultPath: picker.directory,
		Filters:     []mygo.FileFilter{{Name: "YAML", Extensions: []string{"yaml", "yml"}}},
	}
	go func() {
		paths, err := mygo.Dialog.Open(options)
		if err != nil {
			mygo.RunOnMain(func() { picker.issue.Set(a.t("无法打开文件选择器，请重试。", "Could not open the file picker. Try again.")) })
			return
		}
		if len(paths) == 0 {
			return
		}
		resolved, err := filepath.EvalSymlinks(paths[0])
		if err != nil {
			mygo.RunOnMain(func() { picker.issue.Set(a.t("无法读取所选文件。", "Could not read the selected file.")) })
			return
		}
		relative, err := filepath.Rel(picker.directory, resolved)
		if err != nil || !filepath.IsLocal(relative) {
			mygo.RunOnMain(func() { picker.issue.Set(a.t("配置文件必须位于当前代码目录内。", "The config file must be inside the selected code directory.")) })
			return
		}
		normalized, err := projectconfig.NormalizeConfigFile(filepath.ToSlash(relative))
		if err != nil {
			mygo.RunOnMain(func() { picker.issue.Set(err.Error()) })
			return
		}
		manifest, _, err := projectconfig.LoadFile(picker.directory, normalized)
		if err != nil {
			mygo.RunOnMain(func() { picker.issue.Set(err.Error()) })
			return
		}
		mygo.RunOnMain(func() {
			if picker.imported[strings.ToLower(normalized)] {
				picker.issue.Set(a.t("该配置文件已导入，请选择其他文件。", "This config file is already imported. Choose another file."))
				return
			}
			picker.issue.Set("")
			items := slices.Clone(configs.Peek())
			if !slices.ContainsFunc(items, func(c projectconfig.DiscoveredConfig) bool { return strings.EqualFold(c.Path, normalized) }) {
				items = append(items, projectconfig.DiscoveredConfig{Path: normalized, Name: manifest.Name})
				picker.configs = items
				configs.Set(items)
			}
			picker.selected.Set(normalized)
		})
	}()
}

func (a *App) confirmConfigSelection(picker *projectConfigPicker, configFile string) {
	if a.projectChangesBlocked() || a.store == nil || configFile == "" {
		return
	}
	a.projects.configPicker.Set(nil)
	a.projects.operation.Set(a.t("正在读取项目配置", "Loading project configuration"))
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	store := a.store
	directory := picker.directory
	previous := picker.previous
	go func() {
		if previous != nil {
			a.relinkProjectToFile(store, *previous, directory, configFile)
			return
		}
		manifest, baseline, err := projectconfig.LoadFile(directory, configFile)
		if err != nil {
			a.finishProjectError(err)
			return
		}
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		record, err := store.ImportProjectEnv(ctx, directory, "", configFile)
		if err == nil && record.ConfigFile != configFile {
			err = store.SetProjectConfigFile(ctx, record.ID, configFile)
			record.ConfigFile = configFile
		}
		if err != nil {
			a.finishProject(nil, projectDatabaseError, "")
			return
		}
		a.loadProjectEditor(store, record, manifest, baseline, nil)
	}()
}

func (a *App) startProjectDraft(name, configFile, mode string) {
	if a.projectChangesBlocked() {
		return
	}
	configFile, err := projectconfig.NormalizeConfigFile(configFile)
	if err != nil {
		return
	}
	manifest := projectconfig.Manifest{
		Version: projectconfig.CurrentVersion, Name: name, Tag: "{timestamp}",
	}
	if mode != "direct" {
		manifest.Builds = []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Platform: "auto"}}
		manifest.Deploy = projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}}
	}
	editor := makeProjectEditor(localstate.Project{ConfigFile: configFile}, manifest, nil, nil)
	editor.releaseMode.Set(mode)
	editor.initialMode = mode
	editor.configFile.Set(configFile)
	a.projects.creation.Set(nil)
	a.applyProjectResult(editor, projectNoMessage, "")
}

func (a *App) selectUnconfiguredDirectory(draft *projectEditor, directory, configFile string) {
	mygo.RunOnMain(func() {
		editor := *draft
		editor.record.Directory, editor.record.ConfigFile, editor.baseline = directory, configFile, nil
		editor.configFile.Set(configFile)
		a.applyProjectResult(&editor, projectNoMessage, "")
	})
}

func (editor *projectEditor) adoptProjectDraft(draft *projectEditor) {
	if draft.environment.expanded.Get() {
		records := editor.environment.records
		editor.environment = draft.environment
		editor.environment.records = records
		editor.tab.Set("general")
	}
	if draft.name.Get() != draft.manifest.Name {
		editor.name.Set(draft.name.Get())
	}
	if draft.tag.Get() != draft.manifest.Tag {
		editor.tag.Set(draft.tag.Get())
	}
	// 新建草稿只包含新增项。自动移除的空镜像行不能清掉目录中已有的 Docker 配置。
	if rows := draft.components.Get(); len(rows) > 0 {
		editor.components.Set(append(slices.Clone(editor.components.Get()), rows...))
	}
	composeChanged := !slices.Equal(draft.composeFiles(), draft.manifest.Deploy.Compose.Files)
	if rows := draft.builds.Get(); len(rows) > 0 {
		firstDocker := len(editor.manifest.Builds) == 0
		addBuilds := draft.dockerBuildsDirty() || (firstDocker && composeChanged)
		if addBuilds {
			editor.builds.Set(append(slices.Clone(editor.builds.Get()), rows...))
			if draft.dockerIndex.Get() > 0 {
				editor.dockerIndex.Set(len(editor.manifest.Components) + draft.dockerIndex.Get())
			}
		}
		if composeChanged || (firstDocker && addBuilds) {
			editor.compose = draft.compose
		}
	}
	if !slices.Equal(draft.targets.Get(), draft.targetDraft.Get()) {
		editor.targetDraft = draft.targetDraft
	}
	editor.configFile.Set(editor.record.ManifestFile())
	mode := "docker"
	switch {
	case len(editor.components.Peek()) > 0 && len(editor.builds.Peek()) > 0:
		mode = "mixed"
	case len(editor.components.Peek()) > 0:
		mode = "direct"
	}
	editor.releaseMode.Set(mode)
	editor.initialMode = deriveReleaseMode(editor.manifest.Components, editor.manifest.Builds)
}

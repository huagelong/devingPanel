package desktop

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type projectMessage uint8

const (
	projectNoMessage projectMessage = iota
	projectDatabaseError
	projectRelinkError
	projectPickerError
	projectConfigError
	projectChanged
	projectMissing
	projectComposePickerPath
	projectDuplicateBuildArg
	projectTargetSaveAfterYAML
	projectTargetConfirmError
	projectIndexAfterYAML
	projectSaved
	projectTargetsSaved
	projectTargetsFailed
	projectVariableSaved
	projectVariableDeleted
	projectVariableValidated
	projectDeleted
	projectDeletePending
	projectDeleteFailed
)

type projectSummary struct {
	localstate.Project
	name      string
	checkedAt time.Time
	valid     bool
	timedOut  bool
}

type projectEditor struct {
	record      localstate.Project
	manifest    projectconfig.Manifest
	baseline    []byte
	name        *ui.Signal[string]
	tag         *ui.Signal[string]
	builds      *ui.Signal[[]*buildInput]
	compose     *ui.Signal[[]*ui.Signal[string]]
	targets     *ui.Signal[[]int64]
	targetDraft *ui.Signal[[]int64]
	tab         *ui.Signal[string]
	environment environmentEditor
	needsReview *ui.Signal[bool]
	reviewKeys  localstate.BackupProject
}

type projectPageState struct {
	afterSave               func()
	saveVariableAfterCreate bool
	entries                 *ui.Signal[[]projectSummary]
	loadFailed              *ui.Signal[bool]
	editor                  *ui.Signal[*projectEditor]
	busy                    *ui.Signal[bool]
	operation               *ui.Signal[string]
	message                 *ui.Signal[projectMessage]
	detail                  *ui.Signal[string]
	creationName            *ui.Signal[*ui.Signal[string]]
}

func newProjectPageState() projectPageState {
	return projectPageState{
		entries:      ui.NewSignalFunc([]projectSummary{}, slices.Equal),
		loadFailed:   ui.NewSignal(false),
		editor:       ui.NewSignal[*projectEditor](nil),
		busy:         ui.NewSignal(false),
		operation:    ui.NewSignal(""),
		message:      ui.NewSignal(projectNoMessage),
		detail:       ui.NewSignal(""),
		creationName: ui.NewSignal[*ui.Signal[string]](nil),
	}
}

func readProjectSummaries(records []localstate.Project) []projectSummary {
	entries := make([]projectSummary, 0, len(records))
	for _, record := range records {
		entries = append(entries, projectSummary{Project: record})
	}
	return entries
}

func (a *App) projectListFailed() bool {
	return a.dataStatus.Get() == "error" || a.projects.loadFailed.Get()
}

func (a *App) projectsPage() {
	a.projectCreationDialog()
	a.projectFeedback()
	if a.store != nil && a.projects.editor.Peek() == nil && !a.projects.busy.Peek() {
		entries := a.projects.entries.Peek()
		if len(entries) > 0 {
			index := slices.IndexFunc(entries, func(entry projectSummary) bool { return entry.ID == a.resources.projectID })
			a.openProject(entries[max(0, index)].Project)
		}
	}
	ui.Show(a.releaseWorkInProgress, func() {
		a.notice("发布相关操作进行中，配置暂时只读。", "Release work is in progress. Configuration is temporarily read-only.")
	})
	ui.DynamicOn(a.projects.editor.Get, func(editor *projectEditor) {
		if editor != nil {
			a.projectDetails(editor)
		} else {
			a.projectLoading()
			ui.Show(func() bool { return !a.projects.busy.Get() && a.dataReady() && !a.projects.loadFailed.Get() }, func() {
				ui.Text(func() string {
					if len(a.projects.entries.Get()) == 0 {
						return a.t("还没有项目", "No projects yet")
					}
					return a.t("请选择项目", "Choose a project")
				}).Style(title)
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					a.primaryIcon("plus", "新建项目", "New project").Disabled(a.projectChangesBlocked).OnClick(a.newProjectFromPane)
					a.secondaryIcon("import", "导入已配置项目", "Import configured project").Disabled(a.projectChangesBlocked).OnClick(a.importFromPane)
				})
			})
		}
	})
}

func (a *App) projectChangesBlocked() bool {
	return a.projects.busy.Get() || a.releaseWorkInProgress()
}

func (a *App) projectFieldStyle() s.Attr {
	return s.Of(controlMotion, s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.TextMuted), s.Focused(s.BorderColor(s.Palette.Focus)), s.Radius(6), s.Dynamic(func() s.Attr {
		if a.compact.Get() {
			return s.Height(44)
		}
		return s.Height(36)
	}))
}

var projectUp = svg(`<path d="m6 14 6-6 6 6"/>`)
var projectDown = svg(`<path d="m6 10 6 6 6-6"/>`)
var projectRemove = svg(`<path d="M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7M14 10v7"/>`)

func projectRowButton(icon *ui.SVG, label func() string) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(ghostStyle, s.Width(36), s.Height(36), s.Padding(0)).Children(func() { ui.Icon(icon).Style(s.Width(16), s.Height(16)) })
}

func (a *App) projectDetails(editor *projectEditor) {
	name := func() string {
		if editor.record.ID == 0 {
			return editor.name.Get()
		}
		return editor.manifest.Name
	}
	issue := func() string {
		if editor.record.Directory == "" {
			return a.t("请选择项目目录", "Select a project folder")
		}
		if editor.record.ID == 0 {
			return a.t("请先保存项目", "Save the project first")
		}
		return a.projectIssue(dashboardProject{entry: projectSummary{Project: editor.record}, targets: len(editor.targets.Get()), valid: editor.baseline != nil, needsReview: editor.needsReview.Get()})
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.compact.Get() {
			return s.Of(s.Direction(s.Vertical), s.Align(s.Start))
		}
		return s.Align(s.Center)
	}), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text(name).Style(title, s.FontSize(26))
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				if editor.record.Directory != "" {
					ui.Text(editor.record.Directory).Style(muted)
				}
				ui.Badge(func() string {
					if reason := issue(); reason != "" {
						return reason
					}
					return a.t("就绪", "Ready")
				})
			})
		})
		a.primaryIcon("rocket", "发布", "Release").Disabled(func() bool {
			return issue() != "" || a.projects.busy.Get() || a.releaseSelectionLocked()
		}).OnClick(func() {
			a.release.history.Set(false)
			a.release.step.Set(releaseProjectStep)
			a.navigate(deploy)
			a.selectReleaseProject(projectSummary{Project: editor.record, name: name()})
		})
	})
	ui.Show(editor.needsReview, func() { a.restoredProjectReview(editor) })
	tabs := [][3]string{{"general", "基本信息", "General"}, {"build", "构建配置", "Build configuration"}, {"compose", "Compose", "Compose"}, {"environment", "环境变量", "Environment variables"}, {"targets", "目标主机", "Target hosts"}, {"history", "发布历史", "Release history"}}
	ui.DynamicOn(a.compact.Get, func(compact bool) {
		columns := len(tabs)
		if compact {
			columns = 3
		}
		ui.Column().Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			for i := 0; i < len(tabs); i += columns {
				ui.Row().Style(s.Gap(8)).Children(func() {
					for _, tab := range tabs[i : i+columns] {
						label := func() string { return a.t(tab[1], tab[2]) }
						button := ui.ButtonBase().Label(label).Style(pressMotion, s.NoShrink(true), s.Padding(8, 4, 10, 4), s.MinWidth(44), s.Radius(0)).OnClick(func() { editor.tab.Set(tab[0]) }).Children(func() {
							tabIndicator(func() bool { return editor.tab.Get() == tab[0] })
							ui.Text(label).Style(controlMotion, s.TextColor(func() s.Color {
								if editor.tab.Get() == tab[0] {
									return s.Palette.Text
								}
								return s.Palette.TextMuted
							}))
						})
						if compact {
							button.Style(s.Basis(0), s.Grow(1), s.Height(44))
						}
					}
				})
			}
		})
	})
	ui.DynamicOn(editor.tab.Get, func(tab string) {
		if tab == "history" {
			if editor.record.ID == 0 {
				a.emptyProjectHistory()
			} else {
				a.projectReleaseHistory(editor.record.ID)
			}
			return
		}
		a.projectLoading()
		ui.Column().Style(pageMotion, s.Gap(12)).Children(func() {
			a.toolIcon("info", "配置摘要", "Configuration summary").Style(s.AlignSelf(s.Start)).OnClick(func() { a.projectSummaryVisible.Set(!a.projectSummaryVisible.Peek()) })
			ui.Show(a.projectSummaryVisible, func() { a.projectSidebar(editor) })
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Gap(16)).Children(func() {
					switch tab {
					case "build":
						a.projectBuildForm(editor)
					case "compose":
						a.projectComposeForm(editor)
					case "environment":
						a.projectEnvironmentForm(editor)
					case "targets":
						a.projectTargetForm(editor)

					default:
						a.projectGeneral(editor)
					}
				})
			})
		})
	})
}

func (a *App) projectSidebar(e *projectEditor) {
	ui.Column().Style(panel, s.Gap(8), s.MaxWidth(760), s.Width(s.Fill), s.Background(a.shellSurface)).Children(func() {
		row := func(zh, en string, value func() string) {
			ui.Row().Style(s.Gap(8), s.Padding(0, 0, 10, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Text(func() string { return a.t(zh, en) }).Style(muted, s.FontSize(12), s.Grow(1))
				ui.Text(value)
			})
		}
		row("项目文件", "Project file", func() string {
			if e.record.Directory == "" {
				return a.t("未选择目录", "No folder selected")
			}
			if e.baseline == nil {
				return a.t("待创建", "Pending creation")
			}
			return a.t("已读取", "Loaded")
		})
		row("构建服务", "Build services", func() string { return strconv.Itoa(len(e.builds.Get())) })
		row("Compose 文件", "Compose files", func() string { return strconv.Itoa(len(e.composeFiles())) })
		row("目标主机", "Target hosts", func() string { return strconv.Itoa(len(e.targetDraft.Get())) })
		ui.Text(func() string {
			return a.t("发布前请保存配置并核对目标主机。", "Save the configuration and review the target hosts before release.")
		}).Style(muted, s.FontSize(12))
		a.toolIcon("verify", "核对目标绑定", "Review target bindings").Style(s.AlignSelf(s.Start)).OnClick(func() { e.tab.Set("targets") })
	})
}
func (a *App) projectSaveAllControls(editor *projectEditor, blockLeaving func() bool) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.compact.Get() {
			return s.Of(s.Direction(s.Vertical), s.Align(s.Stretch))
		}
		return s.Of(s.Direction(s.Horizontal), s.Align(s.Center))
	}), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(12, 0), s.Gap(8), s.Wrap(true)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
			if editor.tab.Get() == "environment" && editor.record.Directory == "" {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(func() string { return a.t("保存 YAML 前请授权目录。", "Select a folder before saving YAML.") }).Style(muted, s.FontSize(12))
					a.toolIcon("folder", "选择目录", "Select folder").Disabled(a.projectChangesBlocked).OnClick(func() { a.pickProjectDirectory(editor) })
				})
			}
			ui.Text(func() string {
				if editor.tab.Get() == "environment" {
					return a.t("Ctrl+S 校验当前变量。环境变量请单独保存。", "Ctrl+S validates the current variable. Save it separately.")
				}
				if editor.record.ID == 0 {
					return a.t("首次保存会创建项目配置。全部保存也会保存本机目标绑定。", "The first save creates the project configuration. Save all also saves local target bindings.")
				}
				return a.t("全部保存包含 YAML 和本机绑定。环境变量请在对应页单独保存。", "Save all includes YAML and local targets. Save environment variables on their own tab.")
			}).Style(muted, s.FontSize(12))
		})
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center), s.AlignSelf(s.Stretch)).Children(func() {
			switch editor.tab.Get() {
			case "environment":
				validate := func() {
					form := &editor.environment
					a.projects.message.Set(projectNoMessage)
					if !form.expanded.Get() {
						form.message.Set(a.t("请先添加或编辑一个变量。", "Add or edit a variable first."))
					} else if a.validVariableDraft(form, form.scope.Get()) {
						form.message.Set("")
						a.projects.message.Set(projectVariableValidated)
					}
				}
				ui.Shortcut(ui.Cmd, ui.KeyS, func() {
					if !a.projectChangesBlocked() {
						validate()
					}
				})
				a.primaryIcon("verify", "校验变量", "Validate variable").Disabled(a.projectChangesBlocked).OnClick(validate)
			case "build":
				a.projectBuildActionsBar(editor)
			case "compose":
				a.projectComposeActionsBar(editor)
			case "targets":
				a.projectTargetActionsBar(editor)
			case "general":
				a.projectGeneralActions(editor, blockLeaving)
			}
			a.actionButton(ui.Button(""), "saveAll", func() string { return a.t("全部保存", "Save all") }, func() string { return a.t("正在保存项目", "Saving project") }, a.projects.busy, func() { a.saveAllProject(editor) }).
				Disabled(func() bool {
					if editor.record.ID == 0 {
						return a.projectChangesBlocked() || editor.record.Directory == ""
					}
					return a.projectChangesBlocked() || (!editor.yamlDirty() && slices.Equal(editor.targets.Get(), editor.targetDraft.Get()))
				})

		})
	})
}

func (e *projectEditor) dirty() bool {
	return e.yamlDirty() || !slices.Equal(e.targets.Get(), e.targetDraft.Get()) ||
		e.environment.dirty()
}

func (e *projectEditor) yamlDirty() bool {
	return e.name.Get() != e.manifest.Name || e.buildsDirty() ||
		!slices.Equal(e.composeFiles(), e.manifest.Deploy.Compose.Files)
}

func (a *App) projectGeneral(editor *projectEditor) {
	ui.Column().Style(s.Gap(10), s.MaxWidth(760)).Children(func() {
		ui.Text(func() string { return a.t("基本信息", "General") }).Style(section)
		ui.Text(func() string { return a.t("项目名", "Project name") })
		ui.TextInput(editor.name).Style(a.projectFieldStyle()).Label(func() string { return a.t("项目名", "Project name") }).
			Disabled(a.projectChangesBlocked).Style(s.Width(s.Fill), s.MaxWidth(360))
		ui.Text(func() string { return a.t("本地代码目录", "Local code directory") })
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(editor.record.Directory).Style(s.Grow(1), s.MinWidth(0), s.Padding(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), muted)
			if editor.record.ID == 0 {
				a.secondaryIcon("folder", "选择目录", "Select folder").
					Disabled(a.projectChangesBlocked).Style(s.AlignSelf(s.Start)).OnClick(func() { a.pickProjectDirectory(editor) })
			}
		})
		if editor.record.ID == 0 {
			if editor.record.Directory != "" && editor.baseline == nil {
				ui.Text(func() string {
					return a.t("目录中尚无 devingpanel.yaml，保存时创建", "No devingpanel.yaml in this folder. Saving will create it.")
				}).Style(muted)
			}
		}
	})
}

func (a *App) projectSaveButton(editor *projectEditor, save func()) {
	a.actionButton(ui.PrimaryButton(""), "save", func() string { return a.t("保存", "Save") }, func() string { return a.t("正在保存项目", "Saving project") }, a.projects.busy, save).
		Disabled(func() bool { return a.projectChangesBlocked() || editor.record.Directory == "" })
}

func (a *App) projectGeneralActions(editor *projectEditor, blockLeaving func() bool) {
	unchanged := func() bool { return a.projectChangesBlocked() || editor.name.Get() == editor.manifest.Name }
	a.projectSaveButton(editor, func() { a.saveProjectName(editor) })
	ui.Show(func() bool { return editor.name.Get() != editor.manifest.Name }, func() {
		a.secondaryIcon("undo", "放弃修改", "Discard changes").
			Disabled(unchanged).OnClick(func() { editor.name.Set(editor.manifest.Name) })
	})
	if editor.record.ID != 0 {
		a.secondaryIcon("refresh", "重新读取", "Reload").
			Disabled(blockLeaving).OnClick(func() { a.openProject(editor.record) })
	}
}

func (a *App) projectLoading() {
	ui.Show(delayedBusy(func() bool { return a.projects.busy.Get() || a.dataStatus.Get() == "loading" }), func() {
		a.loadingLine(func() string {
			if a.projects.operation.Get() != "" {
				return a.projects.operation.Get()
			}
			return a.t("正在读取项目", "Loading project")
		})
	})
}

func (message projectMessage) success() bool {
	switch message {
	case projectSaved, projectTargetsSaved, projectDeleted, projectVariableSaved, projectVariableDeleted, projectVariableValidated:
		return true
	}
	return false
}

func (a *App) watchProjectFeedback() {
	ui.Effect(func() {
		if a.projects.message.Get().success() {
			ui.OnCleanup(ui.Current().After(4*time.Second, func() { a.projects.message.Set(projectNoMessage) }))
		}
	})
}

func (a *App) operationResult(text func() string, success bool, dismiss func()) {
	icon := "alert"
	if success {
		icon = "check"
	}
	color := func() s.Color {
		if success {
			return a.theme.Get().Success
		}
		return a.theme.Get().Danger
	}
	ui.Overlay(func() {
		ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(16), s.Right(16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Row().Style(toastMotion, s.MaxWidth(520), s.Align(s.Center), s.Gap(12), s.Padding(12, 12, 12, 20),
				s.Radius(10), s.BorderWidth(1), s.BorderColor(func() s.Color { return color().Alpha(0.55) }),
				s.Background(func() s.Color { return a.theme.Get().Background.Mix(color(), 0.1) }),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 24, Color: s.RGBA(0, 0, 0, 0.18)})).Role(ui.RoleStatus).Children(func() {
				ui.Icon(shellIcons[icon]).Style(s.Width(22), s.Height(22), s.NoShrink(true), s.TextColor(color))
				ui.Text(text).Style(s.MinWidth(0), s.Shrink(1), s.FontSize(16), s.FontWeight(s.Semibold), s.BreakAll(true))
				a.toolIcon("close", "关闭提示", "Dismiss message").Style(s.NoShrink(true)).OnClick(dismiss)
			})
		})
	})
}

func (a *App) projectFeedback() {
	ui.Dynamic(func() {
		if a.projectListFailed() {
			a.notice("无法读取项目列表，请重新打开客户端。", "Could not load projects. Restart the app to retry.")
			return
		}
		message := a.projects.message.Get()
		if message == projectNoMessage {
			if editor := a.projects.editor.Get(); editor != nil && editor.tab.Get() == "environment" && editor.environment.message.Get() != "" {
				feedback := editor.environment.message
				a.operationResult(feedback.Get, false, func() { feedback.Set("") })
			}
			return
		}
		a.operationResult(func() string {
			switch message {
			case projectDeleted:
				return a.t("本机项目记录已删除。", "Local project entry deleted.")
			case projectDeletePending:
				return a.t("本机项目记录已删除。凭据清理将在下次启动时重试。", "Local project entry deleted. Credential cleanup will retry at the next start.")
			case projectSaved:
				return a.t("项目配置已保存。", "Project configuration saved.")
			case projectTargetsSaved:
				return a.t("本机绑定已保存。", "Local host bindings saved.")
			case projectTargetsFailed:
				return a.t("本机绑定保存失败，请重试。", "Could not save local host bindings. Try again.")
			case projectVariableValidated:
				return a.t("变量校验通过，尚未保存。", "Variable validated. Changes have not been saved.")
			case projectVariableSaved:
				return a.t("环境变量已保存。", "Environment variable saved.")
			case projectVariableDeleted:
				return a.t("环境变量已删除。", "Environment variable deleted.")
			case projectDeleteFailed:
				return a.t("无法删除项目。请结束进行中的发布并核实不确定的结果后重试。", "Could not delete the project. Complete active releases and verify uncertain results before retrying.")
			case projectPickerError:
				return a.t("无法打开目录选择器，请重试。", "Could not open the folder picker. Try again.")
			case projectChanged:
				return a.t("配置已被外部改动。放弃草稿后重新读取。", "The configuration changed on disk. Discard your draft and reload.")
			case projectComposePickerPath:
				return a.t("请选择项目目录内的 Compose YAML 文件。", "Select Compose YAML files inside the project directory.")
			case projectDuplicateBuildArg:
				return a.t("同一个构建项不能使用重复的参数名。", "Each argument name must be unique within its build.")
			case projectTargetSaveAfterYAML:
				return a.t("项目 YAML 已保存。目标主机绑定保存失败，请重试。", "Project YAML was saved. Could not save the target hosts. Try again.")
			case projectTargetConfirmError:
				return a.t("无法打开目标主机确认框，请重试。", "Could not open the target host confirmation. Try again.")
			case projectIndexAfterYAML:
				return a.t("项目 YAML 已保存。本机项目索引保存失败，请重试。", "Project YAML was saved. Could not save the local project index. Try again.")
			case projectRelinkError:
				return a.t("关联失败。请检查新目录是否已关联其他项目，或重新打开项目。", "Could not relink. Check whether another project uses this folder or reopen the project.")
			case projectMissing:
				return a.t("找不到 devingpanel.yaml 或项目目录。项目已移动时，请右键项目选择「重新关联目录」。", "Could not find devingpanel.yaml or the project folder. If it moved, right-click the project and choose Relink folder.")
			case projectConfigError:
				return a.t(a.projects.detail.Get(), "Could not read or save the project. Check the YAML, Dockerfile, and Compose paths and configuration.")
			default:
				return a.t("无法读取或保存本机项目索引，请重试。", "Could not read or save the local project index. Try again.")
			}
		}, message.success(), func() { a.projects.message.Set(projectNoMessage) })
	})
}

func (a *App) importProject() {
	a.pickProjectDirectory(nil)
}

func (a *App) pickProjectDirectory(draft *projectEditor) {
	a.selectProjectDirectory(draft, nil)
}

func (a *App) selectProjectDirectory(draft *projectEditor, previous *localstate.Project) {
	if a.projectChangesBlocked() || a.store == nil || previous != nil && a.unsavedProject() {
		return
	}
	a.projects.operation.Set(a.t("正在选择项目目录", "Selecting project folder"))
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	options := mygo.OpenDialogOptions{
		Parent: a.window, Directory: true,
		Title: a.t("选择项目目录", "Select project folder"),
	}
	if draft != nil {
		options.DefaultPath = draft.record.Directory
	}
	confirmation := mygo.MessageOptions{Parent: a.window, Title: a.t("重新关联项目目录？", "Relink project folder?"),
		Detail:  a.t("保留主机绑定、环境变量和发布历史。请确认新目录中的项目可信。", "Keeps host bindings, variables and release history. Verify that you trust the new project."),
		Buttons: []string{a.t("取消", "Cancel"), a.t("确认关联", "Relink")}}
	store := a.store
	go func() {
		paths, err := mygo.Dialog.Open(options)
		if err != nil {
			a.finishProject(nil, projectPickerError, "")
			return
		}
		if len(paths) == 0 {
			a.finishProject(nil, projectNoMessage, "")
			return
		}
		directory, err := filepath.EvalSymlinks(paths[0])
		if err != nil {
			a.finishProject(nil, projectMissing, "")
			return
		}
		manifest, baseline, err := projectconfig.Load(directory)
		if err != nil {
			if draft != nil && errors.Is(err, fs.ErrNotExist) {
				if _, statErr := os.Lstat(filepath.Join(directory, projectconfig.Filename)); errors.Is(statErr, fs.ErrNotExist) {
					a.selectUnconfiguredDirectory(draft, directory)
					return
				}
			}
			a.finishProjectError(err)
			return
		}
		if previous != nil {
			confirmation.Message = manifest.Name + "\n" + previous.Directory + "\n→ " + directory
			reply, confirmErr := a.confirmAction(confirmation, "folder")
			if confirmErr != nil || reply.Button != 1 {
				a.finishProject(nil, projectNoMessage, "")
				return
			}
			if _, current, loadErr := projectconfig.Load(directory); loadErr != nil || !slices.Equal(current, baseline) {
				a.finishProject(nil, projectChanged, "")
				return
			}
		}
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		var record localstate.Project
		if previous != nil {
			record, err = store.RelocateProject(ctx, *previous, directory)
			if err != nil {
				a.finishProject(nil, projectRelinkError, "")
				return
			}
			mygo.RunOnMain(func() {
				if a.release.project.Peek().ID == record.ID {
					a.release.project.Set(projectSummary{Project: record, name: manifest.Name})
					a.release.review.Set(nil)
					a.release.step.Set(releaseProjectStep)
				}
			})
		} else {
			record, err = store.ImportProject(ctx, directory)
		}
		if err != nil {
			a.finishProject(nil, projectDatabaseError, "")
			return
		}
		a.loadProjectEditor(store, record, manifest, baseline, draft)
	}()
}

func (a *App) openProject(record localstate.Project) {
	if a.projects.busy.Get() {
		return
	}
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	store := a.store
	go func() {
		manifest, baseline, err := projectconfig.Load(record.Directory)
		if err != nil {
			a.finishProjectError(err)
			return
		}
		a.loadProjectEditor(store, record, manifest, baseline, nil)
	}()
}

func (a *App) saveProjectName(editor *projectEditor) {
	manifest := editor.manifest
	manifest.Name = editor.name.Get()
	a.saveProjectManifest(editor, manifest)
}

func (a *App) saveProjectManifest(editor *projectEditor, manifest projectconfig.Manifest) {
	if editor.record.ID == 0 {
		a.saveProjectDraft(editor, false)
		return
	}
	if a.projectChangesBlocked() {
		return
	}
	a.projects.operation.Set(a.t("正在保存项目", "Saving project"))
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	go func() {
		source, err := projectconfig.Save(editor.record.Directory, editor.baseline, manifest)
		if err != nil {
			a.finishProjectError(err)
			return
		}
		mygo.RunOnMain(func() {
			saved := *editor
			saved.manifest, saved.baseline = manifest, source
			a.finishProject(&saved, projectSaved, "")
		})
	}()
}

func (a *App) loadProjectEditor(store *localstate.Store, record localstate.Project, manifest projectconfig.Manifest, baseline []byte, draft *projectEditor) {
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
	defer cancel()
	ids, err := store.ProjectTargets(ctx, record.ID)
	if err != nil {
		a.finishProject(nil, projectDatabaseError, "")
		return
	}
	variables, err := store.ProjectEnvironment(ctx, record.ID)
	if err != nil {
		a.finishProject(nil, projectDatabaseError, "")
		return
	}
	editor := makeProjectEditor(record, manifest, baseline, ids)
	needsReview, err := store.ProjectNeedsReview(ctx, record.ID)
	if err == nil && needsReview {
		editor.reviewKeys, err = store.ProjectReviewKeys(ctx, record.ID)
	}
	if err != nil {
		a.finishProject(nil, projectDatabaseError, "")
		return
	}
	mygo.RunOnMain(func() {
		editor.needsReview.Set(needsReview)
		editor.environment.records.Set(variables)
		if draft != nil {
			editor.adoptProjectDraft(draft)
		}
		a.finishProject(editor, projectNoMessage, "")
	})
}

func makeProjectEditor(record localstate.Project, manifest projectconfig.Manifest, baseline []byte, targets []int64) *projectEditor {
	return &projectEditor{
		record: record, manifest: manifest, baseline: baseline,
		name:        ui.NewSignal(manifest.Name),
		tag:         ui.NewSignal(manifest.Tag),
		builds:      ui.NewSignalFunc(buildInputs(manifest.Builds), slices.Equal),
		compose:     ui.NewSignalFunc(composeInputs(manifest.Deploy.Compose.Files), slices.Equal),
		targets:     ui.NewSignalFunc(targets, slices.Equal),
		targetDraft: ui.NewSignalFunc(slices.Clone(targets), slices.Equal),
		tab:         ui.NewSignal("general"),
		needsReview: ui.NewSignal(false),
		environment: newEnvironmentEditor(nil),
	}
}

func (a *App) finishProjectError(err error) {
	switch {
	case errors.Is(err, projectconfig.ErrChanged):
		a.finishProject(nil, projectChanged, "")
	case errors.Is(err, fs.ErrNotExist):
		a.finishProject(nil, projectMissing, "")
	default:
		a.finishProject(nil, projectConfigError, err.Error())
	}
}

func (a *App) finishProject(editor *projectEditor, message projectMessage, detail string) {
	mygo.RunOnMain(func() {
		a.projects.detail.Set(detail)
		a.projects.message.Set(message)
		if editor != nil && editor.record.ID != 0 {
			a.resources.projectID = editor.record.ID
			entry := projectSummary{Project: editor.record, name: editor.manifest.Name, valid: editor.baseline != nil, checkedAt: time.Now()}
			entries := slices.Clone(a.projects.entries.Get())
			index := slices.IndexFunc(entries, func(old projectSummary) bool { return old.ID == entry.ID })
			if index < 0 {
				entries = append(entries, entry)
			} else {
				entries[index] = entry
			}
			a.projects.entries.Set(entries)
		}
		if editor != nil {
			a.projects.editor.Set(editor)
		}
		a.projects.operation.Set("")
		a.projects.busy.Set(false)
		if a.projects.saveVariableAfterCreate {
			a.projects.saveVariableAfterCreate = false
			if message == projectSaved && editor != nil && editor.record.ID != 0 && editor.environment.dirty() {
				a.saveProjectEnvironment(editor, 0)
			}
		}
		next := a.projects.afterSave
		a.projects.afterSave = nil
		if next != nil && message == projectSaved && editor != nil && !editor.dirty() {
			next()
		}
	})
}

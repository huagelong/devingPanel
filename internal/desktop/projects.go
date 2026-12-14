package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
	projectDeleted
	projectDeletePending
	projectDeleteFailed
)

type projectSummary struct {
	localstate.Project
	name string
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
}

type projectPageState struct {
	entries      *ui.Signal[[]projectSummary]
	editor       *ui.Signal[*projectEditor]
	busy         *ui.Signal[bool]
	message      *ui.Signal[projectMessage]
	detail       *ui.Signal[string]
	creationName *ui.Signal[*ui.Signal[string]]
}

func newProjectPageState() projectPageState {
	return projectPageState{
		entries:      ui.NewSignalFunc([]projectSummary{}, slices.Equal),
		editor:       ui.NewSignal[*projectEditor](nil),
		busy:         ui.NewSignal(false),
		message:      ui.NewSignal(projectNoMessage),
		detail:       ui.NewSignal(""),
		creationName: ui.NewSignal[*ui.Signal[string]](nil),
	}
}

func readProjectSummaries(records []localstate.Project) []projectSummary {
	entries := make([]projectSummary, 0, len(records))
	for _, record := range records {
		manifest, _, _ := projectconfig.Load(record.Directory)
		entries = append(entries, projectSummary{Project: record, name: manifest.Name})
	}
	return entries
}

func (a *App) projectsPage() {
	ui.Show(a.releaseWorkInProgress, func() {
		a.notice("发布相关操作进行中，配置暂时只读。", "Release work is in progress. Configuration is temporarily read-only.")
	})
	ui.DynamicOn(a.projects.editor.Get, func(editor *projectEditor) {
		if editor != nil {
			a.projectDetails(editor)
		} else {
			a.projectList()
		}
	})
}

func (a *App) projectChangesBlocked() bool {
	return a.projects.busy.Get() || a.releaseWorkInProgress()
}

func (a *App) projectList() {
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return a.t("项目", "Projects") }).Style(title, s.Grow(1))
		blocked := func() bool {
			status := a.dataStatus.Get()
			return a.projectChangesBlocked() || (status != "ready" && status != "save-error")
		}
		ui.Button(func() string { return a.t("导入已配置项目", "Import configured project") }).
			Style(a.actionButtonStyle()).Disabled(blocked).OnClick(a.importProject)
		ui.PrimaryButton(func() string { return a.t("新建项目", "New project") }).Style(a.actionButtonStyle()).
			Disabled(blocked).OnClick(func() { a.projects.creationName.Set(ui.NewSignal("")) })
	})
	a.projectCreationDialog()
	a.projectFeedback()
	status := a.watchProjectListStatus()
	history := a.loadDashboardHistory()
	loading := ui.NewMemo(func() bool { return status.Get() == nil })
	failed := ui.NewMemo(func() bool { return status.Get() != nil && status.Get().err != nil })
	noProjects := ui.NewMemo(func() bool { return status.Get() == nil || len(status.Get().projects) == 0 })
	rows := func() []dashboardProject {
		if loaded := status.Get(); loaded != nil {
			return loaded.projects
		}
		return nil
	}
	ui.Dynamic(func() {
		switch {
		case a.dataStatus.Get() == "error" || failed.Get():
			a.notice("无法读取项目列表", "Could not read projects")
			return
		case loading.Get():
			a.notice("正在读取项目", "Loading projects")
			return
		}
		ui.Text(func() string {
			return fmt.Sprintf(a.t("项目 · %d 项", "Projects · %d items"), len(rows()))
		}).Style(muted)
		if noProjects.Get() {
			ui.Column().Style(panel, s.Align(s.Center), s.Padding(32), s.Gap(12)).Children(func() {
				ui.Text(func() string { return a.t("还没有项目", "No projects yet") }).Style(section)
				ui.PrimaryButton(func() string { return a.t("新建项目", "New project") }).Style(a.actionButtonStyle()).
					Disabled(a.projectChangesBlocked).OnClick(func() { a.projects.creationName.Set(ui.NewSignal("")) })
			})
			return
		}
		latest := map[int64]string{}
		if data := history.Get(); data != nil && data.latestErr == nil {
			for _, task := range data.latest {
				latest[task.ProjectID] = task.Tag
			}
		}
		wide := a.wide.Get()
		ui.Column().Style(panel, s.Padding(0), s.Gap(0)).Children(func() {
			if wide {
				ui.Row().Style(s.Gap(8), s.Padding(10, 14), s.Background(s.Palette.Surface)).Children(func() {
					for _, label := range [][2]string{{"项目名", "Name"}, {"本地路径", "Local path"}, {"绑定主机数", "Bound hosts"}, {"最近发布", "Last release"}, {"状态", "Status"}} {
						ui.Text(func() string { return a.t(label[0], label[1]) }).Style(muted, s.Grow(1), s.Basis(0), s.MinWidth(0))
					}
					ui.Row().Style(s.Width(108), s.Justify(s.End)).Children(func() { ui.Text(a.t("操作", "Actions")).Style(muted) })
				})
			}
			ui.For(rows, func(row dashboardProject) int64 { return row.entry.ID }, func(row dashboardProject) {
				a.projectListRow(row, latest[row.entry.ID], wide)
			})
		})
	})
}

func (a *App) projectListRow(row dashboardProject, latest string, wide bool) {
	entry := row.entry
	name := entry.name
	if name == "" {
		name = filepath.Base(entry.Directory)
	}
	if latest == "" {
		latest = "—"
	}
	ready := row.valid && row.targets > 0
	cells := []func(){
		func() {
			ghost(func() string { return name }).Disabled(a.projects.busy).Style(s.AlignSelf(s.Start), s.MaxWidth(s.Fill)).
				OnClick(func() { a.openProject(entry.Project) })
		},
		func() { ui.Text(entry.Directory).Style(muted, s.Width(s.Fill)) },
		func() { ui.Text(strconv.Itoa(row.targets)).Style(muted) },
		func() { ui.Text(latest).Style(muted) },
		func() {
			if ready {
				a.historyResultBadge(a.t("就绪", "Ready"), "success")
			} else {
				a.historyResultBadge(a.t("待完善", "Needs setup"), "warning")
			}
		},
	}
	actions := func() {
		ui.Button(func() string { return a.t("发布", "Release") }).Disabled(func() bool {
			return !ready || a.projectChangesBlocked() || a.release.batchWaiting.Get() != "" || a.release.batchVerifying.Get() != ""
		}).OnClick(func() {
			a.release.history.Set(false)
			a.release.step.Set(1)
			a.navigate(deploy)
			a.selectReleaseProject(entry)
		})
		projectRowButton(shellIcons["more"], func() string { return a.t("更多操作", "More actions") }).
			Label(func() string { return a.t("更多操作", "More actions") + " · " + name }).
			Disabled(a.projects.busy).PopoverMenuButton(func(menu *ui.Menu) {
			menu.Item(a.t("编辑", "Edit")).OnClick(func() { a.openProject(entry.Project) })
			menu.Item(a.t("删除", "Delete")).Danger().Disabled(a.releaseWorkInProgress()).
				OnClick(func() { a.requestProjectDeletion(entry, name) })
		})
	}
	divider := s.Of(rowMotion, s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(10, 14), s.Gap(8))
	if wide {
		ui.Row().Style(divider, s.Align(s.Center)).Children(func() {
			for _, render := range cells {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(render)
			}
			ui.Row().Style(s.Width(108), s.Justify(s.End), s.Gap(4), s.Wrap(true)).Children(actions)
		})
	} else {
		ui.Column().Style(divider).Children(func() {
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				cells[0]()
				ui.Box().Style(s.Grow(1))
				cells[4]()
			})
			cells[3]()
			details := ui.NewSignal(false)
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				actions()
				ui.Box().Style(s.Grow(1))
				ghost(func() string { return a.t("更多项目信息", "More project information") }).
					Style(s.AlignSelf(s.Start)).OnClick(func() { details.Set(!details.Get()) })
			})
			ui.Show(details, func() {
				cells[1]()
				ui.Text(func() string { return fmt.Sprintf(a.t("%d 台目标主机", "%d target hosts"), row.targets) }).Style(muted)
				ui.Text(func() string { return a.t("最近发布", "Last release") + " · " + latest }).Style(muted)
			})
		})
	}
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
	return ui.ButtonBase().Label(label).Style(ghostStyle, s.Width(36), s.Height(36)).Children(func() { ui.Icon(icon).Style(s.Width(16), s.Height(16)) })
}

func (a *App) projectDetails(editor *projectEditor) {
	blockLeaving := func() bool { return a.projects.busy.Get() || (editor.record.ID != 0 && editor.dirty()) }
	name := func() string {
		if editor.record.ID == 0 {
			return editor.name.Get()
		}
		return editor.manifest.Name
	}
	ready := func() bool {
		return editor.record.ID != 0 && editor.baseline != nil && len(editor.targets.Get()) > 0 && !editor.dirty() && !editor.needsReview.Get()
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
		ghost(func() string { return a.t("项目", "Projects") }).Style(s.Padding(0)).Label(func() string { return a.t("返回项目列表", "Back to projects") }).Disabled(blockLeaving).OnClick(func() { a.projects.message.Set(projectNoMessage); a.projects.editor.Set(nil) })
		ui.Text("›").Style(muted)
		ui.Text(name).Style(muted)
	})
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
					if ready() {
						return a.t("就绪", "Ready")
					}
					return a.t("待完善", "Needs setup")
				})
			})
		})
		ui.PrimaryButton(func() string { return a.t("发布", "Release") }).Disabled(func() bool {
			return !ready() || a.projectChangesBlocked() || a.release.batchWaiting.Get() != "" || a.release.batchVerifying.Get() != ""
		}).OnClick(func() {
			a.release.history.Set(false)
			a.release.step.Set(1)
			a.navigate(deploy)
			a.selectReleaseProject(projectSummary{editor.record, name()})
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
		a.projectFeedback()
		ui.Row().Style(pageMotion, s.Gap(32), s.Align(s.Start)).Children(func() {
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
			ui.Show(a.projectSummaryVisible, func() { a.projectSidebar(editor) })
		})
		if tab == "environment" {
			a.projectSaveAllControls(editor, blockLeaving)
		}
	})
}

func (a *App) projectSidebar(e *projectEditor) {
	ui.Column().Style(panel, s.Gap(17), s.Width(260), s.Background(a.shellSurface)).Children(func() {
		ui.Text(func() string { return a.t("配置摘要", "Configuration summary") }).Style(section, s.FontSize(16))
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
		ghost(func() string { return a.t("核对目标绑定", "Review target bindings") }).Style(s.AlignSelf(s.Start)).OnClick(func() { e.tab.Set("targets") })
	})
}
func (a *App) saveButtonStyle() s.Attr {
	return s.Dynamic(func() s.Attr {
		if a.compact.Get() {
			return s.Of(s.Grow(1), s.Basis(0), s.MinWidth(90), s.Height(40), s.Padding(0, 6))
		}
		return s.Grow(0)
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
					ghost(func() string { return a.t("选择目录", "Select folder") }).Disabled(a.projectChangesBlocked).OnClick(func() { a.pickProjectDirectory(editor) })
				})
			}
			ui.Text(func() string {
				if editor.tab.Get() == "environment" {
					return a.t("Ctrl+S 校验变量名。环境变量请单独保存。", "Ctrl+S validates variable names. Save variables separately.")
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
					if form.expanded.Get() && !validEnvironmentName(strings.TrimSpace(form.name.Get())) {
						form.message.Set(a.t("请检查变量名。名称可能为空、格式错误或为发布保留。", "Check the name. It may be empty, invalid or reserved."))
						return
					}
					form.message.Set(a.t("变量名校验通过。", "Variable names validated."))
				}
				ui.Shortcut(ui.Cmd, ui.KeyS, func() {
					if !a.projectChangesBlocked() {
						validate()
					}
				})
				ui.PrimaryButton(func() string { return a.t("校验变量名", "Validate variable names") }).Style(a.saveButtonStyle()).Disabled(a.projectChangesBlocked).OnClick(validate)
			case "build":
				a.projectBuildActionsBar(editor)
			case "compose":
				a.projectComposeActionsBar(editor)
			case "targets":
				a.projectTargetActionsBar(editor)
			case "general":
				a.projectGeneralActions(editor, blockLeaving)
			}
			ui.Button(func() string { return a.t("全部保存", "Save all") }).Style(a.saveButtonStyle()).
				Disabled(func() bool {
					if editor.record.ID == 0 {
						return a.projectChangesBlocked() || editor.record.Directory == ""
					}
					return a.projectChangesBlocked() || (!editor.yamlDirty() && slices.Equal(editor.targets.Get(), editor.targetDraft.Get()))
				}).OnClick(func() { a.saveAllProject(editor) })

		})
	})
}

func (e *projectEditor) dirty() bool {
	return e.yamlDirty() || !slices.Equal(e.targets.Get(), e.targetDraft.Get()) ||
		e.environment.name.Get() != "" || e.environment.value.Get() != ""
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
				ui.Button(func() string { return a.t("选择目录", "Select folder") }).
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

func (a *App) projectGeneralActions(editor *projectEditor, blockLeaving func() bool) {
	unchanged := func() bool { return a.projectChangesBlocked() || editor.name.Get() == editor.manifest.Name }
	ui.PrimaryButton(func() string { return a.t("保存", "Save") }).Style(a.saveButtonStyle()).
		Disabled(func() bool { return a.projectChangesBlocked() || editor.record.Directory == "" }).OnClick(func() { a.saveProjectName(editor) })
	ui.Show(func() bool { return editor.name.Get() != editor.manifest.Name }, func() {
		ui.Button(func() string { return a.t("放弃修改", "Discard changes") }).Style(a.saveButtonStyle()).
			Disabled(unchanged).OnClick(func() { editor.name.Set(editor.manifest.Name) })
	})
	if editor.record.ID != 0 {
		ui.Button(func() string { return a.t("重新读取", "Reload") }).Style(a.saveButtonStyle()).
			Disabled(blockLeaving).OnClick(func() { a.openProject(editor.record) })
	}
}

func (a *App) projectFeedback() {
	ui.Show(func() bool { return a.projects.busy.Get() || a.dataStatus.Get() == "loading" }, func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Spinner().Style(s.Width(16), s.Height(16))
			ui.Text(func() string { return a.t("正在读取或保存项目", "Reading or saving project") }).Style(muted)
		})
	})
	ui.Show(func() bool {
		return a.projects.message.Get() == projectSaved || a.projects.message.Get() == projectDeleted || a.projects.message.Get() == projectDeletePending
	}, func() {
		ui.Text(func() string {
			switch a.projects.message.Get() {
			case projectDeleted:
				return a.t("本机项目记录已删除。", "Local project entry deleted.")
			case projectDeletePending:
				return a.t("本机项目记录已删除。凭据清理将在下次启动时重试。", "Local project entry deleted. Credential cleanup will retry at the next start.")
			default:
				return a.t("项目配置已保存。", "Project configuration saved.")
			}
		}).Style(muted, toastMotion)
	})
	ui.Show(func() bool {
		message := a.projects.message.Get()
		return (message != projectNoMessage && message != projectSaved && message != projectDeleted && message != projectDeletePending) || a.dataStatus.Get() == "error"
	}, func() {
		ui.Text(func() string {
			switch a.projects.message.Get() {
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
			case projectMissing:
				return a.t("找不到 devingpanel.yaml 或项目目录，请检查路径。", "Could not find devingpanel.yaml or the project directory. Check the path.")
			case projectConfigError:
				return a.t(a.projects.detail.Get(), "Could not read or save the project. Check the YAML, Dockerfile, and Compose paths and configuration.")
			default:
				return a.t("无法读取或保存本机项目索引，请重试。", "Could not read or save the local project index. Try again.")
			}
		}).Style(s.TextColor(s.Palette.Danger))
	})
}

func (a *App) importProject() {
	a.pickProjectDirectory(nil)
}

func (a *App) pickProjectDirectory(draft *projectEditor) {
	if a.projectChangesBlocked() || a.store == nil {
		return
	}
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	options := mygo.OpenDialogOptions{
		Parent: a.window, Directory: true,
		Title: a.t("选择项目目录", "Select project folder"),
	}
	if draft != nil {
		options.DefaultPath = draft.record.Directory
	}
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
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		record, err := store.ImportProject(ctx, directory)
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
	if err != nil {
		a.finishProject(nil, projectDatabaseError, "")
		return
	}
	mygo.RunOnMain(func() {
		editor.needsReview.Set(needsReview)
		editor.environment = newEnvironmentEditor(a.t("项目通用", "Project-wide"), variables)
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
			entry := projectSummary{Project: editor.record, name: editor.manifest.Name}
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
		a.projects.busy.Set(false)
	})
}

package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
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
	projectMixedHostGroups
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
	configFile  *ui.Signal[string]
	releaseMode *ui.Signal[string]
	initialMode string
	tag         *ui.Signal[string]
	components     *ui.Signal[[]*componentInput]
	dockerIndex    *ui.Signal[int]
	dockerExpanded *ui.Signal[bool]
	builds         *ui.Signal[[]*buildInput]
	compose     *ui.Signal[[]*ui.Signal[string]]
	targets      *ui.Signal[[]int64]
	targetDraft  *ui.Signal[[]int64]
	envGroup       *ui.Signal[string]
	envRecords     *ui.Signal[map[string]localstate.Project]
	envTargetMap   *ui.Signal[map[string][]int64]
	enabledGroups  *ui.Signal[[]string]
	envVarCountMap *ui.Signal[map[string]int]
	tab            *ui.Signal[string]
	environment    environmentEditor
	needsReview    *ui.Signal[bool]
	reviewKeys     localstate.BackupProject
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
	creation                *ui.Signal[*projectCreationDraft]
	configPicker            *ui.Signal[*projectConfigPicker]
	groupPicker             *ui.Signal[bool]
	envDialog               *ui.Signal[string]
	testLogDialog           *ui.Signal[*componentInput]
}

func newProjectPageState() projectPageState {
	return projectPageState{
		entries:       ui.NewSignalFunc([]projectSummary{}, slices.Equal),
		loadFailed:    ui.NewSignal(false),
		editor:        ui.NewSignal[*projectEditor](nil),
		busy:          ui.NewSignal(false),
		operation:     ui.NewSignal(""),
		message:       ui.NewSignal(projectNoMessage),
		detail:        ui.NewSignal(""),
		creation:      ui.NewSignal[*projectCreationDraft](nil),
		configPicker:  ui.NewSignal[*projectConfigPicker](nil),
		groupPicker:   ui.NewSignal(false),
		envDialog:     ui.NewSignal(""),
		testLogDialog: ui.NewSignal[*componentInput](nil),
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
	a.projectConfigPickerDialog()
	a.projectGroupPickerDialog()
	a.projectEnvDialog()
	a.componentTestLogDialog()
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
					a.secondaryIcon("folderImport", "导入已配置项目", "Import configured project").Disabled(a.projectChangesBlocked).OnClick(a.importFromPane)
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

const projectContentWidth = 1120

func (a *App) projectDetails(editor *projectEditor) {
	content := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(projectContentWidth), s.AlignSelf(s.Center), s.Gap(24))
	size := content.Size()
	content.Children(func() {
		ui.DynamicOn(editor.tab.Get, func(tab string) {
			if tab == "history" {
				historyID := editor.activeEnvRecord().ID
				if historyID == 0 {
					historyID = editor.record.ID
				}
				if historyID == 0 {
					a.emptyProjectHistory()
				} else {
					a.projectReleaseHistory(historyID)
				}
				return
			}
			a.projectLoading()
			split := func() bool { return !a.compact.Get() && size.Get().Width >= 800 }
			ui.Column().Style(pageMotion, s.Gap(16)).Children(func() {
				ui.Show(func() bool { return !split() }, func() {
					label := func() string { return a.t("发布就绪清单", "Release checklist") }
					ui.ButtonBase().Label(label).Style(ghostStyle, s.Height(44), s.Background(a.shellSurface), s.Padding(0, 12)).OnClick(func() {
						a.projectSummaryVisible.Set(!a.projectSummaryVisible.Peek())
					}).Children(func() {
						ui.Icon(actionIcon("check")).Style(s.Width(16), s.Height(16))
						ui.Text(label).Style(s.Grow(1))
						ui.Icon(func() *ui.SVG {
							if a.projectSummaryVisible.Get() {
								return projectUp
							}
							return projectDown
						}).Style(s.Width(16), s.Height(16))
					})
					ui.Show(a.projectSummaryVisible, func() { a.projectSidebar(editor, false) })
				})
				ui.Row().Style(s.Align(s.Start), s.Gap(40)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						switch tab {
						case "build":
							a.projectBuildForm(editor)
						default:
							a.projectGeneral(editor)
						}
					})
					ui.Show(split, func() { a.projectSidebar(editor, true) })
				})
			})
		})
	})
}

func (a *App) projectHeader(editor *projectEditor) {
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
		if editor.baseline == nil {
			return a.t("请先保存当前模式配置", "Save this mode configuration first")
		}
		totalTargets := 0
		if enabled := editor.projectEnabledGroups(); len(enabled) > 0 {
			for _, g := range enabled {
				totalTargets += a.groupHostCount(editor, g)
			}
		}
		if totalTargets == 0 {
			totalTargets = editor.totalSavedTargets()
		}
		if reason := a.projectIssue(dashboardProject{entry: projectSummary{Project: editor.record}, targets: totalTargets, valid: editor.baseline != nil, needsReview: editor.needsReview.Get()}); reason != "" {
			return reason
		}
		if editor.envDirty() {
			return a.t("请先保存项目修改", "Save project changes first")
		}
		return ""
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Box().Style(s.Width(48), s.Height(48), s.NoShrink(true), s.Background(s.Palette.Surface), s.Radius(8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(actionIcon("box")).Style(s.Width(24), s.Height(24))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(12)).Children(func() {
				ui.Text(name).Style(title, s.MinWidth(0))
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
						if issue() != "" {
							return s.Palette.Warning
						}
						return s.Palette.Success
					}))
					ui.Text(func() string {
						if reason := issue(); reason != "" {
							return reason
						}
						return a.t("就绪", "Ready")
					}).Style(s.FontSize(13), s.MinWidth(0))
				})
			})
			if editor.record.Directory != "" {
				ui.Text(func() string {
					subtitle := editor.record.Directory
					if cfg := editor.configFilePath(); cfg != "" {
						subtitle += " · " + cfg
					}
					return subtitle
				}).Style(muted, s.FontSize(13))
			}
		})
		a.namedAction(ui.PrimaryButton(""), "rocket", func() string { return a.t("发布", "Release") }).Style(s.NoShrink(true), s.Padding(8, 16)).Disabled(func() bool {
			return issue() != "" || a.projects.busy.Get() || a.releaseSelectionLocked()
		}).OnClick(func() {
			target := editor.bestReleaseProject()
			summary := projectSummary{Project: target, name: name()}
			dirKey := strings.ToLower(filepath.Clean(editor.record.Directory))
			envCount := 0
			for _, entry := range a.projects.entries.Peek() {
				if strings.ToLower(filepath.Clean(entry.Directory)) == dirKey {
					envCount++
				}
			}
			a.release.history.Set(false)
			a.release.step.Set(releaseProjectStep)
			a.navigate(deploy)
			if envCount > 1 {
				a.chooseRelease(summary)
			} else {
				a.selectReleaseProject(summary)
			}
		})
	})
	ui.Show(editor.needsReview, func() { a.restoredProjectReview(editor) })
}

func (a *App) projectTabs(editor *projectEditor, narrow func() bool) {
	tabs := [][3]string{{"general", "基本信息", "General"}, {"build", "构建配置", "Build configuration"}, {"history", "发布历史", "Release history"}}
	ui.DynamicOn(narrow, func(compact bool) {
		columns := len(tabs)
		if compact {
			columns = 2
		}
		ui.Column().Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			for i := 0; i < len(tabs); i += columns {
				gap := float32(20)
				if compact {
					gap = 4
				}
				ui.Row().Style(s.Gap(gap)).Children(func() {
					for _, tab := range tabs[i:min(i+columns, len(tabs))] {
						label := func() string { return a.t(tab[1], tab[2]) }
						button := ui.ButtonBase().Label(label).Style(pressMotion, s.NoShrink(true), s.Padding(8, 4, 10, 4), s.MinWidth(44), s.Radius(0)).OnClick(func() { editor.tab.Set(tab[0]) }).Children(func() {
							tabIndicator(func() bool { return editor.tab.Get() == tab[0] })
							ui.Text(label).Style(controlMotion, s.Dynamic(func() s.Attr {
								if editor.tab.Get() == tab[0] {
									return s.FontWeight(s.Semibold)
								}
								return s.Of()
							}), s.TextColor(func() s.Color {
								if editor.tab.Get() == tab[0] {
									return s.Palette.Text
								}
								return s.Palette.TextMuted
							}))
						})
						if compact {
							button.Style(s.Basis(0), s.Grow(1), s.MinHeight(44), s.Padding(4))
						}
					}
				})
			}
		})
	})
}

func (a *App) projectSidebar(e *projectEditor, side bool) {
	summary := ui.Column().Style(panel, s.Gap(12), s.Padding(16), s.Background(a.shellSurface), s.MinWidth(0))
	if side {
		summary.Style(s.Width(s.Percent(30)), s.MaxWidth(320), s.NoShrink(true))
	}
	summary.Children(func() {
		if side {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(0, 4)).Children(func() {
				ui.Icon(actionIcon("check")).Style(s.Width(16), s.Height(16), s.NoShrink(true))
				ui.Text(func() string { return a.t("发布就绪清单", "Release checklist") }).Style(section, s.FontSize(16), s.SingleLine(true), s.MinWidth(0))
			})
		}
		checkRow := func(ready bool, titleText, detailText string, onClick func()) {
			ui.ButtonBase().Label(titleText + " " + detailText).
				Style(ghostStyle, s.Width(s.Fill), s.Height(0), s.MinHeight(44), s.Padding(8, 8), s.Justify(s.Start), s.Align(s.Center), s.Gap(10), s.MinWidth(0)).
				OnClick(func() {
					a.projectSummaryVisible.Set(false)
					onClick()
				}).
				Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
						if ready {
							return s.Palette.Success
						}
						return s.Palette.Warning
					}))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(titleText).Style(s.FontWeight(s.Medium), s.FontSize(13), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
						ui.Text(detailText).Style(muted, s.FontSize(12), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
					})
				})
		}
		ui.Dynamic(func() {
			dirReady := e.record.Directory != ""
			dirDetail := a.t("待选择代码目录", "Select code folder")
			if dirReady {
				dirDetail = a.t("已关联 · ", "Linked · ") + e.configFilePath()
			}
			checkRow(dirReady, a.t("项目目录", "Project folder"), dirDetail, func() { e.tab.Set("general") })

			buildCount := len(e.builds.Get()) + len(e.components.Get())
			buildReady := buildCount > 0
			buildDetail := a.t("待配置构建内容", "Configure build items")
			if buildReady {
				switch e.releaseMode.Get() {
				case "direct":
					buildDetail = fmt.Sprintf(a.t("直接编译 · %d 个组件", "Direct · %d components"), len(e.components.Get()))
				case "mixed":
					buildDetail = fmt.Sprintf(a.t("混合发布 · %d 项", "Mixed · %d items"), buildCount)
				default:
					buildDetail = fmt.Sprintf(a.t("Docker · %d 个服务", "Docker · %d services"), len(e.builds.Get()))
				}
			}
			checkRow(buildReady, a.t("构建配置", "Build configuration"), buildDetail, func() { e.tab.Set("build") })

			ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
			enabled := e.projectEnabledGroups()
			if len(enabled) == 0 {
				checkRow(false, a.t("主机分组", "Host groups"), a.t("待选择部署分组", "Select host groups"), func() {
					e.tab.Set("general")
					a.projects.groupPicker.Set(true)
				})
				return
			}
			limit := min(len(enabled), 6)
			for _, g := range enabled[:limit] {
				group := g
				tCount := a.groupHostCount(e, group)
				vCount := e.envVarCount(group)
				detail := a.t("该组暂无主机", "No hosts in group")
				if tCount > 0 {
					detail = fmt.Sprintf(a.t("%d 台主机 · %d 个变量", "%d hosts · %d vars"), tCount, vCount)
				}
				checkRow(tCount > 0, a.hostGroupDisplay(group), detail, func() {
					a.openProjectEnvDialog(e, group)
				})
			}
			if len(enabled) > limit {
				ui.Text(fmt.Sprintf(a.t("还有 %d 个分组", "+%d more groups"), len(enabled)-limit)).Style(muted, s.FontSize(12), s.Padding(0, 8))
			}
		})
	})
}

func (a *App) projectSaveAllControls(editor *projectEditor, blockLeaving func() bool) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if !a.wide.Get() {
			return s.Of(s.Direction(s.Vertical), s.Align(s.Stretch))
		}
		return s.Of(s.Direction(s.Horizontal), s.Align(s.Center))
	}), s.Padding(12, 0), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Show(editor.dirty, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.Palette.Warning))
					ui.Text(func() string { return a.t("有未保存的修改", "Unsaved changes") }).Style(s.FontWeight(s.Semibold))
				})
			})
			ui.Text(func() string {
				if editor.record.ID == 0 {
					return a.t("首次保存创建配置，并自动关联所选分组主机。", "First save creates config and binds hosts in selected groups.")
				}
				return a.t("「全部保存」写入项目配置。环境变量需单独保存。", "Save all writes project settings. Save variables separately.")
			}).Style(muted, s.FontSize(12))
		})
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.End), s.NoShrink(true)).Children(func() {
			if editor.tab.Get() == "general" && editor.record.ID != 0 {
				a.namedAction(ui.ButtonBase().Style(ghostStyle), "refresh", func() string { return a.t("重新读取", "Reload") }).
					Disabled(blockLeaving).OnClick(func() { a.openProject(editor.record) })
			}
			a.actionButton(ui.Button(""), "saveAll", func() string { return a.t("全部保存", "Save all") }, func() string { return a.t("正在保存项目", "Saving project") }, a.projects.busy, func() { a.saveAllProject(editor) }).
				Disabled(func() bool {
					if editor.record.ID == 0 {
						return a.projectChangesBlocked() || editor.record.Directory == ""
					}
					return a.projectChangesBlocked() || !editor.yamlDirty()
				})
			switch editor.tab.Get() {
			case "build":
				a.projectBuildActionsBar(editor)
			case "general":
				a.projectGeneralActions(editor)
			}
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

func (e *projectEditor) configFilePath() string {
	if e.configFile != nil {
		if normalized, err := projectconfig.NormalizeConfigFile(e.configFile.Get()); err == nil {
			return normalized
		}
		return strings.TrimSpace(e.configFile.Get())
	}
	return e.record.ManifestFile()
}

func (e *projectEditor) currentEnvGroup() string {
	if e.envGroup != nil {
		return normalizedHostGroup(e.envGroup.Get())
	}
	return normalizedHostGroup(e.record.HostGroup)
}

func (e *projectEditor) currentEnvGroupPeek() string {
	if e.envGroup != nil {
		return normalizedHostGroup(e.envGroup.Peek())
	}
	return normalizedHostGroup(e.record.HostGroup)
}

func (e *projectEditor) activeEnvRecord() localstate.Project {
	group := e.currentEnvGroup()
	if e.envRecords != nil {
		if rec, ok := e.envRecords.Get()[group]; ok {
			return rec
		}
	}
	if group == normalizedHostGroup(e.record.HostGroup) {
		return e.record
	}
	return localstate.Project{Directory: e.record.Directory, HostGroup: group}
}

func (e *projectEditor) activeEnvRecordPeek() localstate.Project {
	group := e.currentEnvGroupPeek()
	if e.envRecords != nil {
		if rec, ok := e.envRecords.Peek()[group]; ok {
			return rec
		}
	}
	if group == normalizedHostGroup(e.record.HostGroup) {
		return e.record
	}
	return localstate.Project{Directory: e.record.Directory, HostGroup: group}
}

func (e *projectEditor) envTargetCount(group string) int {
	g := normalizedHostGroup(group)
	if g == e.currentEnvGroup() {
		if e.targets != nil {
			return len(e.targets.Get())
		}
		return 0
	}
	if e.envTargetMap != nil {
		return len(e.envTargetMap.Get()[g])
	}
	return 0
}

func (e *projectEditor) projectEnabledGroups() []string {
	if e.enabledGroups != nil {
		return e.enabledGroups.Get()
	}
	if g := e.currentEnvGroup(); g != "" {
		return []string{g}
	}
	return nil
}

func (e *projectEditor) envVarCount(group string) int {
	g := normalizedHostGroup(group)
	if g == e.currentEnvGroup() {
		if e.environment.records != nil {
			return len(e.environment.records.Get())
		}
		return 0
	}
	if e.envVarCountMap != nil {
		return e.envVarCountMap.Get()[g]
	}
	return 0
}

func (e *projectEditor) totalSavedTargets() int {
	cur := e.currentEnvGroup()
	total := 0
	if e.targets != nil {
		total += len(e.targets.Get())
	}
	if e.envTargetMap != nil {
		for g, ids := range e.envTargetMap.Get() {
			if normalizedHostGroup(g) != cur {
				total += len(ids)
			}
		}
	}
	return total
}

func (e *projectEditor) ownsProjectID(id int64) bool {
	if id == 0 {
		return false
	}
	if e.record.ID == id {
		return true
	}
	if e.envRecords != nil {
		for _, rec := range e.envRecords.Get() {
			if rec.ID == id {
				return true
			}
		}
	}
	return false
}

func (e *projectEditor) envDirty() bool {
	targetsDirty := e.targets != nil && e.targetDraft != nil && !slices.Equal(e.targets.Get(), e.targetDraft.Get())
	return targetsDirty || e.environment.dirty()
}

func (e *projectEditor) dirtyForProject(id int64) bool {
	if e.ownsProjectID(id) && e.yamlDirty() {
		return true
	}
	active := e.activeEnvRecord()
	if active.ID == id && e.envDirty() {
		return true
	}
	if active.ID == 0 && e.record.ID == id && e.envDirty() {
		return true
	}
	return false
}

func (e *projectEditor) bestReleaseProject() localstate.Project {
	curGroup := e.currentEnvGroupPeek()
	active := e.activeEnvRecordPeek()
	if active.ID != 0 && normalizedHostGroup(active.HostGroup) != "" {
		if e.targets != nil && len(e.targets.Peek()) > 0 {
			return active
		}
		if e.envTargetMap != nil && len(e.envTargetMap.Peek()[curGroup]) > 0 {
			return active
		}
	}
	if e.envRecords != nil && e.envTargetMap != nil {
		records := e.envRecords.Peek()
		targetMap := e.envTargetMap.Peek()
		var candidates []localstate.Project
		for g, rec := range records {
			ng := normalizedHostGroup(g)
			if rec.ID != 0 && ng != "" && len(targetMap[ng]) > 0 {
				candidates = append(candidates, rec)
			}
		}
		if len(candidates) > 0 {
			slices.SortFunc(candidates, func(a, b localstate.Project) int {
				if a.ID < b.ID {
					return -1
				}
				if a.ID > b.ID {
					return 1
				}
				return 0
			})
			return candidates[0]
		}
		for g, rec := range records {
			if rec.ID != 0 && normalizedHostGroup(g) != "" {
				return rec
			}
		}
	}
	return e.record
}

func (a *App) upsertProjectEntry(record localstate.Project, name string, valid bool) {
	if record.ID == 0 {
		return
	}
	entry := projectSummary{Project: record, name: name, valid: valid, checkedAt: time.Now()}
	entries := slices.Clone(a.projects.entries.Get())
	index := slices.IndexFunc(entries, func(old projectSummary) bool { return old.ID == entry.ID })
	if index < 0 {
		entries = append(entries, entry)
	} else {
		entries[index] = entry
	}
	a.projects.entries.Set(entries)
}

func (a *App) syncRootConfigFiles(ctx context.Context, store *localstate.Store, envRecords map[string]localstate.Project, primaryID int64, configFile string) (map[string]localstate.Project, error) {
	updated := maps.Clone(envRecords)
	if updated == nil {
		updated = make(map[string]localstate.Project)
	}
	if strings.HasPrefix(configFile, projectconfig.EnvDir+"/") {
		if primaryID != 0 {
			if err := store.SetProjectConfigFile(ctx, primaryID, configFile); err != nil {
				return nil, err
			}
			for g, rec := range updated {
				if rec.ID == primaryID {
					rec.ConfigFile = configFile
					updated[g] = rec
				}
			}
		}
		return updated, nil
	}
	seen := make(map[int64]bool)
	for g, rec := range updated {
		if rec.ID == 0 || strings.HasPrefix(rec.ManifestFile(), projectconfig.EnvDir+"/") {
			continue
		}
		if err := store.SetProjectConfigFile(ctx, rec.ID, configFile); err != nil {
			return nil, err
		}
		rec.ConfigFile = configFile
		updated[g] = rec
		seen[rec.ID] = true
	}
	if primaryID != 0 && !seen[primaryID] {
		if err := store.SetProjectConfigFile(ctx, primaryID, configFile); err != nil {
			return nil, err
		}
	}
	return updated, nil
}

func (a *App) applySyncedConfigEntries(updated map[string]localstate.Project) {
	if len(updated) == 0 {
		return
	}
	byID := make(map[int64]string, len(updated))
	for _, rec := range updated {
		if rec.ID != 0 {
			byID[rec.ID] = rec.ConfigFile
		}
	}
	entries := slices.Clone(a.projects.entries.Get())
	changed := false
	for i := range entries {
		if cfg, ok := byID[entries[i].ID]; ok && entries[i].ConfigFile != cfg {
			entries[i].ConfigFile = cfg
			changed = true
		}
	}
	if changed {
		a.projects.entries.Set(entries)
	}
}

func projectConfigDisplay(p localstate.Project, sharedDir bool) string {
	if p.ManifestFile() != projectconfig.Filename || sharedDir {
		return p.ManifestFile()
	}
	return ""
}

func (a *App) projectGeneral(editor *projectEditor) {
	ui.Column().Style(s.Gap(24), s.MinWidth(0)).Children(func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Text(func() string { return a.t("项目设置", "Project settings") }).Style(section)
			ui.Text(func() string {
				return a.t("配置文件名由「构建配置」中的发布方式自动决定，无需手动填写。", "Config filename is set automatically by the selected release mode.")
			}).Style(muted)
		})
		ui.Column().Style(s.Gap(8)).Children(func() {
			label := func() string { return a.t("项目名", "Project name") }
			ui.Text(label).Style(s.FontWeight(s.Medium))
			ui.TextInput(editor.name).Style(a.projectFieldStyle()).Label(label).
				Disabled(a.projectChangesBlocked).Style(s.Width(s.Fill), s.MaxWidth(360))
		})
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Text(func() string { return a.t("本地代码目录", "Local code directory") }).Style(s.FontWeight(s.Medium))
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8), s.MinHeight(36), s.Padding(8, 12), s.Background(a.shellSurface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), muted).Children(func() {
					ui.Icon(actionIcon("folder")).Style(s.Width(16), s.Height(16), s.NoShrink(true))
					ui.Text(editor.record.Directory).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
					if editor.record.ID != 0 {
						ui.Icon(actionIcon("lock")).Style(s.Width(16), s.Height(16), s.NoShrink(true))
					}
				})
				if editor.record.ID == 0 {
					a.secondaryIcon("folder", "选择目录", "Select folder").Disabled(a.projectChangesBlocked).OnClick(func() { a.pickProjectDirectory(editor) })
				}
			})
		})
		ui.Column().Style(s.Gap(12), s.MinWidth(0)).Children(func() {
			groupQuery := ui.NewSignal("")
			ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(func() string { return a.t("部署主机分组", "Host groups") }).Style(s.FontWeight(s.Medium))
					ui.Text(func() string {
						return a.t("勾选本项目会发布到的主机分组。选中分组后自动包含该组全部主机，点击「编辑」维护环境变量。", "Select the host groups this project deploys to. All hosts in each group are included automatically; click Edit to manage variables.")
					}).Style(muted, s.FontSize(12))
				})
				ui.Show(func() bool { return len(editor.projectEnabledGroups()) > 0 }, func() {
					a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加主机分组", "Add host groups") }).
						Disabled(a.projectChangesBlocked).
						OnClick(func() { a.projects.groupPicker.Set(true) })
				})
			})
			ui.Dynamic(func() {
				enabled := editor.projectEnabledGroups()
				if len(enabled) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
						ui.Text(a.t("还没有为本项目选择主机分组。", "No host groups selected for this project yet.")).Style(s.FontWeight(s.Medium))
						ui.Text(a.t("从已有主机分组中挑选本项目要使用的分组，之后点击「编辑」维护该分组的环境变量。", "Pick the host groups this project uses, then click Edit to manage variables for each group.")).Style(muted, s.FontSize(12))
						a.namedAction(ui.Button(""), "server", func() string { return a.t("选择主机分组", "Choose host groups") }).
							Style(s.AlignSelf(s.Start)).
							Disabled(a.projectChangesBlocked).
							OnClick(func() { a.projects.groupPicker.Set(true) })
					})
					return
				}
				renderList := func() {
					ui.Dynamic(func() {
						q := strings.ToLower(strings.TrimSpace(groupQuery.Get()))
						ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
							matched := 0
							for _, g := range enabled {
								group := g
								display := a.hostGroupDisplay(group)
								if q != "" && !strings.Contains(strings.ToLower(display), q) && !strings.Contains(strings.ToLower(group), q) {
									continue
								}
								matched++
								tCount := a.groupHostCount(editor, group)
								vCount := editor.envVarCount(group)
								detail := a.t("该组暂无主机", "No hosts in group")
								if tCount > 0 || vCount > 0 {
									detail = fmt.Sprintf(a.t("%d 台主机 · %d 个环境变量", "%d hosts · %d variables"), tCount, vCount)
								}
								ui.Row().Style(panel, s.Padding(12, 16), s.Align(s.Center), s.Gap(12), s.MinWidth(0)).Children(func() {
									ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
										if tCount > 0 {
											return s.Palette.Success
										}
										return s.Palette.Warning
									}))
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
										ui.Text(display).Style(s.FontWeight(s.Semibold), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
										ui.Text(detail).Style(muted, s.FontSize(12), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
									})
									ui.Row().Style(s.Gap(6), s.NoShrink(true), s.Align(s.Center)).Children(func() {
										ui.ButtonBase().Label(a.t("编辑", "Edit")+" "+display).
											Style(ghostStyle, s.Padding(0, 10)).
											Disabled(a.projectChangesBlocked).
											OnClick(func() {
												a.openProjectEnvDialog(editor, group)
											}).
											Children(func() { ui.Text(a.t("编辑", "Edit")) })
										if vCount == 0 {
											projectRowButton(projectRemove, func() string { return a.t("移出项目", "Remove from project") }).
												Disabled(a.projectChangesBlocked).
												OnClick(func() { a.removeEnabledGroup(editor, group) })
										}
									})
								})
							}
							if matched == 0 {
								ui.Text(a.t("没有匹配的主机分组", "No matching host groups")).Style(muted, s.FontSize(12))
							}
						})
					})
				}
				if len(enabled) > 6 {
					a.inventorySearch(groupQuery, func() string { return a.t("筛选已选分组", "Filter selected groups") })
					ui.ScrollView().Style(s.MaxHeight(280), s.Width(s.Fill)).Children(renderList)
					return
				}
				renderList()
			})
		})
	})
}

func (a *App) projectSaveButton(editor *projectEditor, save func()) {
	a.actionButton(ui.PrimaryButton(""), "save", func() string { return a.t("保存", "Save") }, func() string { return a.t("正在保存项目", "Saving project") }, a.projects.busy, save).
		Disabled(func() bool { return a.projectChangesBlocked() || editor.record.Directory == "" })
}

func (a *App) projectGeneralActions(editor *projectEditor) {
	changed := func() bool {
		return editor.name.Get() != editor.manifest.Name
	}
	unchanged := func() bool { return a.projectChangesBlocked() || !changed() }
	ui.Show(changed, func() {
		a.secondaryIcon("undo", "放弃修改", "Discard changes").
			Disabled(unchanged).OnClick(func() {
			editor.name.Set(editor.manifest.Name)
		})
	})
	a.projectSaveButton(editor, func() { a.saveProjectName(editor) })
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

func (a *App) projectFeedback() {
	ui.Dynamic(func() {
		if a.projectListFailed() {
			a.notice("无法读取项目列表，请重新打开客户端。", "Could not load projects. Restart the app to retry.")
			return
		}
		if a.feedback.Get() != nil {
			return
		}
		message := a.projects.message.Get()
		if message == projectNoMessage {
			if editor := a.projects.editor.Get(); editor != nil && a.projects.envDialog.Get() != "" && editor.environment.message.Get() != "" {
				feedback := editor.environment.message
				a.operationResult(feedback.Get, "danger", func() { feedback.Set("") })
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
			case projectMixedHostGroups:
				return a.t("同一项目环境只能绑定同一分组的主机，请移除其他分组主机后再保存。", "A project environment can only bind hosts from the same group. Remove hosts from other groups before saving.")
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
				return a.t("找不到项目配置文件或项目目录。项目已移动时，请右键项目选择「重新关联目录与配置」。", "Could not find the project config file or folder. If it moved, right-click the project and choose Relink folder & config.")
			case projectConfigError:
				return a.t(a.projects.detail.Get(), "Could not read or save the project. Check the YAML, Dockerfile, and Compose paths and configuration.")
			default:
				return a.t("无法读取或保存本机项目索引，请重试。", "Could not read or save the local project index. Try again.")
			}
		}, resultTone(message.success()), func() { a.projects.message.Set(projectNoMessage) })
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
	store := a.store
	var draftConfigFile string
	if draft != nil {
		draftConfigFile = draft.configFilePath()
	}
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
		if draft != nil {
			configFile, err := projectconfig.NormalizeConfigFile(draftConfigFile)
			if err != nil {
				a.finishProjectError(err)
				return
			}
			manifest, baseline, err := projectconfig.LoadFile(directory, configFile)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					if _, statErr := os.Lstat(filepath.Join(directory, filepath.FromSlash(configFile))); errors.Is(statErr, fs.ErrNotExist) {
						a.selectUnconfiguredDirectory(draft, directory, configFile)
						return
					}
				}
				a.finishProjectError(err)
				return
			}
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			defer cancel()
			record, err := store.ImportProjectFile(ctx, directory, configFile)
			if err != nil {
				a.finishProject(nil, projectDatabaseError, "")
				return
			}
			a.loadProjectEditor(store, record, manifest, baseline, draft)
			return
		}
		configs, err := projectconfig.DiscoverConfigFiles(directory)
		if err != nil {
			a.finishProjectError(err)
			return
		}
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		existing, listErr := store.Projects(ctx)
		cancel()
		if listErr != nil {
			a.finishProject(nil, projectDatabaseError, "")
			return
		}
		imported := importedConfigMap(existing, directory, previous)
		if previous == nil && len(configs) == 1 && (strings.EqualFold(configs[0].Path, projectconfig.DockerFilename) || strings.EqualFold(configs[0].Path, projectconfig.Filename)) && !imported[strings.ToLower(configs[0].Path)] {
			manifest, baseline, loadErr := projectconfig.LoadFile(directory, configs[0].Path)
			if loadErr != nil {
				a.finishProjectError(loadErr)
				return
			}
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			defer cancel()
			record, err := store.ImportProjectFile(ctx, directory, configs[0].Path)
			if err != nil {
				a.finishProject(nil, projectDatabaseError, "")
				return
			}
			a.loadProjectEditor(store, record, manifest, baseline, nil)
			return
		}
		if previous != nil && len(configs) == 1 && strings.EqualFold(configs[0].Path, previous.ManifestFile()) && !imported[strings.ToLower(configs[0].Path)] {
			a.relinkProjectToFile(store, *previous, directory, configs[0].Path)
			return
		}
		selected := ""
		if previous != nil {
			for _, cfg := range configs {
				if strings.EqualFold(cfg.Path, previous.ManifestFile()) && !imported[strings.ToLower(cfg.Path)] {
					selected = cfg.Path
					break
				}
			}
		}
		if selected == "" {
			for _, cfg := range configs {
				if !imported[strings.ToLower(cfg.Path)] {
					selected = cfg.Path
					break
				}
			}
		}
		initialIssue := ""
		if len(configs) == 0 {
			if _, statErr := os.Lstat(filepath.Join(directory, projectconfig.Filename)); statErr == nil {
				if _, _, loadErr := projectconfig.LoadFile(directory, projectconfig.Filename); loadErr != nil {
					initialIssue = a.t("devingpanel.yaml 无法读取：", "Could not read devingpanel.yaml: ") + loadErr.Error()
				}
			}
		}
		mygo.RunOnMain(func() {
			a.projects.configPicker.Set(&projectConfigPicker{
				directory: directory,
				previous:  previous,
				configs:   configs,
				imported:  imported,
				selected:  ui.NewSignal(selected),
				issue:     ui.NewSignal(initialIssue),
			})
			a.projects.operation.Set("")
			a.projects.busy.Set(false)
		})
	}()
}

func (a *App) relinkProjectToFile(store *localstate.Store, previous localstate.Project, directory, configFile string) {
	manifest, baseline, err := projectconfig.LoadFile(directory, configFile)
	if err != nil {
		a.finishProjectError(err)
		return
	}
	confirmation := mygo.MessageOptions{
		Parent:  a.window,
		Title:   a.t("重新关联项目目录与配置？", "Relink project folder and config?"),
		Message: manifest.Name + "\n" + previous.Directory + " · " + previous.ManifestFile() + "\n→ " + directory + " · " + configFile,
		Detail:  a.t("保留主机绑定、环境变量和发布历史。请确认新目录中的项目可信。", "Keeps host bindings, variables and release history. Verify that you trust the new project."),
		Buttons: []string{a.t("取消", "Cancel"), a.t("确认关联", "Relink")},
	}
	reply, confirmErr := a.confirmAction(confirmation, "folder")
	if confirmErr != nil || reply.Button != 1 {
		a.finishProject(nil, projectNoMessage, "")
		return
	}
	if _, current, loadErr := projectconfig.LoadFile(directory, configFile); loadErr != nil || !slices.Equal(current, baseline) {
		a.finishProject(nil, projectChanged, "")
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
	defer cancel()
	record, err := store.RelocateProjectFile(ctx, previous, directory, configFile)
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
	a.loadProjectEditor(store, record, manifest, baseline, nil)
}

func (a *App) openProject(record localstate.Project) {
	if a.projects.busy.Get() {
		return
	}
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	store := a.store
	go func() {
		manifest, baseline, err := projectconfig.LoadFile(record.Directory, record.ManifestFile())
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
	configFile := editor.configFilePath()
	store := a.store
	envRecordsSnap := maps.Clone(editor.envRecords.Peek())
	go func() {
		source, err := projectconfig.SaveFile(editor.record.Directory, configFile, editor.baseline, manifest)
		if err != nil {
			a.finishProjectError(err)
			return
		}
		var synced map[string]localstate.Project
		if store != nil && editor.record.ID != 0 {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			synced, err = a.syncRootConfigFiles(ctx, store, envRecordsSnap, editor.record.ID, configFile)
			cancel()
			if err != nil {
				a.finishProject(nil, projectIndexAfterYAML, "")
				return
			}
		}
		mygo.RunOnMain(func() {
			saved := *editor
			saved.record.ConfigFile = configFile
			saved.configFile.Set(configFile)
			saved.manifest, saved.baseline = manifest, source
			saved.initialMode = deriveReleaseMode(manifest.Components, manifest.Builds)
			if synced != nil {
				saved.envRecords.Set(synced)
				a.applySyncedConfigEntries(synced)
			}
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
	allProjects, err := store.Projects(ctx)
	if err != nil {
		a.finishProject(nil, projectDatabaseError, "")
		return
	}
	dirKey := strings.ToLower(filepath.Clean(record.Directory))
	envRecords := make(map[string]localstate.Project)
	envTargetMap := make(map[string][]int64)
	envVarCountMap := make(map[string]int)
	for _, p := range allProjects {
		if strings.ToLower(filepath.Clean(p.Directory)) != dirKey {
			continue
		}
		g := normalizedHostGroup(p.HostGroup)
		envRecords[g] = p
		tids, err := store.ProjectTargets(ctx, p.ID)
		if err != nil {
			a.finishProject(nil, projectDatabaseError, "")
			return
		}
		envTargetMap[g] = tids
		pVars, err := store.ProjectEnvironment(ctx, p.ID)
		if err != nil {
			a.finishProject(nil, projectDatabaseError, "")
			return
		}
		envVarCountMap[g] = len(pVars)
	}
	curGroup := normalizedHostGroup(record.HostGroup)
	if _, ok := envRecords[curGroup]; !ok && record.ID != 0 {
		envRecords[curGroup] = record
		envTargetMap[curGroup] = ids
		envVarCountMap[curGroup] = len(variables)
	}
	var enabled []string
	for g := range envRecords {
		if g != "" {
			enabled = append(enabled, g)
		}
	}
	slices.Sort(enabled)
	initialGroup := curGroup
	initialTargets := ids
	initialVars := variables
	if curGroup == "" && len(enabled) > 0 {
		initialGroup = enabled[0]
		initialTargets = envTargetMap[initialGroup]
		if rec, ok := envRecords[initialGroup]; ok && rec.ID != 0 {
			vars, err := store.ProjectEnvironment(ctx, rec.ID)
			if err != nil {
				a.finishProject(nil, projectDatabaseError, "")
				return
			}
			initialVars = vars
		}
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
		editor.envRecords.Set(envRecords)
		editor.envTargetMap.Set(envTargetMap)
		editor.envVarCountMap.Set(envVarCountMap)
		editor.enabledGroups.Set(enabled)
		editor.envGroup.Set(initialGroup)
		editor.targets.Set(slices.Clone(initialTargets))
		editor.targetDraft.Set(slices.Clone(initialTargets))
		editor.needsReview.Set(needsReview)
		editor.environment.records.Set(initialVars)
		if draft != nil {
			editor.adoptProjectDraft(draft)
		}
		a.finishProject(editor, projectNoMessage, "")
	})
}

func makeProjectEditor(record localstate.Project, manifest projectconfig.Manifest, baseline []byte, targets []int64) *projectEditor {
	mode := deriveReleaseMode(manifest.Components, manifest.Builds)
	group := normalizedHostGroup(record.HostGroup)
	records := make(map[string]localstate.Project)
	if record.ID != 0 {
		records[group] = record
	}
	targetMap := make(map[string][]int64)
	if len(targets) > 0 {
		targetMap[group] = slices.Clone(targets)
	}
	var enabled []string
	if group != "" {
		enabled = []string{group}
	}
	return &projectEditor{
		record: record, manifest: manifest, baseline: baseline,
		name:           ui.NewSignal(manifest.Name),
		configFile:     ui.NewSignal(record.ManifestFile()),
		releaseMode:    ui.NewSignal(mode),
		initialMode:    mode,
		tag:            ui.NewSignal(manifest.Tag),
		components:     ui.NewSignalFunc(componentInputs(manifest.Components), slices.Equal),
		dockerIndex:    ui.NewSignal(manifest.DockerIndex),
		dockerExpanded: ui.NewSignal(false),
		builds:         ui.NewSignalFunc(buildInputs(manifest.Builds), slices.Equal),
		compose:        ui.NewSignalFunc(composeInputs(manifest.Deploy.Compose.Files), slices.Equal),
		targets:        ui.NewSignalFunc(targets, slices.Equal),
		targetDraft:    ui.NewSignalFunc(slices.Clone(targets), slices.Equal),
		envGroup:       ui.NewSignal(group),
		envRecords:     ui.NewSignalFunc(records, nil),
		envTargetMap:   ui.NewSignalFunc(targetMap, nil),
		enabledGroups:  ui.NewSignalFunc(enabled, slices.Equal),
		envVarCountMap: ui.NewSignalFunc(map[string]int{}, nil),
		tab:            ui.NewSignal("general"),
		needsReview:    ui.NewSignal(false),
		environment:    newEnvironmentEditor(nil),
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
	mygo.RunOnMain(func() { a.applyProjectResult(editor, message, detail) })
}

func (a *App) applyProjectResult(editor *projectEditor, message projectMessage, detail string) {
	a.projects.detail.Set(detail)
	a.projects.message.Set(message)
	if editor != nil && editor.record.ID != 0 {
		a.resources.projectID = editor.record.ID
		a.upsertProjectEntry(editor.record, editor.manifest.Name, editor.baseline != nil)
	}
	if editor != nil {
		if editor != a.projects.editor.Peek() {
			a.projects.envDialog.Set("")
		}
		a.projects.editor.Set(editor)
	}
	a.projects.operation.Set("")
	a.projects.busy.Set(false)
	if a.projects.saveVariableAfterCreate {
		a.projects.saveVariableAfterCreate = false
		if message == projectSaved && editor != nil && editor.record.ID != 0 && editor.environment.dirty() {
			a.saveProjectEnvironment(editor, editor.environment.scope.Peek())
		}
	}
	next := a.projects.afterSave
	a.projects.afterSave = nil
	if next != nil && message == projectSaved && editor != nil && !editor.dirty() {
		next()
	}
}

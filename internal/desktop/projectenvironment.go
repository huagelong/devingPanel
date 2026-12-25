package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type environmentEditor struct {
	scope                                   *ui.Signal[int64]
	name, value, message                    *ui.Signal[string]
	expanded, sensitive, editing, showValue *ui.Signal[bool]
	records                                 *ui.Signal[[]localstate.EnvironmentVariable]
}

var environmentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validEnvironmentName(name string) bool {
	key := strings.ToUpper(name)
	if !environmentName.MatchString(name) || strings.HasPrefix(key, "DEVINGPANEL_IMAGE") ||
		strings.HasPrefix(key, "COMPOSE_") || strings.HasPrefix(key, "DOCKER_") || key == "DEVINGPANEL_DOLLAR" {
		return false
	}
	return !slices.Contains([]string{"PATH", "HOME", "SYSTEMROOT", "WINDIR", "PROGRAMFILES", "PROGRAMDATA", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME"}, key)
}

func newEnvironmentEditor(records []localstate.EnvironmentVariable) environmentEditor {
	return environmentEditor{
		scope: ui.NewSignal(int64(0)), name: ui.NewSignal(""), value: ui.NewSignal(""), message: ui.NewSignal(""),
		expanded: ui.NewSignal(false), sensitive: ui.NewSignal(true), editing: ui.NewSignal(false), showValue: ui.NewSignal(false),
		records: ui.NewSignalFunc(records, slices.Equal),
	}
}

func (form *environmentEditor) resetDraft() {
	form.expanded.Set(false)
	form.value.Set("")
	form.name.Set("")
	form.sensitive.Set(true)
	form.editing.Set(false)
	form.showValue.Set(false)
	form.message.Set("")
}

func accountAddress(host localstate.Host) string {
	if host.User == "" {
		return host.NetworkAddress()
	}
	return host.User + "@" + host.NetworkAddress()
}

func environmentHostLabel(host localstate.Host) string {
	return host.Name + " · " + accountAddress(host)
}

func (form *environmentEditor) original() (localstate.EnvironmentVariable, bool) {
	if form.editing.Get() {
		for _, record := range form.records.Get() {
			if record.HostID == form.scope.Get() && record.Name == form.name.Get() {
				return record, true
			}
		}
	}
	return localstate.EnvironmentVariable{}, false
}

func (form *environmentEditor) dirty() bool {
	if record, found := form.original(); found {
		return form.sensitive.Get() != (record.CredentialRef != "") || form.value.Get() != record.Value
	}
	return form.name.Get() != "" || form.value.Get() != ""
}

func (a *App) openProjectEnvDialog(editor *projectEditor, group string) {
	group = normalizedHostGroup(group)
	if editor == nil || group == "" || a.projectChangesBlocked() {
		return
	}
	a.switchEditorEnvGroup(editor, group, func() {
		editor.environment.message.Set("")
		a.projects.envDialog.Set(group)
	})
}

func (a *App) projectEnvDialog() {
	ui.DialogFor(a.projects.envDialog, func(group string, body ui.Element) {
		editor := a.projects.editor.Peek()
		if editor == nil {
			a.projects.envDialog.Set("")
			return
		}
		form := &editor.environment
		closeDialog := func() {
			if form.dirty() {
				a.showConfirmation(mygo.MessageOptions{
					Title:   a.t("关闭部署环境？", "Close deployment environment?"),
					Message: a.t("当前环境变量有未保存的修改，关闭将放弃这些修改。", "Unsaved environment variable changes will be discarded."),
					Buttons: []string{a.t("取消", "Cancel"), a.t("放弃并关闭", "Discard and close")},
				}, []string{"check"}, func(choice int) {
					if choice == 1 {
						form.resetDraft()
						a.projects.envDialog.Set("")
					}
				})
				return
			}
			form.resetDraft()
			a.projects.envDialog.Set("")
		}
		validate := func() {
			a.projects.message.Set(projectNoMessage)
			if !form.expanded.Get() {
				form.message.Set(a.t("请先添加或编辑一个变量。", "Add or edit a variable first."))
			} else if a.validVariableDraft(form, 0) {
				form.message.Set("")
				a.projects.message.Set(projectVariableValidated)
			}
		}
		ui.Shortcut(ui.Cmd, ui.KeyS, func() {
			if !a.projectChangesBlocked() && form.expanded.Get() {
				validate()
			}
		})
		a.renderDialog(body, dialogLayout{
			title:       func() string { return a.t("部署环境", "Deployment environment") + " · " + a.hostGroupDisplay(group) },
			cancelLabel: func() string { return a.t("关闭", "Close") },
			close:       closeDialog,
			busy:        a.projects.busy,
			summary: func() {
				ui.Column().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
							if a.groupHostCount(editor, group) > 0 {
								return s.Palette.Success
							}
							return s.Palette.Warning
						}))
						ui.Text(func() string {
							tCount := a.groupHostCount(editor, group)
							vCount := editor.envVarCount(group)
							if tCount == 0 {
								if vCount > 0 {
									return fmt.Sprintf(a.t("该组暂无主机 · %d 个环境变量", "No hosts in group · %d variables"), vCount)
								}
								return a.t("该组暂无主机", "No hosts in group")
							}
							return fmt.Sprintf(a.t("%d 台主机 · %d 个环境变量", "%d hosts · %d variables"), tCount, vCount)
						}).Style(s.FontWeight(s.Medium), s.FontSize(13), s.MinWidth(0))
					})
					ui.Text(func() string {
						return a.t("选中主机分组即自动包含该组全部主机。", "Selecting a host group automatically includes all its hosts.")
					}).Style(muted, s.FontSize(12))
					if editor.record.Directory == "" {
						ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
							ui.Text(func() string { return a.t("保存前请先选择代码目录。", "Select a folder before saving.") }).Style(muted, s.FontSize(12))
							a.toolIcon("folder", "选择目录", "Select folder").Disabled(a.projectChangesBlocked).OnClick(func() { a.pickProjectDirectory(editor) })
						})
					}
				})
			},
			content: func() {
				a.projectEnvironmentSection(editor)
			},
			actions: func() {
				ui.Show(form.expanded.Get, func() {
					a.namedAction(ui.Button(""), "verify", func() string { return a.t("校验变量", "Validate variable") }).
						Disabled(a.projectChangesBlocked).
						OnClick(validate)
				})
			},
		})
	})
}

func (a *App) projectEnvironmentForm(editor *projectEditor) {
	a.projectEnvironmentSection(editor)
}

func (a *App) projectEnvironmentSection(editor *projectEditor) {
	form := &editor.environment
	const hostID int64 = 0
	ui.Column().Style(s.Gap(12), s.MinWidth(0)).Children(func() {
		ui.Text(func() string { return a.t("环境变量", "Environment variables") }).Style(section)
		ui.Text(func() string {
			return a.t("当前主机分组共用的环境变量。发布时在目标主机的发布版本目录生成 .env，权限为 600。", "Variables shared by this host group. Deployment writes .env in the release directory with mode 600.")
		}).Style(muted)
		ui.Show(form.expanded.Get, func() {
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				ui.TextInput(form.name).Placeholder("KEY").Label(func() string { return a.t("变量名", "Variable name") }).
					Disabled(func() bool { return a.projectChangesBlocked() || form.editing.Get() }).Style(a.projectFieldStyle(), s.Grow(1), s.MinWidth(120))

				ui.TextInput(form.value).Password(func() bool { return !form.showValue.Get() }).Placeholder("VALUE").
					Label(func() string { return a.t("变量值", "Variable value") }).Style(a.projectFieldStyle()).Disabled(a.projectChangesBlocked).Style(s.Grow(1))
				a.toggleIcon(ui.Button(""), "eye", "eyeOff", form.showValue.Get, func() string {
					if form.showValue.Get() {
						return a.t("隐藏值", "Hide value")
					}
					return a.t("显示值", "Show value")
				}).OnClick(func() { form.showValue.Set(!form.showValue.Get()) })
			})
			ui.Checkbox(form.sensitive, a.t("敏感变量", "Sensitive variable")).Disabled(a.projectChangesBlocked)
			ui.Show(func() bool { return !form.sensitive.Get() }, func() {
				ui.Text(func() string {
					return a.t("普通值会保存到本机数据库。", "Ordinary values are saved in the local database.")
				}).Style(muted)
			})
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				a.namedAction(ui.PrimaryButton(""), "save", func() string {
					if editor.record.ID == 0 {
						return a.t("创建项目并保存变量", "Create project and save variable")
					}
					return a.t("保存变量", "Save variable")
				}).
					Disabled(func() bool {
						return a.projectChangesBlocked() || editor.record.Directory == ""
					}).
					OnClick(func() {
						if editor.record.ID == 0 {
							if !a.validVariableDraft(form, hostID) {
								return
							}
							a.projects.saveVariableAfterCreate = true
							a.saveProjectDraft(editor, false)
							if !a.projects.busy.Peek() {
								a.projects.saveVariableAfterCreate = false
							}
							return
						}
						a.saveProjectEnvironment(editor, hostID)
					})
				a.secondaryIcon("undo", "放弃修改", "Discard changes").
					Disabled(a.projectChangesBlocked).OnClick(form.resetDraft)
			})
		})
		ui.Show(func() bool { return !form.expanded.Get() }, func() {
			a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加变量", "Add variable") }).Style(s.AlignSelf(s.Start)).Disabled(a.projectChangesBlocked).OnClick(func() { form.message.Set(""); form.expanded.Set(true) })
		})
		ui.Dynamic(func() {
			for _, variable := range form.records.Get() {
				if variable.HostID != hostID {
					continue
				}
				row := variable
				kindLabel := a.t("普通", "Plain")
				if row.CredentialRef != "" {
					kindLabel = a.t("敏感", "Secret")
				}
				ui.Row().Style(panel, s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(row.Name).Style(s.FontWeight(s.Medium), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
						ui.Text(kindLabel).Style(muted, s.FontSize(12), s.NoShrink(true))
					})
					a.secondaryIcon("edit", "编辑", "Edit").Disabled(func() bool { return a.projectChangesBlocked() || form.dirty() }).OnClick(func() {
						form.showValue.Set(false)
						form.name.Set(row.Name)
						form.sensitive.Set(row.CredentialRef != "")
						form.value.Set(row.Value)
						form.expanded.Set(true)
						form.editing.Set(true)
						form.message.Set("")
					})
					a.secondaryIcon("delete", "删除", "Delete").Disabled(func() bool { return a.projectChangesBlocked() || form.dirty() }).OnClick(func() {
						groupLabel := a.hostGroupDisplay(editor.currentEnvGroup())
						a.showConfirmation(mygo.MessageOptions{
							Title:              a.t("删除环境变量？", "Delete variable?"),
							Message:            row.Name + "\n" + groupLabel,
							Detail:             a.t("删除后无法恢复原值。", "The original value cannot be recovered."),
							Buttons:            []string{a.t("取消", "Cancel"), a.t("确认删除", "Delete")},
							DestructiveButtons: []int{1},
						}, []string{"delete"}, func(choice int) {
							if choice == 1 && a.projects.editor.Peek() == editor {
								a.changeProjectEnvironment(editor, row, true)
							}
						})
					})
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text(func() string {
				return a.t("保留键 DEVINGPANEL_IMAGE_服务名 由发布流程自动填写。变量值不会写入项目 YAML 文件。", "DEVINGPANEL_IMAGE_<service> is filled automatically during release. Variable values are never written to project YAML.")
			}).Style(muted, s.FontSize(12))
		})
	})
}

func (a *App) validVariableDraft(form *environmentEditor, hostID int64) bool {
	a.projects.message.Set(projectNoMessage)
	name, value := strings.TrimSpace(form.name.Get()), form.value.Get()
	if original, found := form.original(); found && original.CredentialRef != "" && !form.sensitive.Get() && value == "" {
		form.message.Set(a.t("改为普通变量时，请重新输入要明文保存的值。", "Re-enter the value to store it as plain text."))
		return false
	}
	if !validEnvironmentName(name) || strings.ContainsAny(value, "\x00\r\n") {
		form.message.Set(a.t("请检查变量名和单行变量值。该变量名可能为发布保留。", "Check the variable name and single-line value. The name may be reserved."))
		return false
	}
	for _, record := range form.records.Get() {
		if strings.EqualFold(record.Name, name) && (record.Name != name || (record.HostID == hostID && !form.editing.Get())) {
			form.message.Set(a.t("变量名已存在。请沿用现有名称的大小写，或点击编辑修改当前范围的值。", "This name already exists. Match its capitalization or choose Edit to change the value in this scope."))
			return false
		}
	}
	return true
}

func (a *App) saveProjectEnvironment(editor *projectEditor, hostID int64) {
	form := &editor.environment
	if !a.validVariableDraft(form, hostID) {
		return
	}
	a.changeProjectEnvironment(editor, localstate.EnvironmentVariable{HostID: hostID, Name: strings.TrimSpace(form.name.Get()), Value: form.value.Get()}, false)
}

func (a *App) changeProjectEnvironment(editor *projectEditor, variable localstate.EnvironmentVariable, remove bool) {
	if a.projectChangesBlocked() {
		return
	}
	form := &editor.environment
	sensitive := form.sensitive.Get()
	records := slices.Clone(form.records.Get())
	index := slices.IndexFunc(records, func(record localstate.EnvironmentVariable) bool {
		return record.HostID == variable.HostID && record.Name == variable.Name
	})
	oldRef := ""
	if index >= 0 {
		oldRef = records[index].CredentialRef
	}
	store := a.store
	envGroup := editor.currentEnvGroupPeek()
	activeRec := editor.activeEnvRecordPeek()
	createdNew := activeRec.ID == 0
	envCode := a.hostGroupEnvCode(envGroup)
	fallbackCfg := editor.configFilePath()
	projectDir := editor.record.Directory
	projectSaved := editor.record.ID != 0
	failure := a.t("无法保存变量，请检查本机存储和凭据管理器。", "Could not save the variable. Check local storage and the credential manager.")
	success := projectVariableSaved
	if remove {
		success = projectVariableDeleted
		failure = a.t("无法删除变量，请检查本机存储后重试。", "Could not delete the variable. Check local storage and try again.")
	}
	form.message.Set("")
	a.projects.message.Set(projectNoMessage)
	a.projects.operation.Set(a.t("正在更新环境变量", "Updating environment variables"))
	a.projects.busy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		var err error
		if !remove && activeRec.ID == 0 && projectSaved {
			activeRec, err = store.ImportProjectEnv(ctx, projectDir, envGroup, resolveEnvConfigFile(projectDir, envCode, fallbackCfg))
		}
		if err == nil {
			if remove {
				err = store.DeleteEnvironmentVariable(ctx, activeRec.ID, variable)
			} else {
				if sensitive {
					variable.CredentialRef = oldRef
					if variable.Value != "" || oldRef == "" {
						variable.CredentialRef = "project-env-" + rand.Text()
						err = mygo.Secrets.Set(variable.CredentialRef, []byte(variable.Value))
					}
					variable.Value = ""
				}
				if err == nil {
					err = store.SaveEnvironmentVariable(ctx, activeRec.ID, variable)
				}
			}
		}
		if err != nil && !remove && variable.CredentialRef != oldRef && variable.CredentialRef != "" {
			_ = mygo.Secrets.Delete(variable.CredentialRef)
		}
		if err == nil {
			if oldRef != "" && (remove || oldRef != variable.CredentialRef) {
				_ = mygo.Secrets.Delete(oldRef)
			}
			switch {
			case remove:
				if index >= 0 {
					records = slices.Delete(records, index, index+1)
				}
			case index >= 0:
				records[index] = variable
			default:
				records = append(records, variable)
			}
		}
		mygo.RunOnMain(func() {
			a.projects.operation.Set("")
			a.projects.busy.Set(false)
			if err != nil {
				form.message.Set(failure)
				return
			}
			if createdNew && activeRec.ID != 0 {
				if editor.envRecords != nil {
					next := maps.Clone(editor.envRecords.Peek())
					if next == nil {
						next = make(map[string]localstate.Project)
					}
					next[envGroup] = activeRec
					editor.envRecords.Set(next)
				}
				a.upsertProjectEntry(activeRec, editor.manifest.Name, editor.baseline != nil)
			}
			form.records.Set(records)
			if editor.envVarCountMap != nil {
				nextCounts := maps.Clone(editor.envVarCountMap.Peek())
				if nextCounts == nil {
					nextCounts = make(map[string]int)
				}
				nextCounts[envGroup] = len(records)
				editor.envVarCountMap.Set(nextCounts)
			}
			if !remove || form.name.Get() == variable.Name {
				form.resetDraft()
			}
			a.projects.message.Set(success)
		})
	}()
}

func effectiveProjectEnvironment(ctx context.Context, store *localstate.Store, projectID, hostID int64) (map[string]string, error) {
	variables, err := store.ProjectEnvironment(ctx, projectID)
	if err != nil {
		return nil, err
	}
	selected := make(map[string]localstate.EnvironmentVariable)
	for _, variable := range variables {
		if variable.HostID == 0 || variable.HostID == hostID {
			selected[variable.Name] = variable
		}
	}
	values := make(map[string]string, len(selected))
	for key, variable := range selected {
		if !validEnvironmentName(key) {
			return nil, errors.New("invalid project environment variable")
		}
		value := variable.Value
		if variable.CredentialRef != "" {
			secret, err := mygo.Secrets.Get(variable.CredentialRef)
			if err != nil {
				return nil, errors.New("project environment credential cannot be read")
			}
			value = string(secret)
			clear(secret)
		}
		if strings.ContainsAny(value, "\x00\r\n") {
			return nil, errors.New("invalid project environment value")
		}
		values[key] = value
	}
	return values, nil
}

package desktop

import (
	"context"
	"crypto/rand"
	"errors"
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

func (a *App) projectEnvironmentForm(editor *projectEditor) {
	form := &editor.environment
	ui.Dynamic(func() {
		common := a.t("项目通用", "Project-wide")
		options := []string{common}
		scopes := map[string]int64{common: 0}
		hostID := form.scope.Get()
		selected := common
		bound := hostID == 0 || slices.Contains(editor.targets.Get(), hostID)
		assigned := make(map[int64]bool)
		for _, id := range editor.targets.Get() {
			assigned[id] = true
		}
		retained := make(map[int64]bool)
		for _, variable := range form.records.Get() {
			retained[variable.HostID] = true
		}
		var unbound []string
		for _, host := range a.hosts.entries.Get() {
			if assigned[host.ID] || host.ID == hostID || retained[host.ID] {
				label := environmentHostLabel(host)
				if !assigned[host.ID] {
					label = a.t("已解绑 · ", "Unbound · ") + label
					unbound = append(unbound, label)
				} else {
					options = append(options, label)
				}
				if host.ID == hostID {
					selected = label
				}
				scopes[label] = host.ID
			}
		}
		options = append(options, unbound...)
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(func() string { return a.t("环境变量", "Environment variables") }).Style(section)
			ui.Text(func() string {
				return a.t("主机专属值覆盖项目通用值。", "Host-specific values override project-wide values.")
			}).Style(muted)
			ui.Text(func() string { return a.t("配置范围", "Scope") })
			choice := ui.NewSignal(selected)
			hostDropdown(choice, options, len(options)-1).Style(a.projectFieldStyle()).Label(func() string { return a.t("配置范围", "Scope") }).
				Disabled(func() bool { return a.projectChangesBlocked() || form.dirty() }).OnChange(func() { form.resetDraft(); form.scope.Set(scopes[choice.Peek()]) })
			if !bound {
				ui.Text(a.t("已解绑。保留的变量将在重新绑定后生效。", "Unbound. Retained variables apply again after rebinding.")).Style(muted)
			}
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
							return a.projectChangesBlocked() || !bound || editor.record.Directory == ""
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
			ui.Show(func() bool { return bound && !form.expanded.Get() }, func() {
				a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加变量", "Add variable") }).Style(s.AlignSelf(s.Start)).Disabled(a.projectChangesBlocked).OnClick(func() { form.message.Set(""); form.expanded.Set(true) })
			})
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
				ui.Text(func() string {
					return a.t("发布流程会自动填写保留键 DEVINGPANEL_IMAGE_服务名。桌面端在目标主机的发布版本目录生成 .env，权限为 600，仅文件所有者可读写。", "Deployment sets DEVINGPANEL_IMAGE_<service> and writes .env in the release directory on each host with owner-only read and write permissions (600).")
				}).Style(muted, s.FontSize(12))
			})
		})
		ui.Dynamic(func() {
			for _, variable := range form.records.Get() {
				if variable.HostID != hostID {
					continue
				}
				ui.Row().Style(panel, s.Wrap(true), s.Gap(8)).Children(func() {
					ui.Text(variable.Name).Style(s.Grow(1))
					a.secondaryIcon("edit", "编辑", "Edit").Disabled(func() bool { return !bound || a.projectChangesBlocked() || form.dirty() }).OnClick(func() {
						form.showValue.Set(false)
						form.name.Set(variable.Name)
						form.sensitive.Set(variable.CredentialRef != "")
						form.value.Set(variable.Value)
						form.expanded.Set(true)
						form.editing.Set(true)
						form.message.Set("")
					})
					a.secondaryIcon("delete", "删除", "Delete").Disabled(func() bool { return a.projectChangesBlocked() || form.dirty() }).OnClick(func() {
						detail := a.t("删除后无法恢复原值。", "The original value cannot be recovered.")
						if variable.HostID != 0 && slices.ContainsFunc(form.records.Peek(), func(other localstate.EnvironmentVariable) bool {
							return other.HostID == 0 && other.Name == variable.Name
						}) {
							detail += a.t("下次发布时，这台主机将使用同名通用值。", " This host will use the project-wide value on the next release.")
						}
						a.showConfirmation(mygo.MessageOptions{Title: a.t("删除环境变量？", "Delete variable?"), Message: variable.Name + "\n" + selected,
							Detail: detail, Buttons: []string{a.t("取消", "Cancel"), a.t("确认删除", "Delete")}, DestructiveButtons: []int{1}}, []string{"delete"}, func(choice int) {
							if choice == 1 && a.projects.editor.Peek() == editor {
								a.changeProjectEnvironment(editor, variable, true)
							}
						})
					})
				})
			}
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
		if remove {
			err = store.DeleteEnvironmentVariable(ctx, editor.record.ID, variable)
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
				err = store.SaveEnvironmentVariable(ctx, editor.record.ID, variable)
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
			form.records.Set(records)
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

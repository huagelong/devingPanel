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
	scope, name, value, message             *ui.Signal[string]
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

func newEnvironmentEditor(common string, records []localstate.EnvironmentVariable) environmentEditor {
	return environmentEditor{
		scope: ui.NewSignal(common), name: ui.NewSignal(""), value: ui.NewSignal(""), message: ui.NewSignal(""),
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

func environmentHostLabel(host localstate.Host) string {
	return host.Name + " · " + host.User + "@" + host.NetworkAddress()
}

func (a *App) projectEnvironmentForm(editor *projectEditor) {
	form := &editor.environment
	previousScope := form.scope.Peek()
	ui.Effect(func() {
		scope := form.scope.Get()
		if previousScope != scope {
			previousScope = scope
			form.resetDraft()
		}
	})
	ui.Dynamic(func() {
		common := a.t("项目通用", "Project-wide")
		options := []string{common}
		scopes := map[string]int64{common: 0}
		for _, host := range a.hosts.entries.Get() {
			if slices.Contains(editor.targets.Get(), host.ID) {
				label := environmentHostLabel(host)
				options = append(options, label)
				scopes[label] = host.ID
			}
		}
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(func() string { return a.t("环境变量", "Environment variables") }).Style(section, s.FontSize(16))
			ui.Text(func() string {
				return a.t("主机专属值覆盖项目通用值。", "Host-specific values override project-wide values.")
			}).Style(muted)
			ui.Text(func() string { return a.t("配置范围", "Scope") })
			ui.Select(form.scope, options).Style(a.projectFieldStyle()).Label(func() string { return a.t("配置范围", "Scope") }).
				Disabled(func() bool { return a.projectChangesBlocked() || form.name.Get() != "" || form.value.Get() != "" })
			ui.Show(form.expanded.Get, func() {
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.TextInput(form.name).Placeholder("KEY").Label(func() string { return a.t("变量名", "Variable name") }).
						Disabled(func() bool { return a.projectChangesBlocked() || form.editing.Get() }).Style(s.Grow(1), s.MinWidth(120))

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
					a.iconAction(ui.PrimaryButton(""), "save", func() string {
						if editor.record.ID == 0 {
							return a.t("创建项目以保存变量", "Create project to save variables")
						}
						return a.t("保存变量", "Save variable")
					}).
						Disabled(func() bool {
							_, found := scopes[form.scope.Get()]
							return a.projectChangesBlocked() || !found || editor.record.Directory == ""
						}).
						OnClick(func() {
							if editor.record.ID == 0 {
								a.saveProjectDraft(editor, false)
								return
							}
							a.saveProjectEnvironment(editor, scopes[form.scope.Get()])
						})
					a.secondaryIcon("undo", "放弃修改", "Discard changes").
						Disabled(a.projectChangesBlocked).OnClick(form.resetDraft)
				})
			})
			ui.Show(func() bool { return !form.expanded.Get() }, func() {
				a.toolIcon("plus", "添加变量", "Add variable").Style(s.AlignSelf(s.Start)).Disabled(a.projectChangesBlocked).OnClick(func() { form.message.Set(""); form.expanded.Set(true) })
			})
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(440), s.Padding(12, 16), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
				ui.Text(func() string {
					return a.t("发布流程会自动填写保留键 DEVINGPANEL_IMAGE_服务名。桌面端在目标主机的发布版本目录生成 .env，权限为 600，仅文件所有者可读写。", "Deployment sets DEVINGPANEL_IMAGE_<service> and writes .env in the release directory on each host with owner-only read and write permissions (600).")
				}).Style(muted, s.FontSize(12))
			})
			ui.Show(func() bool { return form.message.Get() != "" }, func() { ui.Text(form.message).Style(muted) })
		})
		ui.Dynamic(func() {
			hostID, found := scopes[form.scope.Get()]
			if !found {
				return
			}
			for _, variable := range form.records.Get() {
				if variable.HostID != hostID {
					continue
				}
				ui.Row().Style(panel, s.Wrap(true), s.Gap(8)).Children(func() {
					ui.Text(variable.Name).Style(s.Grow(1))
					a.secondaryIcon("edit", "编辑", "Edit").Disabled(a.projectChangesBlocked).OnClick(func() {
						form.showValue.Set(false)
						form.name.Set(variable.Name)
						form.sensitive.Set(variable.CredentialRef != "")
						form.value.Set(variable.Value)
						form.expanded.Set(true)
						form.editing.Set(true)
						form.message.Set("")
					})
					a.secondaryIcon("delete", "删除", "Delete").Disabled(a.projectChangesBlocked).OnClick(func() {
						a.changeProjectEnvironment(editor, variable, true)
					})
				})
			}
		})
	})
}

func (a *App) saveProjectEnvironment(editor *projectEditor, hostID int64) {
	form := &editor.environment
	name, value := strings.TrimSpace(form.name.Get()), form.value.Get()
	if !validEnvironmentName(name) || strings.ContainsAny(value, "\x00\r\n") {
		form.message.Set(a.t("请检查变量名和单行变量值。该变量名可能为发布保留。", "Check the variable name and single-line value. The name may be reserved."))
		return
	}
	for _, record := range form.records.Get() {
		if strings.EqualFold(record.Name, name) && (record.Name != name || (record.HostID == hostID && !form.editing.Get())) {
			form.message.Set(a.t("变量名已存在。请沿用现有名称的大小写，或点击编辑修改当前范围的值。", "This name already exists. Match its capitalization or choose Edit to change the value in this scope."))
			return
		}
	}
	a.changeProjectEnvironment(editor, localstate.EnvironmentVariable{HostID: hostID, Name: name, Value: value}, false)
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
	success := a.t("变量已更新。", "Variables updated.")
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
			form.message.Set(success)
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

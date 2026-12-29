package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

const (
	releaseProjectStep = iota + 1
	releaseConfirmStep
	releaseResultStep
)

type releasePageState struct {
	componentPlan    *ui.Signal[*componentSelection]
	cancelPreflight  context.CancelFunc
	step             *ui.Signal[int]
	project          *ui.Signal[projectSummary]
	targets          *ui.Signal[[]localstate.Host]
	host             *ui.Signal[localstate.Host]
	batchHosts       *ui.Signal[[]localstate.Host]
	adjustingTargets *ui.Signal[bool]
	parallelism      *ui.Signal[string]
	review           *ui.Signal[*releaseReview]
	preflight        *ui.Signal[*preflightProgress]
	readingTargets   *ui.Signal[bool]
	starting         *ui.Signal[bool]
	message          *ui.Signal[string]
	busy             *ui.Signal[bool]
	history          *ui.Signal[bool]
	historyProject   *ui.Signal[int64]
	historyDetails   *ui.Signal[int64]
	openReleaseLog   *ui.Signal[int64]
	uploadProgress   *ui.Signal[map[int64]int]
	tasks            *ui.Signal[[]localstate.ReleaseTask]
	active           *ui.Signal[*localstate.ReleaseTask]
	verifying        *ui.Signal[int64]
	verifiedTask     *ui.Signal[int64]
	verifyFeedback   *ui.Signal[string]
	rollbackMessage  *ui.Signal[string]
	stoppingBatch    *ui.Signal[bool]
	batchWaiting     *ui.Signal[string]
	batchVerifying   *ui.Signal[string]
	batchRetry       *ui.Signal[chan localstate.ReleaseTask]
	batchRetrying    *ui.Signal[bool]
	batchClock       *ui.Signal[int64]
}

type releaseReview struct {
	mcpRequestID    string
	mcpCheck        func(context.Context) bool
	components      []projectconfig.Component
	skip            []string
	dockerIndex     int
	approveCommands *ui.Signal[bool]
	autoRollback    *ui.Signal[bool]
	reuseConfirmed  *ui.Signal[bool]
	freshTag        bool
	projectName     string
	tag             string
	commit          string
	host            localstate.Host
	check           releaseCheck
	source          []byte
	batch           []batchTarget
	parallelism     int
	mixed           bool
	boundIDs        []int64
	omittedHosts    []string
	registry        localstate.RegistrySettings
}

func newReleasePageState() releasePageState {
	return releasePageState{
		componentPlan:    ui.NewSignal[*componentSelection](nil),
		step:             ui.NewSignal(releaseProjectStep),
		project:          ui.NewSignal(projectSummary{}),
		targets:          ui.NewSignalFunc([]localstate.Host{}, slices.Equal),
		host:             ui.NewSignal(localstate.Host{}),
		batchHosts:       ui.NewSignalFunc([]localstate.Host{}, slices.Equal),
		adjustingTargets: ui.NewSignal(false),
		parallelism:      ui.NewSignal("1"),
		review:           ui.NewSignal[*releaseReview](nil),
		preflight:        ui.NewSignal[*preflightProgress](nil),
		readingTargets:   ui.NewSignal(false),
		starting:         ui.NewSignal(false),
		message:          ui.NewSignal(""),
		busy:             ui.NewSignal(false),
		history:          ui.NewSignal(false),
		historyProject:   ui.NewSignal(int64(0)),
		historyDetails:   ui.NewSignal(int64(0)),
		openReleaseLog:   ui.NewSignal(int64(0)),
		uploadProgress:   ui.NewSignalFunc(map[int64]int{}, nil),
		tasks:            ui.NewSignalFunc([]localstate.ReleaseTask{}, nil),
		active:           ui.NewSignal[*localstate.ReleaseTask](nil),
		verifying:        ui.NewSignal(int64(0)),
		verifiedTask:     ui.NewSignal(int64(0)),
		verifyFeedback:   ui.NewSignal(""),
		rollbackMessage:  ui.NewSignal(""),
		stoppingBatch:    ui.NewSignal(false),
		batchWaiting:     ui.NewSignal(""),
		batchVerifying:   ui.NewSignal(""),
		batchRetry:       ui.NewSignal[chan localstate.ReleaseTask](nil),
		batchRetrying:    ui.NewSignal(false),
		batchClock:       ui.NewSignal(int64(0)),
	}
}

func (a *App) releaseSelection(entries []projectSummary) projectSummary {
	selected := a.release.project.Get()
	for _, entry := range entries {
		if entry.ID == selected.ID {
			return entry
		}
	}
	if len(entries) > 0 {
		return entries[0]
	}
	return projectSummary{}
}

func (a *App) releaseSelectionLocked() bool {
	return a.releaseWorkInProgress() || a.releaseRunning() || a.release.batchWaiting.Get() != "" || a.release.batchVerifying.Get() != ""
}

func (a *App) chooseRelease(entry projectSummary) {
	if a.releaseSelectionLocked() {
		return
	}
	if a.release.project.Get().ID != entry.ID {
		a.release.review.Set(nil)
		a.release.targets.Set(nil)
		a.release.message.Set("")
		a.release.step.Set(releaseProjectStep)
		a.release.project.Set(entry)
	}
	a.release.history.Set(false)
	a.menuOpen.Set(false)
}

func (a *App) releasePage() {
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(projectContentWidth), s.AlignSelf(s.Center), s.Gap(20)).Children(func() {
		ui.Row().Style(s.Gap(16), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text(func() string { return a.t("发布", "Releases") }).Style(title, s.Grow(1))
			for i, label := range [][2]string{{"执行", "Execution"}, {"历史", "History"}} {
				history := i == 1
				text := func() string { return a.t(label[0], label[1]) }
				underlineTab(text, func() bool { return a.release.history.Get() == history }, func() {
					if history {
						a.release.historyDetails.Set(0)
						a.release.historyProject.Set(a.releaseSelection(a.projects.entries.Get()).ID)
					}
					a.release.history.Set(history)
				})
			}
		})
		ui.Show(a.release.history, func() {
			ui.DynamicOn(a.release.historyProject.Get, func(id int64) {
				if id == 0 {
					a.releaseHistory()
				} else {
					a.projectReleaseHistory(id)
				}
			})
		}, a.releaseExecution)
	})
}

func (a *App) releaseExecution() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
		ui.Show(func() bool {
			return !a.dockerReady() && a.release.step.Get() == releaseConfirmStep && a.release.review.Get() != nil && a.release.review.Get().check.phase == "docker"
		}, a.dockerSetup)
		ui.Show(func() bool { return a.containerBusy.Get() || a.maintenanceBusy.Get() }, func() {
			a.notice("其他操作尚未结束，请稍后发布。", "Wait for the current operation to finish before releasing.")
		})
		ui.DynamicOn(a.release.step.Get, func(step int) {
			switch step {
			case releaseProjectStep:
				a.releaseProjects()
			case releaseConfirmStep:
				a.releaseConfirmation()
			case releaseResultStep:
				a.releaseResult()
			}
		})
		ui.Show(func() bool { return a.release.step.Get() != releaseConfirmStep && a.release.message.Get() != "" }, func() {
			ui.Text(func() string { return a.releaseError(a.release.message.Get()) }).Style(s.TextColor(s.Palette.Danger))
		})
	})
}

func (a *App) releaseProjectHeading(name func() string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(name).Style(section, s.FontSize(20), s.Grow(1), s.MinWidth(0), s.BreakAll(true))
		ui.Show(func() bool { return a.release.preflight.Get() != nil }, func() {
			a.namedAction(ui.Button(""), "close", func() string { return a.t("取消预检", "Cancel checks") }).Disabled(func() bool { return a.release.message.Get() == "canceling" }).OnClick(func() {
				if stop := a.release.cancelPreflight; stop != nil {
					a.release.message.Set("canceling")
					stop()
				}
			})
		})
		ui.Show(func() bool {
			return a.release.preflight.Get() == nil && (a.resources.temporary.Get() || a.collapsed.Get())
		}, func() {
			a.namedAction(ui.ButtonBase().Style(ghostStyle), "folder", func() string { return a.t("切换项目", "Switch project") }).
				Disabled(a.releaseSelectionLocked).OnClick(a.showResources)
		})
	})
}

var releaseActionBar = s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(16, 0, 0, 0), s.MarginTop(8), s.Justify(s.End), s.Wrap(true), s.Gap(8))

func (a *App) releaseProjects() {
	ui.Dynamic(func() {
		if a.projectListFailed() {
			a.notice("无法读取项目列表，请重新打开客户端。", "Could not load projects. Restart the app to retry.")
			return
		}
		entries := a.projects.entries.Get()
		if len(entries) == 0 && a.dataStatus.Get() == "loading" {
			a.loadingRows("正在读取项目", "Loading projects", 2)
			return
		}
		if len(entries) == 0 {
			ui.Text(func() string { return a.t("还没有可发布的项目", "No projects to release yet") }).Style(section)
			a.namedAction(ui.Button(""), "folder", func() string { return a.t("查看项目", "View projects") }).
				Style(s.AlignSelf(s.Start)).OnClick(func() { a.navigate(projects) })
			return
		}
		project := func() projectSummary { return a.releaseSelection(entries) }
		a.releaseProjectHeading(func() string { return projectName(project()) })
		ui.DynamicOn(project, func(entry projectSummary) {
			var envs []projectSummary
			var namedEnvs []projectSummary
			targetDir := strings.ToLower(filepath.Clean(entry.Directory))
			for _, candidate := range entries {
				if strings.ToLower(filepath.Clean(candidate.Directory)) == targetDir {
					envs = append(envs, candidate)
					if normalizedHostGroup(candidate.HostGroup) != "" {
						namedEnvs = append(namedEnvs, candidate)
					}
				}
			}
			if len(namedEnvs) > 0 {
				envs = namedEnvs
				if normalizedHostGroup(entry.HostGroup) == "" {
					entry = namedEnvs[0]
				}
			}
			if len(envs) > 1 || entry.HostGroup != "" || len(a.hosts.groups.Get()) > 0 {
				envLabel := func(env projectSummary) string {
					label := a.hostGroupDisplay(env.HostGroup)
					if a.projectStatuses != nil {
						if status := a.projectStatuses.Get(); status != nil && status.err == nil {
							if row, ok := status.byID[env.ID]; ok {
								label += " · " + strconv.Itoa(row.targets) + a.t(" 台", "")
							}
						}
					}
					return label
				}
				ui.Column().Style(s.Gap(6)).Children(func() {
					if len(envs) > 8 {
						labels := make([]string, 0, len(envs))
						byLabel := make(map[string]projectSummary, len(envs))
						selectedLabel := ""
						for _, env := range envs {
							lbl := envLabel(env)
							labels = append(labels, lbl)
							byLabel[lbl] = env
							if env.ID == entry.ID {
								selectedLabel = lbl
							}
						}
						choice := ui.NewSignal(selectedLabel)
						ui.Column().Style(s.Gap(6)).Children(func() {
							ui.Text(a.t("主机分组", "Host group")).Style(muted, s.FontSize(12))
							hostDropdown(choice, labels, len(labels)-1).
								Label(func() string { return a.t("主机分组", "Host group") }).
								Style(a.projectFieldStyle(), s.Width(s.Fill), s.MaxWidth(360)).
								OnChange(func() {
									if target, ok := byLabel[choice.Peek()]; ok {
										a.chooseRelease(target)
									}
								})
						})
					} else {
						ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
							ui.Text(a.t("主机分组", "Host group")).Style(muted, s.FontSize(12))
							for _, env := range envs {
								current := env
								active := func() bool { return current.ID == entry.ID }
								label := envLabel(current)
								ui.ButtonBase().Label(label).
									Style(ghostStyle, s.Padding(6, 12), s.BorderWidth(1), s.Radius(6),
										s.Dynamic(func() s.Attr {
											if active() {
												return s.Of(s.BorderColor(a.linkColor()), s.Background(a.theme.Get().Background.Mix(a.linkColor(), .12)), s.TextColor(a.linkColor()))
											}
											return s.Of(s.BorderColor(s.Palette.Border), s.TextColor(s.Palette.Text))
										})).
									OnClick(func() { a.chooseRelease(current) }).
									Children(func() { ui.Text(label) })
							}
						})
					}
					if len(envs) == 1 && len(a.hosts.groups.Get()) > 0 {
						ui.Text(a.t("可在「项目 → 基本信息」添加更多主机分组", "Add more host groups in Projects → General")).Style(muted, s.FontSize(12))
					}
				})
			}
			manifest, _, err := projectconfig.LoadFile(entry.Directory, entry.ManifestFile())
			if err != nil {
				ui.Text(a.t("请检查项目目录和配置文件。", "Check the project folder and configuration.")).Style(s.TextColor(s.Palette.Warning))
				return
			}
			tag, _, err := manifest.ReleaseTag(entry.Directory, time.Now())
			if err != nil {
				ui.Text(a.t("请检查版本模板和 Git 提交记录。", "Check the tag template and Git history.")).Style(s.TextColor(s.Palette.Warning))
				return
			}
			ui.Column().Style(reviewSection).Children(func() {
				if entry.HostGroup != "" || len(envs) > 1 || len(a.hosts.groups.Get()) > 0 {
					a.releaseReviewFact("主机分组", "Host group", a.hostGroupDisplay(entry.HostGroup))
				}
				a.releaseReviewFact("配置文件", "Config file", entry.ManifestFile())
				a.releaseReviewFact("预计版本", "Estimated version", tag)
				ui.Dynamic(func() {
					if a.projectStatuses == nil {
						return
					}
					if status := a.projectStatuses.Get(); status != nil && status.err == nil {
						if row, ok := status.byID[entry.ID]; ok {
							a.releaseReviewFact("已绑定主机", "Bound hosts", strconv.Itoa(row.targets))
						}
					}
				})
			})
			ui.Column().Style(reviewSection).Children(func() {
				ui.Text(a.t("部署服务", "Deployment services")).Style(section)
				for _, c := range manifest.Components {
					ui.Text(c.Name + " · " + c.Kind).Style(s.BreakAll(true))
				}
				for _, build := range manifest.Builds {
					ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Icon(actionIcon("box")).Style(muted, s.Width(16), s.Height(16))
						ui.Text(build.Service).Style(s.FontWeight(s.Semibold), s.BreakAll(true))
						ui.Text(build.Image).Style(muted, s.Font("monospace"), s.BreakAll(true))
					})
				}
			})
		})
		ui.Row().Style(releaseActionBar, s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				return a.t("预检会核对版本和目标主机，不会部署。", "Check the version and target hosts without deploying.")
			}).Style(muted, s.Grow(1))
			a.namedAction(ui.PrimaryButton(""), "verify", func() string {
				if a.release.readingTargets.Get() {
					return a.t("正在读取目标主机", "Loading targets")
				}
				return a.t("开始预检", "Run preflight")
			}).Disabled(func() bool { return a.releaseSelectionLocked() }).OnClick(func() { a.selectReleaseProject(project()) })
		})
	})
}

func (a *App) selectReleaseProject(project projectSummary) {
	a.selectForRelease(project, "", 0)
}

func (a *App) selectForRelease(project projectSummary, only string, hostID int64) {
	if a.releaseSelectionLocked() {
		return
	}
	a.chooseRelease(project)
	if a.store == nil {
		return
	}
	if a.releaseProjectDirty(project.ID) {
		a.release.message.Set("draft")
		return
	}
	a.release.busy.Set(true)
	a.release.readingTargets.Set(true)
	a.release.message.Set("")
	store := a.store
	hosts := slices.Clone(a.hosts.entries.Get())
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		ids, err := store.ProjectTargets(ctx, project.ID)
		if err == nil && project.HostGroup != "" {
			expected := groupHostIDs(hosts, project.HostGroup)
			if !slices.Equal(ids, expected) {
				if syncErr := store.SaveProjectTargets(ctx, project.ID, expected); syncErr == nil {
					ids = expected
				}
			}
		}
		targets := orderedTargets(ids, hosts)
		manifest, source, _ := projectconfig.LoadFile(project.Directory, project.ManifestFile())
		mygo.RunOnMain(func() {
			a.release.readingTargets.Set(false)
			a.release.busy.Set(false)
			if err != nil {
				a.release.message.Set("database")
				return
			}
			a.prepareReleaseTargets(project, targets)
			a.release.componentPlan.Set(nil)
			if len(manifest.Components) > 0 {
				plan := selectComponents(manifest, source)
				if only != "" {
					for i, name := range plan.names {
						plan.checks[i].Set(name == only)
					}
					a.setReleaseBatchTargets(slices.DeleteFunc(slices.Clone(targets), func(h localstate.Host) bool { return h.ID != hostID }))
				}
				a.release.componentPlan.Set(plan)
				a.release.review.Set(nil)
				a.release.step.Set(releaseConfirmStep)
				a.release.adjustingTargets.Set(true)
				if only != "" && !plan.any() {
					a.release.message.Set("manifest-changed")
				}
				return
			}
			if only != "" {
				a.release.message.Set("manifest-changed")
				return
			}
			a.reviewRelease()
		})
	}()
}

func orderedTargets(ids []int64, hosts []localstate.Host) []localstate.Host {
	byID := make(map[int64]localstate.Host, len(hosts))
	for _, host := range hosts {
		byID[host.ID] = host
	}
	ordered := make([]localstate.Host, 0, len(ids))
	for _, id := range ids {
		if host, ok := byID[id]; ok {
			ordered = append(ordered, host)
		}
	}
	return ordered
}

func (a *App) refreshReleaseBindings(projectID int64, ids []int64) {
	if a.release.step.Get() != releaseConfirmStep || a.release.project.Get().ID != projectID {
		return
	}
	a.release.targets.Set(orderedTargets(ids, a.hosts.entries.Get()))
	a.setReleaseBatchTargets(orderedTargets(ids, a.release.batchHosts.Get()))
	a.release.review.Set(nil)
	a.release.adjustingTargets.Set(true)
	a.release.message.Set("bindings-changed")
}

func (a *App) refreshReleaseLabels(hosts []localstate.Host) {
	if a.release.step.Get() != releaseConfirmStep {
		return
	}
	byID := make(map[int64]localstate.Host, len(hosts))
	for _, host := range hosts {
		byID[host.ID] = host
	}
	connectionChanged := false
	refresh := func(host localstate.Host) localstate.Host {
		if current, ok := byID[host.ID]; ok {
			if !sameConnection(host, current) {
				connectionChanged = true
			}
			return current
		}
		return host
	}
	refreshList := func(original []localstate.Host) []localstate.Host {
		rows := slices.Clone(original)
		for index, host := range rows {
			rows[index] = refresh(host)
		}
		return rows
	}
	a.release.targets.Set(refreshList(a.release.targets.Get()))
	a.release.batchHosts.Set(refreshList(a.release.batchHosts.Get()))
	a.release.host.Set(refresh(a.release.host.Get()))
	if previous := a.release.review.Get(); previous != nil {
		updated := *previous
		updated.host = refresh(previous.host)
		updated.check.jumpHosts = refreshList(previous.check.jumpHosts)
		updated.batch = slices.Clone(previous.batch)
		for index, target := range updated.batch {
			updated.batch[index].Host = refresh(target.Host)
			updated.batch[index].Check.jumpHosts = refreshList(target.Check.jumpHosts)
		}
		if connectionChanged {
			a.release.review.Set(nil)
			a.release.message.Set("host-changed")
			return
		}
		updated.omittedHosts = omittedReleaseHosts(updated.boundIDs, hosts, updated.host, a.release.batchHosts.Get())
		a.release.review.Set(&updated)
	}
}

func (a *App) prepareReleaseTargets(project projectSummary, targets []localstate.Host) {
	a.release.project.Set(project)
	a.release.targets.Set(targets)
	a.release.parallelism.Set("1")
	a.release.adjustingTargets.Set(false)
	a.setReleaseBatchTargets(targets)
}

func (a *App) releaseTargets() {
	a.componentPicker()
	ui.Dynamic(func() {
		targets := a.release.targets.Get()
		if len(targets) == 0 {
			a.notice("请在项目的「目标主机」中保存绑定。", "Save a host under the project's Target hosts tab.")
			return
		}
		byID := make(map[int64]localstate.Host, len(targets))
		for _, host := range targets {
			byID[host.ID] = host
		}
		ui.Column().Style(reviewSection).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(a.t("目标主机", "Target hosts")).Style(section, s.Grow(1))
				if len(targets) > 1 && len(targets) <= hostPickerThreshold {
					ui.Button(a.t("全选主机", "Select all hosts")).Disabled(a.release.busy).OnClick(func() {
						a.setReleaseBatchTargets(slices.Clone(targets))
					})
				}
			})
			a.hostPicker(targets, func() []int64 {
				batch := a.release.batchHosts.Get()
				ids := make([]int64, len(batch))
				for index, host := range batch {
					ids[index] = host.ID
				}
				return ids
			}, func(ids []int64) {
				ordered := make([]localstate.Host, 0, len(ids))
				for _, id := range ids {
					ordered = append(ordered, byID[id])
				}
				a.setReleaseBatchTargets(ordered)
			}, a.release.busy.Get)
			if len(targets) <= hostPickerThreshold {
				ui.Text(func() string {
					count := strconv.Itoa(len(a.release.batchHosts.Get()))
					return a.t("已选 "+count+" 台", count+" selected")
				}).Style(muted)
			}
		})
		if len(targets) > 1 {
			ui.Dynamic(func() {
				selection := a.release.batchHosts.Get()
				if len(selection) < 2 {
					return
				}
				ui.Text(func() string { return a.t("并行度", "Parallelism") })
				options := make([]string, len(selection))
				for index := range options {
					options[index] = strconv.Itoa(index + 1)
				}
				if len(selection) > hostPickerThreshold {
					ui.Combobox(a.release.parallelism, options).Label(a.t("并行度", "Parallelism")).Disabled(a.release.busy).Style(s.Width(120))
					ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
						for _, value := range []string{"1", "2", "4", "8"} {
							ui.Button(value).Disabled(a.release.busy).OnClick(func() { a.release.parallelism.Set(value) })
						}
					})
				} else {
					ui.Select(a.release.parallelism, options).Label(func() string { return a.t("并行度", "Parallelism") }).Disabled(a.release.busy).Style(s.MaxWidth(120))
				}
			})
		}
		ui.Dynamic(func() {
			selected := a.release.host.Get()
			if selected.ID == 0 {
				return
			}
			batch := a.release.batchHosts.Get()
			ids := make([]int64, len(targets))
			for i, target := range targets {
				ids[i] = target.ID
			}
			a.releaseScopeNotice(max(1, len(batch)), omittedReleaseHosts(ids, targets, selected, batch))
		})
	})
}

func (a *App) setReleaseBatchTargets(selection []localstate.Host) {
	first := localstate.Host{}
	if len(selection) > 0 {
		first = selection[0]
	}
	parallelism, _ := strconv.Atoi(a.release.parallelism.Get())
	a.release.parallelism.Set(strconv.Itoa(max(1, min(parallelism, len(selection)))))
	a.release.batchHosts.Set(selection)
	a.release.host.Set(first)
}

func (a *App) releaseProjectDirty(projectID int64) bool {
	editor := a.projects.editor.Get()
	return a.projects.busy.Get() || (editor != nil && editor.dirtyForProject(projectID))
}

func (a *App) reviewRelease() {
	a.reviewReleaseVersion(false)
}

func (a *App) reviewReleaseVersion(fresh bool) {
	if a.releaseWorkInProgress() {
		return
	}
	a.release.review.Set(nil)
	a.release.step.Set(releaseConfirmStep)
	project := a.release.project.Get()
	if a.releaseProjectDirty(project.ID) {
		a.release.message.Set("draft")
		return
	}
	plan := a.release.componentPlan.Get()
	skip := plan.omitted()
	hostID := a.release.host.Get().ID
	if hostID == 0 {
		if len(a.release.targets.Get()) == 0 {
			a.release.message.Set("no-bound-targets")
		} else {
			a.release.message.Set("no-selected-targets")
		}
		return
	}
	hosts := a.hosts.entries.Get()
	index := slices.IndexFunc(hosts, func(host localstate.Host) bool { return host.ID == hostID })
	if index < 0 {
		a.release.message.Set("target")
		return
	}
	host := hosts[index]
	selectedBatch := slices.Clone(a.release.batchHosts.Get())
	previousBindings := a.release.targets.Get()
	parallelism, _ := strconv.Atoi(a.release.parallelism.Get())
	parallelism = max(1, min(parallelism, len(selectedBatch)))
	if len(selectedBatch) == 0 {
		selectedBatch = []localstate.Host{host}
	}
	progress := preflightProgress{stage: "project", checks: make([]preflightCheck, len(selectedBatch))}
	a.release.preflight.Set(&progress)
	operation, stop := context.WithCancel(a.ctx)
	a.release.cancelPreflight = stop
	a.release.busy.Set(true)
	a.release.message.Set("")
	store := a.store
	go func() {
		ctx, cancel := context.WithTimeout(operation, 40*time.Second)
		defer cancel()
		if needsReview, err := store.ProjectNeedsReview(ctx, project.ID); err != nil || needsReview {
			a.finishReleaseReview(nil, "backup-review")
			return
		}
		targets, err := store.ProjectTargets(ctx, project.ID)
		if err != nil {
			a.finishReleaseReview(nil, "database")
			return
		}
		if !slices.EqualFunc(targets, previousBindings, func(id int64, entry localstate.Host) bool { return id == entry.ID }) {
			mygo.RunOnMain(func() { a.refreshReleaseBindings(project.ID, targets) })
			a.finishReleaseReview(nil, "bindings-changed")
			return
		}
		if !slices.Equal(orderedTargets(targets, selectedBatch), selectedBatch) || selectedBatch[0].ID != host.ID {
			a.finishReleaseReview(nil, "target")
			return
		}
		manifest, source, err := projectconfig.LoadFile(project.Directory, project.ManifestFile())
		if err != nil {
			a.finishReleaseReview(nil, "manifest")
			return
		}
		if plan != nil && string(source) != plan.source || plan == nil && len(manifest.Components) > 0 {
			a.finishReleaseReview(nil, "manifest-changed")
			return
		}
		manifest = manifest.Selected(skip)
		if len(manifest.Components) == 0 && len(manifest.Builds) == 0 {
			a.finishReleaseReview(nil, "components")
			return
		}
		tag, commit, err := manifest.ReleaseTag(project.Directory, time.Now())
		if err != nil {
			reason := "tag"
			if errors.Is(err, projectconfig.ErrGitHead) {
				reason = "git-head"
			}
			a.finishReleaseReview(nil, reason)
			return
		}
		checks := make([]preflightCheck, len(selectedBatch))
		if fresh {
			tag = tag[:min(104, len(tag))] + "-new-" + rand.Text()[:10]
		}
		var registry localstate.RegistrySettings
		if len(manifest.Components) == 0 {
			settings, err := store.RegistrySettings(ctx)
			if err != nil {
				a.finishReleaseReview(nil, "registry-settings")
				return
			}
			if settings.Enabled {
				registry = settings
			}
		}
		review := &releaseReview{projectName: manifest.Name, tag: tag, commit: commit, host: host, source: source, parallelism: parallelism, registry: registry, freshTag: fresh}
		review.skip = skip
		review.components = manifest.Components
		review.dockerIndex = manifest.DockerIndex
		review.boundIDs = targets
		review.omittedHosts = omittedReleaseHosts(targets, hosts, host, selectedBatch)
		batch := make([]batchTarget, len(selectedBatch))
		for index, target := range selectedBatch {
			if !slices.Contains(targets, target.ID) || !slices.Contains(hosts, target) || index == 0 && target != host {
				a.finishReleaseReview(nil, "target")
				return
			}
			batch[index].Host = target
		}
		runStage := func(stage string) {
			runPreflightStage(operation, batch, stage, func(request context.Context, target batchTarget) releaseCheck {
				if stage == "tags" {
					target.Check.phase = checkReleaseTags(request, store, target.Host, &target.Check)
					return target.Check
				}
				return checkRelease(request, store, project.Project, manifest, target.Host, tag, stage == "platform")
			}, func(index int, active bool) {
				result := batch[index].Check
				checks[index] = preflightCheck{phase: result.phase, problem: result.problem, status: result.status, composeAPI: result.composeAPI, active: active, tagsDone: stage == "tags" && !active, skippedTags: stage != "tags" && !active && result.phase != "ready"}
				update := &preflightProgress{stage: stage, index: -1, checks: slices.Clone(checks)}
				mygo.RunOnMain(func() { a.release.preflight.Set(update) })
			})
		}
		runStage("environment")
		platform := ""
		for _, target := range batch {
			if target.Check.phase == "ready" {
				if platform != "" && platform != target.Check.platform {
					review.mixed = true
				}
				platform = target.Check.platform
			}
		}
		if review.mixed {
			runStage("platform")
		}
		runStage("tags")
		review.check = batch[0].Check
		if len(batch) > 1 {
			review.batch = batch
		}
		if registry.Enabled && reviewReady(review) {
			var images []string
			for _, target := range batch {
				images = append(images, target.Check.images...)
			}
			update := &preflightProgress{stage: "registry", index: -1, checks: slices.Clone(checks)}
			mygo.RunOnMain(func() { a.release.preflight.Set(update) })
			request, done := context.WithTimeout(operation, 40*time.Second)
			phase := preflightRegistry(request, store, registry, images)
			done()
			if phase != "" {
				a.finishReleaseReview(nil, phase)
				return
			}
		}
		a.finishReleaseReview(review, "")
	}()
}

func (a *App) finishReleaseReview(review *releaseReview, message string) {
	mygo.RunOnMain(func() {
		if stop := a.release.cancelPreflight; stop != nil {
			if a.release.message.Get() == "canceling" {
				review = nil
				message = "canceled-check"
			}
			stop()
			a.release.cancelPreflight = nil
		}
		if review != nil {
			if status := review.check.localDocker; status.version != "" || status.failure != "" {
				a.docker.Set(status)
			}
			review.approveCommands = ui.NewSignal(false)
			review.autoRollback = ui.NewSignal(true)
			review.reuseConfirmed = ui.NewSignal(false)
		}
		a.release.review.Set(review)
		a.release.message.Set(message)
		a.release.preflight.Set(nil)
		a.release.starting.Set(false)
		a.release.busy.Set(false)
	})
}

func (a *App) releaseConfirmation() {
	a.releaseProjectHeading(func() string {
		if review := a.release.review.Get(); review != nil {
			return review.projectName
		}
		return projectName(a.release.project.Get())
	})
	ui.Show(func() bool { return a.release.message.Get() != "" }, func() {
		ui.Text(func() string { return a.releaseError(a.release.message.Get()) }).Style(s.TextColor(s.Palette.Danger)).Role(ui.RoleStatus)
	})
	ui.Show(a.release.adjustingTargets, a.releaseTargets, a.releaseConfirmationSummary)
	ui.Show(delayedBusy(a.release.starting.Get), func() {
		a.loadingLine(func() string {
			return a.t("正在复核发布配置和目标主机", "Rechecking release settings and target hosts")
		})
	})
	ui.Row().Style(releaseActionBar).Children(func() {
		ui.Show(func() bool {
			return !a.release.adjustingTargets.Get() && !a.release.busy.Get() && (a.release.review.Get() != nil || a.release.message.Get() == "registry-tag")
		}, func() {
			a.namedAction(ui.Button(""), "refresh", func() string { return a.t("换新标签", "New tag") }).OnClick(func() { a.reviewReleaseVersion(true) })
		})
		a.namedAction(ui.Button(""), "back", func() string { return a.t("返回", "Back") }).
			Tooltip(func() string { return a.t("返回版本预览", "Back to version preview") }).
			Disabled(a.release.busy).OnClick(func() {
			a.release.message.Set("")
			a.release.step.Set(releaseProjectStep)
		})
		ui.Show(a.release.adjustingTargets, func() {
			a.namedAction(ui.PrimaryButton(""), "check", func() string { return a.t("完成调整", "Done") }).
				Disabled(func() bool {
					return a.releaseWorkInProgress() || !a.release.componentPlan.Get().any() || len(a.release.batchHosts.Get()) == 0
				}).OnClick(func() {
				a.release.adjustingTargets.Set(false)
				a.reviewRelease()
			})
		})
		ui.Show(func() bool { return !a.release.adjustingTargets.Get() }, func() {
			a.namedAction(ui.PrimaryButton(""), "rocket", func() string {
				if a.release.preflight.Get() != nil {
					return a.t("检查中…", "Checking…")
				}
				if a.release.starting.Get() {
					return a.t("准备中…", "Preparing…")
				}
				return a.t("开始发布", "Start release")
			}).
				Disabled(func() bool {
					return a.releaseWorkInProgress() || !releaseApproved(a.release.review.Get())
				}).OnClick(a.startLocalBuild)
		})
	})
}

func omittedReleaseHosts(bound []int64, hosts []localstate.Host, selected localstate.Host, batch []localstate.Host) []string {
	var omitted []string
	for _, id := range bound {
		if id == selected.ID || slices.ContainsFunc(batch, func(host localstate.Host) bool { return host.ID == id }) {
			continue
		}
		index := slices.IndexFunc(hosts, func(host localstate.Host) bool { return host.ID == id })
		if index >= 0 {
			omitted = append(omitted, environmentHostLabel(hosts[index]))
		}
	}
	return omitted
}

func (a *App) releaseScopeNotice(selected int, omitted []string) {
	if len(omitted) == 0 {
		return
	}
	ui.Column().Style(reviewSection, s.Gap(4)).Children(func() {
		count := strconv.Itoa(selected) + "/" + strconv.Itoa(selected+len(omitted))
		ui.Text(func() string { return a.t("本次发布范围 "+count+" 台", "Release scope "+count+" hosts") }).Style(section)
		list := func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				for _, host := range omitted {
					ui.Text(func() string { return host + " · " + a.t("本次未选 · 未发布", "Not selected · not deployed") })
				}
			})
		}
		if len(omitted) > 5 {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(132)).Children(list)
		} else {
			list()
		}
	})
}

func (a *App) releaseError(phase string) string {
	switch phase {
	case "components":
		return a.t("请至少选择一个组件。", "Select at least one component.")
	case "component-pending":
		return a.t("该项目在目标主机上有未完成的任务，请先核实发布结果。", "Verify the outstanding release on this host first.")
	case "component-runtime":
		return a.t("请用 root 连接 SSH，检查 systemd、普通运行账号、运行时和部署目录权限。", "Connect as root via SSH and check systemd, the non-root service user and runtime path.")
	case "component-tools":
		return a.t("请检查 Linux 架构、tar、校验工具、健康检查命令和部署目录权限。", "Check Linux architecture, tar, checksum and probe tools, and deployment permissions.")
	case "component-local":
		return a.t("找不到本机构建命令，请检查命令和工作目录。", "Check the local build command and working directory.")
	case "component-conflict":
		return a.t("部署目录或同名服务已被占用，请使用独立目录和服务名。", "Use a dedicated directory and a unique service name.")
	}
	switch phase {
	case "no-bound-targets":
		return a.t("请在项目的「目标主机」中保存绑定。", "Save a host under the project's Target hosts tab.")
	case "no-selected-targets":
		return a.t("请至少选择一台目标主机。", "Select at least one target host.")
	case "batch-inputs-changed":
		return a.t("批次发布配置已变化或无法核对，请重新预检。", "Batch release settings changed or could not be verified. Run preflight again.")
	case "archive-changed":
		return a.t("镜像归档无法读取，或与本次发布记录不符。", "The image archive is unreadable or does not match this release.")
	case "retry-version":
		return a.t("无法确认目标仍使用本次发布的版本。", "Could not confirm that the host still uses this release version.")
	case "ready":
		return a.t("预检通过。", "Preflight passed.")
	case "draft":
		return a.t("请先保存或放弃该项目的草稿。", "Save or discard the project's draft first.")
	case "backup-review":
		return a.t("请先在项目页确认已复核恢复的项目。", "Confirm the restored project review before releasing.")
	case "registry-login":
		return a.t("仓库登录失败，请检查地址和凭据。", "Registry login failed. Check the address and credentials.")
	case "registry-settings":
		return a.t("镜像仓库配置已变更或不可用，请重新确认发布。", "Registry settings changed or are unavailable. Review the release again.")
	case "registry-image":
		return a.t("所有发布镜像必须以已配置的仓库地址开头。", "All release images must begin with the configured registry address.")
	case "registry-tag":
		return a.t("仓库标签已存在或无法确认，请核对仓库并使用新版本标签。", "The registry tag exists or could not be checked. Check the registry and use a new tag.")
	case "registry-push":
		return a.t("仓库推送结果待核实，请检查仓库标签。", "Registry push outcome is unknown. Check the registry tags.")
	case "registry-pull":
		return a.t("仓库拉取结果待核实。若连接中断，请核对远端临时认证目录并轮换令牌。", "Registry pull outcome is unknown. If SSH was interrupted, check the temporary authentication directory and rotate the token.")
	case "bindings-changed":
		return a.t("项目绑定已变更，请按新顺序核对目标。新增主机默认不选。", "Bindings changed. Review the new order. New hosts are not selected.")
	case "canceling":
		return a.t("正在取消预检…", "Canceling checks…")
	case "canceled-check":
		return a.t("已取消预检。可调整目标或重新预检。", "Checks canceled. Adjust targets or retry.")
	case "target":
		return a.t("目标主机不在当前绑定中，请重新选择项目。", "The host is no longer bound. Select the project again.")
	case "host-changed":
		return a.t("目标主机设置已修改，请重新预检。", "The target host settings changed. Run preflight again.")
	case "manifest":
		return a.t("无法读取或校验项目配置，请返回项目页检查。", "Could not validate the project configuration. Check the Projects page.")
	case "manifest-changed":
		return a.t("项目配置已变化，请重新预检。", "Project configuration changed. Run preflight again.")
	case "local-image-platform":
		return a.t("同名本机镜像的架构不匹配或无法核对。请检查镜像后重新预检。", "The local image platform differs or could not be verified. Check the image and run preflight again.")
	case "local-image-changed":
		return a.t("本机镜像在预检后发生变化，请重新预检。", "A local image changed after preflight. Run preflight again.")
	case "remote-image":
		return a.t("目标主机的同名标签指向不同或无法核对的镜像。请使用新的发布标识。", "The target tag points to a different or unverified image. Use a new release tag.")
	case "remote-tag-check":
		return a.t("无法检查目标主机的镜像标签。请检查连接和 Docker 状态，再运行预检。", "Could not check image tags on the target host. Check the connection and Docker status, then run preflight again.")
	case "container-name":
		return a.t("目标主机已有其他项目或手动创建的同名容器。请先在「容器」页处理旧容器，或移除 Compose 中固定的 container_name 后重新预检。", "Another Compose project or standalone container already uses this container name on the target host. Remove or rename it in Containers, or remove the fixed container_name in Compose, then run preflight again.")
	case "remote-container-check":
		return a.t("无法检查目标主机的已有容器。请检查连接和 Docker 状态，再运行预检。", "Could not check existing containers on the target host. Check the connection and Docker status, then run preflight again.")
	case string(hostcheck.ComposeIncompatible), string(hostcheck.ComposeUnavailable):
		return a.hostStatusLabel(hostcheck.Status(phase))
	case "docker-changed":
		return a.t("无法确认目标主机的 Docker 实例和架构。请重新预检。", "Could not confirm the target Docker instance and architecture. Run preflight again.")
	case "rollback-materials":
		return a.t("无法回滚。本机归档、远端版本文件或镜像缺失、已变化或不可读取。", "Rollback is unavailable. The archive, remote version files, or images are missing, changed, or unreadable.")
	case "rollback-pending":
		return a.t("该主机有结果待核实，先核实再回滚。", "Verify the pending result on this host before rolling back.")
	case "tag":
		return a.t("发布标识无效，请检查项目的标签规则。", "The release tag is invalid. Check the project's tag rule.")
	case "git-head":
		return a.t("找不到 Git 当前提交。请提交项目，或把标签规则改为 {timestamp}。", "No current Git commit was found. Make a commit or use {timestamp} in the tag rule.")
	case "git-head-changed":
		return a.t("Git 当前提交已变化，请重新预检。", "The current Git commit changed. Run preflight again.")
	case "docker":
		return a.t("本机 Docker 不可用。", "Local Docker is unavailable.")
	case "credentials":
		return a.t("无法读取目标主机的 SSH 凭据。", "Could not read the host's SSH credentials.")
	case "environment":
		return a.t("无法读取环境变量，请在项目页检查该主机的变量和凭据。", "Could not read the environment variables. Check the host's variables and credentials on the Projects page.")
	case "environment-changed":
		return a.t("环境变量已变化，请重新预检。", "Environment variables changed. Run preflight again.")
	case "fingerprint":
		return a.t("请在主机页核对并确认 SSH 指纹。", "Verify the SSH fingerprint on the Hosts page.")
	case "platform":
		return a.t("目标架构与项目的构建平台不匹配。", "The host architecture does not match the build platform.")
	case "builder":
		return a.t("当前 Docker 构建器不支持目标平台。", "The current Docker builder does not support the target platform.")
	case "compose":
		return a.t("Compose 校验失败。请检查镜像引用、环境变量和文件路径。", "Compose validation failed. Check image references, environment variables, and paths.")
	default:
		return a.t("无法读取本机发布配置。", "Could not load local release configuration.")
	}
}

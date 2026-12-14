package desktop

import (
	"context"
	"log"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type page uint8

const (
	overview page = iota
	hosts
	projects
	deploy
	containers
	settings
)

var pageNames = [...][2]string{
	{"总览", "Overview"},
	{"主机", "Hosts"},
	{"项目", "Projects"},
	{"发布", "Releases"},
	{"容器", "Containers"},
	{"设置", "Settings"},
}

type App struct {
	ctx                     context.Context
	window                  *mygo.Window
	store                   *localstate.Store
	page                    *ui.Signal[page]
	compact                 *ui.Signal[bool]
	wide                    *ui.Signal[bool]
	projectSummaryVisible   *ui.Signal[bool]
	monitorWide             *ui.Signal[bool]
	menuOpen                *ui.Signal[bool]
	collapsed               *ui.Signal[bool]
	english                 *ui.Signal[bool]
	themeMode               *ui.Signal[string]
	settingsSection         *ui.Signal[int]
	screenLock              screenLockState
	backupPassword          *ui.Signal[string]
	backupRestoring         *ui.Signal[bool]
	backupNotice            *ui.Signal[string]
	docker                  *ui.Signal[dockerStatus]
	dataStatus              *ui.Signal[string]
	saving                  *ui.Signal[bool]
	theme                   *ui.Signal[*ui.Theme]
	stopTheme               func()
	projects                projectPageState
	hosts                   hostPageState
	release                 releasePageState
	retention               retentionState
	containerHost           *ui.Signal[int64]
	containerImages         *ui.Signal[bool]
	containerLog            *ui.Signal[*containerLogTarget]
	confirmation            *ui.Signal[*confirmation]
	containerBusy           *ui.Signal[bool]
	containerUpdate         *ui.Signal[int]
	containerFeedback       *ui.Signal[string]
	hostSnapshots           *ui.Signal[*map[int64]localstate.HostSnapshot]
	resourceScanGeneration  *ui.Signal[int]
	resourceInterval        *ui.Signal[int]
	resourceIntervalUpdates chan int
}

func New(ctx context.Context) *App {
	return &App{
		ctx: ctx, page: ui.NewSignal(overview),
		compact: ui.NewSignal(false), wide: ui.NewSignal(true), menuOpen: ui.NewSignal(false), collapsed: ui.NewSignal(false),
		projectSummaryVisible: ui.NewSignal(false), monitorWide: ui.NewSignal(false),
		themeMode: ui.NewSignal("system"), settingsSection: ui.NewSignal(0),
		screenLock:     newScreenLockState(),
		backupPassword: ui.NewSignal(""), backupRestoring: ui.NewSignal(false), backupNotice: ui.NewSignal(""),
		english: ui.NewSignal(false), docker: ui.NewSignal(dockerStatus{checking: true}),
		dataStatus: ui.NewSignal("loading"), saving: ui.NewSignal(false),
		theme:                   ui.NewSignal(desktopTheme(false)),
		projects:                newProjectPageState(),
		hosts:                   newHostPageState(),
		release:                 newReleasePageState(),
		containerHost:           ui.NewSignal(int64(0)),
		containerImages:         ui.NewSignal(false),
		containerLog:            ui.NewSignal[*containerLogTarget](nil),
		confirmation:            ui.NewSignal[*confirmation](nil),
		containerBusy:           ui.NewSignal(false),
		containerUpdate:         ui.NewSignal(0),
		containerFeedback:       ui.NewSignal(""),
		resourceScanGeneration:  ui.NewSignal(0),
		resourceInterval:        ui.NewSignal(localstate.DefaultHostCollectionSeconds),
		resourceIntervalUpdates: make(chan int, 1),
		retention: retentionState{
			count: ui.NewSignal("3"), message: ui.NewSignal(""), automatic: ui.NewSignal(false),
			schedule: ui.NewSignal(localstate.CleanupSchedule{}),
		},
	}
}

func (a *App) Start(window *mygo.Window) {
	a.window = window
	a.screenLock.checking.Set(true)
	a.watchScreenLock(window)
	resize := func() {
		width, _ := window.ContentSize()
		a.compact.Set(width < 768)
		a.wide.Set(width >= 1100)
		a.monitorWide.Set(width >= 1600)
		a.projectSummaryVisible.Set(width >= 1280)
		if width >= 768 {
			a.menuOpen.Set(false)
		}
	}
	window.OnResize(resize)
	resize()
	updateTheme := a.updateTheme
	a.stopTheme = mygo.Theme.OnUpdated(updateTheme)
	updateTheme()
	go a.loadSettings()
	go a.checkDocker()
}

func (a *App) loadSettings() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		mygo.RunOnMain(a.settingsLoadFailed)
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	store, err := localstate.Open(ctx, dir)
	if err != nil {
		log.Print(err)
		mygo.RunOnMain(a.settingsLoadFailed)
		return
	}
	language, err := store.Language(ctx)
	if err != nil {
		_ = store.Close()
		mygo.RunOnMain(a.settingsLoadFailed)
		return
	}
	themeMode := store.ThemeMode(ctx)
	lock, lockErr := store.ScreenLock(ctx)
	entries, projectErr := store.Projects(ctx)
	hostEntries, hostErr := store.Hosts(ctx)
	hostGroups, groupErr := store.HostGroups(ctx)
	tasks, taskErr := store.LoadReleaseTasks(ctx)
	retention, retentionErr := store.RetentionCount(ctx)
	schedule, scheduleErr := store.CleanupSchedule(ctx)
	resourceSeconds, _ := store.HostCollectionSeconds(ctx)
	summaries := readProjectSummaries(entries)
	adopted := false
	mygo.RunOnMain(func() {
		a.store = store
		adopted = true
		a.setScreenLock(lock, lockErr)
		a.resourceInterval.Set(resourceSeconds)
		a.english.Set(language == "en")
		a.themeMode.Set(themeMode)
		a.updateTheme()
		a.dataStatus.Set("ready")
		a.projects.entries.Set(summaries)
		a.hosts.entries.Set(hostEntries)
		a.hosts.groups.Set(hostGroups)
		a.release.tasks.Set(tasks)
		if retentionErr == nil {
			a.retention.count.Set(strconv.Itoa(retention))
		}
		if scheduleErr == nil {
			a.retention.schedule.Set(schedule)
			a.retention.automatic.Set(schedule.Enabled)
		}
		if taskErr != nil {
			a.release.message.Set("database")
		}
		if hostErr != nil || groupErr != nil {
			a.hosts.loadFailed.Set(true)
		}
		if projectErr != nil {
			a.projects.message.Set(projectDatabaseError)
		}
	})
	if !adopted {
		_ = store.Close()
		return
	}
	removeQueuedHostCredentials(ctx, store, removeHostCredential)
	removeBackupArchives(ctx, store, dir)
	go collectHostResources(a.ctx, store, resourceSeconds, a.resourceIntervalUpdates, func() {
		mygo.RunOnMain(func() { a.resourceScanGeneration.Set(a.resourceScanGeneration.Peek() + 1) })
	})
	a.watchAutomaticCleanup()
}

func (a *App) settingsLoadFailed() {
	a.dataStatus.Set("error")
	a.screenLock.checking.Set(false)
	a.screenLock.unavailable.Set(true)
}

func (a *App) Close() {
	if docked := a.hosts.terminalDock.Peek(); docked != nil {
		docked.close()
	}
	if a.stopTheme != nil {
		a.stopTheme()
	}
	if a.store != nil {
		_ = a.store.Close()
	}
}

func (a *App) checkDocker() {
	status := detectDocker(a.ctx)
	mygo.RunOnMain(func() { a.docker.Set(status) })
}

func (a *App) refreshDocker() {
	if a.docker.Get().checking {
		return
	}
	status := a.docker.Get()
	status.checking = true
	a.docker.Set(status)
	go a.checkDocker()
}

func (a *App) t(zh, en string) string {
	if a.english.Get() {
		return en
	}
	return zh
}

func (a *App) navigate(to page) {
	if to == hosts {
		a.hosts.detailID.Set(0)
	}
	a.page.Set(to)
	a.menuOpen.Set(false)
	if to == settings {
		a.settingsSection.Set(0)
	}
}

func (a *App) dockerLabel() string {
	status := a.docker.Get()
	switch {
	case status.checking:
		return a.t("正在检测 Docker", "Checking Docker")
	case status.version != "":
		return a.t("Docker 可用", "Docker available")
	default:
		return a.t("Docker 不可用", "Docker unavailable")
	}
}

var (
	title   = s.Of(s.FontSize(24), s.FontWeight(s.Semibold))
	section = s.Of(s.FontSize(18), s.FontWeight(s.Semibold))
	muted   = s.TextColor(s.Palette.TextMuted)
	panel   = s.Of(s.Padding(16), s.Gap(12), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
)

func (a *App) View() {
	view := ui.Current()
	ui.Watch(a.theme.Get, func(_, _ *ui.Theme) { view.DisableAnimations() })
	ui.Themed(a.theme).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Show(func() bool {
			return a.screenLock.checking.Get() || a.screenLock.unavailable.Get() || a.screenLock.locked.Get()
		}, func() {
			ui.Current().DisableAnimations()
			a.screenLockView()
		}, func() {
			ui.Show(a.backupRestoring, func() {
				ui.Column().Style(s.Height(s.Fill), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(func() string { return a.t("正在恢复本机配置", "Restoring local configuration") }).Style(section)
				})
			}, a.workspaceView)
		})
	})
}

func (a *App) workspaceView() {
	a.hostSnapshots = a.watchHostSamples()
	openQuickJump := a.shellToolbar()
	a.confirmationDialog()
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Justify(s.Start)).Children(func() {
		ui.Show(func() bool { return !a.compact.Get() }, func() { a.navigation(false, openQuickJump) })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch), s.Justify(s.Start)).Children(func() {
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				// 缩放窗口只更新边距，重建页面会触发表单的凭据清理。
				padding := s.Dynamic(func() s.Attr {
					if a.compact.Get() {
						return s.Padding(16)
					}
					return s.Padding(24, 32)
				})
				ui.Column().Style(s.Width(s.Fill), s.AlignSelf(s.Center), s.MaxWidth(1280), s.Gap(20), padding).Children(func() {
					ui.Show(a.dockerReady, func() {
						ui.DynamicOn(a.page.Get, func(current page) {
							ui.Column().Style(pageMotion, s.Width(s.Fill), s.Gap(20)).Children(func() { a.renderPage(current) })
						})
					}, a.dockerSetup)
				})
			})
			ui.Dynamic(func() {
				if a.page.Get() != projects || !a.dockerReady() {
					return
				}
				editor := a.projects.editor.Get()
				if editor == nil || editor.tab.Get() == "history" || editor.tab.Get() == "environment" {
					return
				}
				padding := float32(32)
				if a.compact.Get() {
					padding = 16
				}
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(1280), s.AlignSelf(s.Center), s.Padding(0, padding)).Children(func() {
					a.projectSaveAllControls(editor, func() bool { return a.projects.busy.Get() || (editor.record.ID != 0 && editor.dirty()) })
				})
			})
		})
	})
	ui.Show(func() bool { return !a.compact.Get() }, a.shellFooter)
	ui.DialogBase(a.menuOpen, func(backdrop, drawer ui.Element) {
		bar := ui.Current().TitleBar()
		backdrop.Style(s.Align(s.Start), s.Justify(s.Start), s.Background(s.RGBA(0, 0, 0, 0.35)),
			s.Dynamic(func() s.Attr { return s.Padding(max(44, bar.Get().Height), 0, 0, 0) }))
		drawer.Style(reveal(220, s.X(-32)), s.Width(224), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			a.navigation(true, openQuickJump)
		})
	})
	a.renderDockedTerminal()
	a.renderHostTerminal()
	ui.DynamicOn(a.containerLog.Get, func(target *containerLogTarget) {
		if target != nil {
			a.containerLogPanel(*target)
		}
	})
}

func (a *App) renderPage(current page) {
	if current == hosts {
		a.hostsPage()
		return
	}
	if current == projects {
		a.projectsPage()
		return
	}
	if current == containers {
		a.containersPage()
		return
	}
	name := pageNames[current]
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		heading := title
		if current == overview {
			heading = s.Of(title, s.FontSize(26))
		}
		ui.Text(func() string { return a.t(name[0], name[1]) }).Style(heading, s.Grow(1))
		if current == overview {
			ui.PrimaryButton(func() string { return a.t("去发布", "Go to Releases") }).Style(s.Height(36)).OnClick(func() { a.navigate(deploy) })
		}
	})
	switch current {
	case overview:
		ui.Text(func() string {
			return a.t("当前显示本机工作区。", "Showing your local workspace.")
		}).Style(muted, s.FontSize(13), s.MarginTop(-8))
		a.dashboard()
	case settings:
		a.settingsPage()
	case deploy:
		a.releasePage()
	}
}

func (a *App) notice(zh, en string) {
	ui.Column().Style(panel).Children(func() {
		ui.Text(func() string { return a.t(zh, en) }).Style(muted)
	})
}

func (a *App) dashboard() {
	history := a.loadDashboardHistory()
	a.dashboardAttention(history)
	a.dashboardCurrentRelease()
	ui.Show(a.wide, func() {
		ui.Row().Style(s.Gap(24), s.Align(s.Start)).Children(func() {
			a.dashboardPanels(true, history)
		})
	}, func() { a.dashboardPanels(false, history) })
}

func (a *App) dashboardPanels(wide bool, history *ui.Signal[*dashboardHistory]) {
	var cardStyles []s.Attr
	if wide {
		cardStyles = append(cardStyles, s.Basis(0), s.Grow(0.65), s.MinWidth(0))
	}
	ui.Column().Style(cardStyles...).Children(func() {
		ui.Column().Style(panel).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return a.t("主机概览", "Host overview") }).Style(section, s.FontSize(16), s.Grow(1))
				ghost(func() string { return a.t("查看全部", "View all") }).OnClick(func() { a.navigate(hosts) })
			})
			a.dashboardHosts()
		})
	})
	releasesAndProjects := func() {
		ui.Column().Style(s.Gap(10)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return a.t("最近发布", "Recent releases") }).Style(section, s.FontSize(16), s.Grow(1))
				ghost(func() string { return a.t("查看全部", "View all") }).
					Label(func() string { return a.t("查看全部发布历史", "View all release history") }).
					OnClick(a.openReleaseHistory)
			})
			ui.Dynamic(func() {
				switch a.dataStatus.Get() {
				case "ready":
					a.dashboardRecentReleases(history)
				case "error":
					ui.Text(func() string { return a.t("无法读取发布历史", "Could not read release history") }).Style(muted)
				default:
					ui.Text(func() string { return a.t("正在读取发布历史", "Loading release history") }).Style(muted)
				}
			})
		})
		a.dashboardProjectStatus(wide)
	}
	if wide {
		ui.Column().Style(s.Gap(20), s.Basis(0), s.Grow(1), s.MinWidth(0)).Children(releasesAndProjects)
	} else {
		releasesAndProjects()
	}
}

func (a *App) openHostDetail(id int64) {
	a.navigate(hosts)
	a.hosts.detailID.Set(id)
}

func (a *App) localEnvironmentSettings() {
	ui.Column().Style(panel, s.Padding(0), s.Gap(0)).Children(func() {
		ui.Column().Style(s.Padding(20, 24), s.Gap(6), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text(func() string { return a.t("本地环境", "Local environment") }).Style(section)
			ui.Text(func() string {
				return a.t("查看本机路径和 Docker 状态。", "View local paths and Docker status.")
			}).Style(muted)
		})
		ui.Column().Style(s.Padding(24), s.Gap(16), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(func() string {
					if path := a.docker.Get().path; path != "" {
						return "Docker: " + path
					}
					return "Docker"
				}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.DynamicOn(a.docker.Get, func(status dockerStatus) {
					switch {
					case status.checking:
						a.historyResultBadge(a.t("检测中", "Checking"), "")
					case status.version != "":
						a.historyResultBadge(a.t("可用", "Available"), "success")
					default:
						a.historyResultBadge(a.t("不可用", "Unavailable"), "danger")
					}
				})
				ui.Button(func() string { return a.t("重新检测", "Check again") }).
					Style(s.Height(36), s.NoShrink(true)).
					Disabled(func() bool { return a.docker.Get().checking }).OnClick(a.refreshDocker)
			})
			a.databaseLocation()
			a.hostCollectionSettings()
		})
	})
}

func (a *App) dockerReady() bool { return a.docker.Get().version != "" }

func (a *App) dockerNavigationDisabled() bool { return !a.dockerReady() }

func (a *App) dockerSetup() {
	guide := ui.NewSignal(false)
	ui.Column().Style(panel, s.Gap(12)).Children(func() {
		ui.Show(func() bool { return a.docker.Get().failure == "" }, func() {
			ui.Text(a.dockerLabel).Style(muted)
		}, func() {
			ui.Show(func() bool { return a.docker.Get().failure == "unavailable" }, func() {
				ui.Text(func() string { return a.t("无法连接 Docker 引擎", "Could not connect to the Docker engine") }).Style(title)
				ui.Text(func() string {
					return a.t("已找到 Docker。请确认引擎已启动，当前 Docker 上下文可以连接，然后重新检测。", "Docker is installed. Check that the engine is running and the current Docker context can reach it, then check again.")
				}).Style(muted)
				ui.PrimaryButton(func() string { return a.t("重新检测", "Check again") }).Style(s.AlignSelf(s.Start)).Disabled(func() bool { return a.docker.Get().checking }).OnClick(a.refreshDocker)
			}, func() {
				ui.Text(func() string { return a.t("找不到本机 Docker 命令", "Docker command not found") }).Style(title)
				ui.Text(func() string {
					return a.t("安装并启动 Docker，检测可用后即可使用主机、项目和发布功能。", "Install and start Docker, then check again to use hosts, projects, and releases.")
				}).Style(muted)
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.PrimaryButton(func() string { return a.t("查看安装指引", "View installation guide") }).
						OnClick(func() { guide.Set(!guide.Get()) })
					ui.Button(func() string { return a.t("重新检测", "Check again") }).
						Disabled(func() bool { return a.docker.Get().checking }).OnClick(a.refreshDocker)
				})
				ui.Show(guide, func() {
					for _, item := range [][2]string{
						{"Windows · Docker Desktop", "https://docs.docker.com/desktop/setup/install/windows-install/"},
						{"macOS · Docker Desktop", "https://docs.docker.com/desktop/setup/install/mac-install/"},
						{"Linux · Docker Engine", "https://docs.docker.com/engine/install/"},
					} {
						ui.Link(item[0], item[1]).Style(s.AlignSelf(s.Start))
					}
				})
			})
		})
	})
}

const (
	settingsRegistry    = 2
	settingsBackup      = 3
	settingsEnvironment = 4
	settingsSecurity    = 5
)

func (a *App) settingsPage() {
	sections := []struct {
		zh, en, icon string
		render       func()
	}{
		{"发布保留策略", "Release retention", "box", a.retentionPanel},
		{"外观", "Appearance", "sun", a.appearanceSettings},
		{"镜像仓库", "Image registry", "server", a.registrySettings},
		{"备份与恢复", "Backup and restore", "box", a.backupSettings},
		{"本地环境", "Local environment", "settings", a.localEnvironmentSettings},
		{"安全", "Security", "lock", a.securitySettings},
	}
	window := ui.Current().Size()
	ui.DynamicOn(func() bool { return window.Get().Width < 1024 }, func(compact bool) {
		content := func() {
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MaxWidth(880), s.MinWidth(0), s.Gap(12)).Children(func() {
				ui.DynamicOn(a.settingsSection.Get, func(index int) { sections[index].render() })
			})
		}
		if compact {
			labels := func() []string {
				options := make([]string, 0, len(sections))
				for _, item := range sections {
					options = append(options, a.t(item.zh, item.en))
				}
				return options
			}
			selected := ui.NewSignal(labels()[a.settingsSection.Get()])
			ui.Effect(func() { selected.Set(labels()[a.settingsSection.Get()]) })
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				label := func() string { return a.t("设置分类", "Settings category") }
				ui.Text(label)
				ui.Select(selected, labels).Label(label).Style(s.Width(s.Fill), s.Height(36)).OnChange(func() {
					if index := slices.Index(labels(), selected.Get()); index >= 0 {
						a.settingsSection.Set(index)
					}
				})
			})
			content()
		} else {
			ui.Row().Style(s.Gap(24), s.Align(s.Start)).Children(func() {
				ui.Column().Style(s.Width(184), s.NoShrink(true), s.Gap(4)).Children(func() {
					for i, item := range sections {
						label := func() string { return a.t(item.zh, item.en) }
						ui.ButtonBase().Label(label).Style(ghostStyle, s.Height(36), s.Justify(s.Start), s.Padding(0, 10),
							s.Background(func() s.Color {
								if a.settingsSection.Get() == i {
									return s.Palette.SurfaceHover
								}
								return s.Color{}
							})).OnClick(func() { a.settingsSection.Set(i) }).Children(func() {
							ui.Icon(shellIcons[item.icon]).Style(s.Width(16), s.Height(16))
							ui.Text(label)
						})
					}
				})
				content()
			})
		}
	})
}

func (a *App) databaseLocation() {
	directory, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		a.notice("无法读取本机数据库路径。", "Could not locate the local database.")
		return
	}
	openFailed := ui.NewSignal(false)
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Text(filepath.Join(directory, "devingpanel.sqlite")).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Selectable()
		ui.Button(func() string { return a.t("打开所在文件夹", "Open containing folder") }).
			Style(s.Height(36), s.NoShrink(true)).OnClick(func() { openFailed.Set(mygo.Shell.OpenPath(directory) != nil) })
	})
	ui.Show(openFailed, func() {
		ui.Text(func() string {
			return a.t("无法打开文件夹，请按上方路径查找。", "Could not open the folder. Use the path above.")
		}).Style(muted)
	})
}

var settingsDivider = s.Of(s.Padding(0, 0, 16, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))

func (a *App) appearanceSettings() {
	ui.Column().Style(panel, s.Padding(24), s.Gap(16)).Children(func() {
		ui.Column().Style(s.Gap(4), settingsDivider).Children(func() {
			ui.Text(func() string { return a.t("外观", "Appearance") }).Style(section)
			ui.Text(func() string {
				return a.t("也可在顶部栏切换主题。", "You can also switch themes from the toolbar.")
			}).Style(muted)
		})
		ui.Text(func() string { return a.t("主题", "Theme") })
		theme := ui.NewSignal(a.themeMode.Get())
		ui.Effect(func() { theme.Set(a.themeMode.Get()) })
		ui.DynamicOn(a.english.Get, func(bool) {
			ui.RadioGroup(func() {
				for _, option := range [][4]string{{"light", "浅色", "Light", "sun"}, {"dark", "深色", "Dark", "moon"}, {"system", "跟随系统", "System", "monitor"}} {
					label := a.t(option[1], option[2])
					ui.RadioBase(theme, option[0]).Label(label).Children(func() {
						ui.Icon(shellIcons[option[3]]).Style(s.Width(16), s.Height(16))
						ui.Text(label)
					}).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).
						Style(s.Padding(10, 10), s.BorderWidth(1), s.Dynamic(func() s.Attr {
							if theme.Get() == option[0] {
								return s.Of(s.Background(s.Palette.Surface), s.BorderColor(s.Palette.TextMuted))
							}
							return s.BorderColor(s.Palette.Border)
						}), s.Radius(6)).
						Disabled(a.settingsLocked).OnChange(func() {
						a.setThemeMode(option[0])
						theme.Set(a.themeMode.Get())
					})
				}
			}).Label(func() string { return a.t("主题", "Theme") }).Style(s.Direction(s.Horizontal), s.Gap(8), s.Wrap(true))
		})
		ui.Column().Style(s.Gap(8)).Children(func() {
			label := func() string { return a.t("语言", "Language") }
			ui.Text(label)
			a.languageSelect(label)
			ui.Text(func() string {
				return a.t("语言仅影响界面；项目数据和日志保持原文。", "Language applies to the interface. Project data and logs keep their original text.")
			}).Style(muted)
		})
		ui.DynamicOn(a.dataStatus.Get, func(state string) {
			switch state {
			case "loading":
				ui.Text(func() string { return a.t("正在读取设置", "Loading settings") }).Style(muted)
			case "error":
				ui.Text(func() string {
					return a.t("无法读取本机数据库。重新打开客户端后重试。", "Could not open the local database. Restart the app to retry.")
				})
			case "save-error":
				ui.Text(func() string {
					return a.t("无法保存外观设置。请重试。", "Could not save appearance settings. Try again.")
				})
			}
		})
	})
}

func (a *App) languageSelect(label func() string) {
	language := ui.NewSignal(a.t("简体中文", "English"))
	ui.Effect(func() { language.Set(a.t("简体中文", "English")) })
	ui.Select(language, []string{"简体中文", "English"}).Label(label).
		Style(s.Width(s.Fill), s.MaxWidth(340), s.Height(36)).Disabled(a.settingsLocked).OnChange(func() {
		if language.Get() == "English" {
			a.setLanguage("en")
		} else {
			a.setLanguage("zh-CN")
		}
		language.Set(a.t("简体中文", "English"))
	})
}

func (a *App) settingsLocked() bool {
	state := a.dataStatus.Get()
	return a.saving.Get() || (state != "ready" && state != "save-error")
}

func (a *App) setLanguage(value string) {
	if a.settingsLocked() {
		return
	}
	a.saving.Set(true)
	store := a.store
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		err := store.SetLanguage(ctx, value)
		mygo.RunOnMain(func() {
			a.saving.Set(false)
			if err != nil {
				a.dataStatus.Set("save-error")
				return
			}
			a.english.Set(value == "en")
			a.dataStatus.Set("ready")
		})
	}()
}

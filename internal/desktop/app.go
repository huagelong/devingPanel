package desktop

import (
	"context"
	"log"
	"maps"
	"path/filepath"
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
	mcp                     mcpState
	ctx                     context.Context
	window                  *mygo.Window
	store                   *localstate.Store
	page                    *ui.Signal[page]
	compact                 *ui.Signal[bool]
	wide                    *ui.Signal[bool]
	projectSummaryVisible   *ui.Signal[bool]
	resources               resourceState
	menuOpen                *ui.Signal[bool]
	collapsed               *ui.Signal[bool]
	english                 *ui.Signal[bool]
	themeMode               *ui.Signal[string]
	settingsSection         *ui.Signal[int]
	screenLock              screenLockState
	backupPassword          *ui.Signal[string]
	backupRestoring         *ui.Signal[bool]
	docker                  *ui.Signal[dockerStatus]
	dataStatus              *ui.Signal[string]
	saving                  *ui.Signal[bool]
	theme                   *ui.Signal[*ui.Theme]
	stopTheme               func()
	themeRuntime            themeRuntime
	projects                projectPageState
	hosts                   hostPageState
	release                 releasePageState
	retention               retentionState
	containerHost           *ui.Signal[int64]
	containerImages         *ui.Signal[bool]
	containerLog            *ui.Signal[*containerLogTarget]
	confirmation            *ui.Signal[*confirmation]
	containerBusy           *ui.Signal[bool]
	maintenanceBusy         *ui.Signal[bool]
	containerUpdate         *ui.Signal[int]
	feedback                *ui.Signal[*operationNotice]
	dismissedReminders      *ui.Signal[map[string]bool]
	containerOperation      *ui.Signal[string]
	hostSnapshots           *ui.Signal[*map[int64]localstate.HostSnapshot]
	projectStatuses         *ui.Signal[*projectListStatus]
	resourceScanGeneration  *ui.Signal[int]
	scanFailures            map[string]time.Time
	resourceInterval        *ui.Signal[int]
	resourceIntervalUpdates chan int
	updater                 updateState
	windowBehavior          windowBehaviorState
}

func New(ctx context.Context) *App {
	return &App{
		mcp: newMCPState(),
		ctx: ctx, page: ui.NewSignal(overview),
		compact: ui.NewSignal(false), wide: ui.NewSignal(true), menuOpen: ui.NewSignal(false), collapsed: ui.NewSignal(false),
		projectSummaryVisible: ui.NewSignal(false), resources: newResourceState(),
		themeMode: ui.NewSignal("system"), settingsSection: ui.NewSignal(0),
		screenLock:     newScreenLockState(),
		backupPassword: ui.NewSignal(""), backupRestoring: ui.NewSignal(false),
		english: ui.NewSignal(false), docker: ui.NewSignal(dockerStatus{}),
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
		maintenanceBusy:         ui.NewSignal(false),
		containerUpdate:         ui.NewSignal(0),
		feedback:                ui.NewSignal[*operationNotice](nil),
		dismissedReminders:      ui.NewSignalFunc(map[string]bool{}, maps.Equal),
		containerOperation:      ui.NewSignal(""),
		resourceScanGeneration:  ui.NewSignal(0),
		resourceInterval:        ui.NewSignal(localstate.DefaultHostCollectionSeconds),
		resourceIntervalUpdates: make(chan int, 1),
		retention: retentionState{
			count: ui.NewSignal("3"), message: ui.NewSignal(""), automatic: ui.NewSignal(false),
			schedule: ui.NewSignal(localstate.CleanupSchedule{}),
		},
		updater:        newUpdateState(),
		windowBehavior: newWindowBehaviorState(),
	}
}

func (a *App) Start(window *mygo.Window) {
	a.window = window
	window.OnClose(a.handleClose)
	mygo.Updater.SetSource(a.updater.source)
	a.screenLock.checking.Set(true)
	a.watchScreenLock(window)
	resize := func() {
		width, _ := window.ContentSize()
		a.compact.Set(width < 768)
		if width >= 1100 {
			a.menuOpen.Set(false)
		}
	}
	window.OnResize(resize)
	resize()
	updateTheme := a.updateTheme
	a.stopTheme = mygo.Theme.OnUpdated(updateTheme)
	updateTheme()
	go a.loadSettings()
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
	workspace := store.Workspace(ctx)
	lock, lockErr := store.ScreenLock(ctx)
	entries, projectErr := store.Projects(ctx)
	hostEntries, hostErr := store.Hosts(ctx)
	if hostErr == nil && len(hostEntries) > 0 {
		if err := store.MigrateHostSources(ctx, hostEntries, hostSourceDigest, hostResourceSource); err != nil {
			log.Print("host history migration failed")
		}
	}
	hostGroups, groupErr := store.HostGroups(ctx)
	groupEnvCodes, _ := store.HostGroupEnvCodes(ctx)
	tasks, taskErr := store.LoadReleaseTasks(ctx)
	retention, retentionErr := store.RetentionCount(ctx)
	schedule, scheduleErr := store.CleanupSchedule(ctx)
	resourceSeconds, _ := store.HostCollectionSeconds(ctx)
	updaterPrefs := store.UpdaterSettings(ctx)
	windowPrefs := store.WindowBehavior(ctx)
	summaries := readProjectSummaries(entries)
	adopted := false
	mygo.RunOnMain(func() {
		a.store = store
		a.mcp.changing.Set(true)
		a.restoreWorkspace(workspace)
		adopted = true
		a.setScreenLock(lock, lockErr)
		a.resourceInterval.Set(resourceSeconds)
		a.updater.source.SetSource(updaterPrefs.Source)
		a.updater.settings.Set(updaterPrefs)
		a.english.Set(language == "en")
		a.applyWindowBehavior(windowPrefs)
		a.themeMode.Set(themeMode)
		a.updateTheme()
		a.dataStatus.Set("ready")
		a.projects.entries.Set(summaries)
		a.hosts.entries.Set(hostEntries)
		a.hosts.groups.Set(hostGroups)
		if groupEnvCodes != nil {
			a.hosts.groupEnvCodes.Set(groupEnvCodes)
		}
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
		a.projects.loadFailed.Set(projectErr != nil)
	})
	if !adopted {
		_ = store.Close()
		return
	}
	a.resumeMCP(ctx, store)
	removeQueuedHostCredentials(ctx, store, removeHostCredential)
	removeBackupArchives(ctx, store, dir)
	go collectHostResources(a.ctx, store, resourceSeconds, a.resourceIntervalUpdates, func(failures map[string]time.Time) {
		mygo.RunOnMain(func() { a.scanFailures = failures; a.resourceScanGeneration.Set(a.resourceScanGeneration.Peek() + 1) })
	})
	a.watchAutomaticCleanup()
	a.watchUpdates()
}

func (a *App) settingsLoadFailed() {
	a.dataStatus.Set("error")
	a.screenLock.checking.Set(false)
	a.screenLock.unavailable.Set(true)
}

func (a *App) Close() {
	a.cleanupWindowBehavior()
	a.stopMCP()
	if a.stopTheme != nil {
		a.stopTheme()
	}
	if a.store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := a.store.SaveWorkspace(ctx, a.workspace()); err != nil {
			log.Print(err)
		}
		a.flushWindowBehavior(ctx)
		_ = a.store.Close()
	}
}

func (a *App) checkDocker(manual bool) {
	status := detectDocker(a.ctx)
	mygo.RunOnMain(func() {
		a.docker.Set(status)
		if !manual {
			return
		}
		switch status.failure {
		case "missing":
			a.notify(a.t("找不到本机 Docker 命令。", "Docker command not found."), false)
		case "unavailable":
			a.notify(a.t("无法连接 Docker 引擎，请确认它已启动。", "Cannot connect to Docker. Check that the engine is running."), false)
		default:
			a.notify(a.dockerLabel(), true)
		}
	})
}

func (a *App) refreshDocker() {
	if a.docker.Get().checking {
		return
	}
	status := a.docker.Get()
	status.checking = true
	a.docker.Set(status)
	go a.checkDocker(true)
}

func (a *App) t(zh, en string) string {
	if a.english.Get() {
		return en
	}
	return zh
}

func (a *App) navigate(to page) {
	a.page.Set(to)
	a.menuOpen.Set(false)
}

func (a *App) dockerLabel() string {
	status := a.docker.Get()
	switch {
	case status.checking:
		return a.t("正在检测 Docker", "Checking Docker")
	case status.version != "":
		return a.t("Docker 可用", "Docker available")
	case status.failure == "missing":
		return a.t("Docker 未安装", "Docker not installed")
	case status.failure == "unavailable":
		return a.t("Docker 未启动", "Docker unavailable")
	default:
		return a.t("未检测 Docker", "Docker not checked")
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
		ui.Show(func() bool {
			if a.screenLock.checking.Get() || a.screenLock.unavailable.Get() || a.backupRestoring.Get() {
				return false
			}
			if !a.screenLock.locked.Get() {
				return true
			}
			item := a.confirmation.Get()
			return item != nil && item.allowWhenLocked
		}, a.confirmationDialog)
	})
}

func (a *App) workspaceView() {
	a.operationFeedback()
	a.hostSnapshots = a.watchHostSamples()
	a.projectStatuses = a.watchProjectListStatus()
	windowSize := ui.Current().Size()
	ui.Effect(func() {
		width := windowSize.Get().Width
		a.resources.temporary.Set(width < 1100)
		a.compact.Set(width < 768)
		if width >= 1100 && !a.collapsed.Get() {
			width -= float32(a.resources.width.Get())
		}
		a.wide.Set(width >= 830)
	})
	openQuickJump := a.shellToolbar()
	a.renderUpdateDialog()
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Justify(s.Start)).Children(func() {
		ui.Show(func() bool { return !a.compact.Get() }, func() { a.navigation(false, openQuickJump) })
		ui.Show(func() bool { return !a.resources.temporary.Get() && !a.collapsed.Get() }, func() { a.resourcePane(false) })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch), s.Justify(s.Start)).Children(func() {
			ui.DynamicOn(func() *projectEditor {
				if a.page.Get() != projects {
					return nil
				}
				return a.projects.editor.Get()
			}, func(editor *projectEditor) {
				if editor == nil {
					return
				}
				padding := s.Dynamic(func() s.Attr {
					if a.compact.Get() {
						return s.Padding(16, 16, 0, 16)
					}
					return s.Padding(24, 32, 0, 32)
				})
				ui.Column().Style(s.Width(s.Fill), padding).Children(func() {
					header := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(projectContentWidth), s.AlignSelf(s.Center), s.Gap(16))
					size := header.Size()
					header.Children(func() {
						a.projectHeader(editor)
						a.projectTabs(editor, func() bool {
							return a.compact.Get() || size.Get().Width < 600 || (a.english.Get() && size.Get().Width < 820)
						})
					})
				})
			})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				// 缩放窗口只更新边距，重建页面会触发表单的凭据清理。
				padding := s.Dynamic(func() s.Attr {
					if a.compact.Get() {
						return s.Padding(16)
					}
					return s.Padding(24, 32)
				})
				ui.Column().Style(s.Width(s.Fill), s.AlignSelf(s.Center), s.Gap(20), padding).Children(func() {
					ui.DynamicOn(a.page.Get, func(current page) {
						ui.Column().Style(pageMotion, s.Width(s.Fill), s.Gap(20)).Children(func() { a.renderPage(current) })
					})
				})
			})
			ui.DynamicOn(a.hosts.serviceLog.Get, func(target *serviceLogTarget) {
				if target != nil {
					a.serviceLogPanel(target)
				}
			})
			ui.Dynamic(func() {
				if a.page.Get() != projects {
					return
				}
				editor := a.projects.editor.Get()
				if editor == nil || editor.tab.Get() == "history" {
					return
				}
				padding := float32(32)
				if a.compact.Get() {
					padding = 16
				}
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, padding), s.Background(a.shellSurface), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(projectContentWidth), s.AlignSelf(s.Center)).Children(func() {
						a.projectSaveAllControls(editor, func() bool { return a.projects.busy.Get() || (editor.record.ID != 0 && editor.dirty()) })
					})
				})
			})
		})
	})
	ui.Show(func() bool { return !a.compact.Get() }, a.shellFooter)
	ui.DialogBase(a.menuOpen, func(backdrop, drawer ui.Element) {
		bar := ui.Current().TitleBar()
		backdrop.Style(s.Align(s.Start), s.Justify(s.Start), s.Background(s.RGBA(0, 0, 0, 0.35)),
			s.Dynamic(func() s.Attr { return s.Padding(max(44, bar.Get().Height), 0, 0, 0) }))
		drawer.Style(reveal(220, s.X(-8)), s.Width(308), s.Height(s.Fill), s.Direction(s.Horizontal), s.Align(s.Stretch), s.Background(s.Palette.Background)).Children(func() {
			a.navigation(true, openQuickJump)
			a.resourcePane(true)
		})
	})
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
	if current == deploy {
		a.releasePage()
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
			a.namedAction(ui.PrimaryButton(""), "rocket", func() string { return a.t("去发布", "Go to Releases") }).Style(s.NoShrink(true), s.Padding(8, 16)).OnClick(func() { a.release.history.Set(false); a.navigate(deploy) })
		}
	})
	switch current {
	case overview:
		a.dashboard()
	case settings:
		a.settingsPage()
	}
}

func (a *App) notice(zh, en string) {
	ui.Column().Style(panel).Children(func() {
		ui.Text(func() string { return a.t(zh, en) }).Style(muted)
	})
}

func (a *App) dashboard() {
	history := a.loadDashboardHistory()
	status := a.projectStatuses
	a.dashboardAttention(history)
	a.dashboardCurrentRelease()
	a.dashboardPanels(history, status)
}

func (a *App) dashboardPanels(history *ui.Signal[*dashboardHistory], status *ui.Signal[*projectListStatus]) {
	hostPanel := func() {
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return a.t("主机概览", "Host overview") }).Style(section, s.Grow(1))
				a.toolIcon("next", "查看全部主机", "View all hosts").Style(muted).OnClick(func() { a.navigate(hosts) })
			})
			a.dashboardHosts()
		})
	}
	recent := func() {
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return a.t("最近发布", "Recent releases") }).Style(section, s.Grow(1))
				a.toolIcon("next", "查看全部发布历史", "View all release history").Style(muted).OnClick(a.openReleaseHistory)
			})
			a.dashboardRecentReleases(history)
		})
	}
	ui.Show(a.wide, func() {
		ui.Row().Style(s.Gap(28), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Gap(24)).Children(func() {
				hostPanel()
				a.dashboardProjectStatus(status)
			})
			ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0)).Children(recent)
		})
	}, func() {
		hostPanel()
		recent()
		a.dashboardProjectStatus(status)
	})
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
				return a.t("查看本机路径和可选的 Docker 环境（仅构建 Docker 镜像需要）。", "View local paths and optional Docker status (only needed for Docker image builds).")
			}).Style(muted)
		})
		ui.Column().Style(s.Padding(24), s.Gap(16), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(func() string {
					if path := a.docker.Get().path; path != "" {
						return "Docker: " + path
					}
					return a.t("Docker（仅构建镜像需要）", "Docker (only for image builds)")
				}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.DynamicOn(a.docker.Get, func(status dockerStatus) {
					switch {
					case status.checking:
						a.historyResultBadge(a.t("检测中", "Checking"), "")
					case status.version != "":
						a.historyResultBadge(a.t("可用", "Available"), "success")
					case status.failure == "missing":
						a.historyResultBadge(a.t("未安装", "Not installed"), "warning")
					case status.failure == "unavailable":
						a.historyResultBadge(a.t("未启动", "Unavailable"), "danger")
					default:
						a.historyResultBadge(a.t("未检测", "Not checked"), "")
					}
				})
				a.namedAction(ui.Button(""), "refresh", func() string {
					status := a.docker.Get()
					if status.version == "" && status.failure == "" {
						return a.t("检测 Docker", "Check Docker")
					}
					return a.t("重新检测", "Check again")
				}).Disabled(func() bool { return a.docker.Get().checking }).OnClick(a.refreshDocker)
			})
			a.databaseLocation()
			a.hostCollectionSettings()
		})
	})
}

func (a *App) dockerReady() bool { return a.docker.Get().version != "" }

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
				a.primaryIcon("refresh", "重新检测", "Check again").Style(s.AlignSelf(s.Start)).Disabled(func() bool { return a.docker.Get().checking }).OnClick(a.refreshDocker)
			}, func() {
				ui.Text(func() string { return a.t("找不到本机 Docker 命令", "Docker command not found") }).Style(title)
				ui.Text(func() string {
					return a.t("构建 Docker 镜像需要本机 Docker。安装并启动后，请重新检测。", "Building Docker images requires local Docker. Install and start it, then check again.")
				}).Style(muted)
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					a.primaryIcon("info", "查看安装指引", "View installation guide").
						OnClick(func() { guide.Set(!guide.Get()) })
					a.secondaryIcon("refresh", "重新检测", "Check again").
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
	settingsMCP         = 6
	settingsProxy       = 7
	settingsUpdates     = 8
)

func (a *App) databaseLocation() {
	directory, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		a.notice("无法读取本机数据库路径。", "Could not locate the local database.")
		return
	}
	openFailed := ui.NewSignal(false)
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Text(filepath.Join(directory, "devingpanel.sqlite")).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Selectable()
		a.secondaryIcon("folder", "打开所在文件夹", "Open containing folder").
			OnClick(func() { openFailed.Set(mygo.Shell.OpenPath(directory) != nil) })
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
			ui.Text(func() string { return a.t("外观与窗口", "Appearance & Window") }).Style(section)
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
		a.windowBehaviorSettings()
		ui.DynamicOn(a.dataStatus.Get, func(state string) {
			switch state {
			case "loading":
				a.loadingRows("正在读取设置", "Loading settings", 3)
			case "error":
				ui.Text(func() string {
					return a.t("无法读取本机数据库。重新打开客户端后重试。", "Could not open the local database. Restart the app to retry.")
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

func (a *App) dataReady() bool {
	state := a.dataStatus.Get()
	return state == "ready" || state == "save-error"
}

func (a *App) settingsLocked() bool {
	return a.saving.Get() || !a.dataReady()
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
				a.notify(a.t("无法保存语言设置，请重试。", "Could not save the language setting. Try again."), false)
				return
			}
			a.english.Set(value == "en")
			a.refreshTrayMenu()
			a.dataStatus.Set("ready")
			a.notify(a.t("语言设置已保存。", "Language setting saved."), true)
		})
	}()
}

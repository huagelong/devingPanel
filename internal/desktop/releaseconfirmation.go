package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/hostcheck"
)

var reviewSection = s.Of(s.MinWidth(0), s.Gap(12), s.Padding(12, 0, 0, 0),
	s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))

type preflightCheck struct {
	active, tagsDone bool
	phase            string
	problem          string
	status           hostcheck.Status
	composeAPI       hostcheck.ComposeAPI
	skippedTags      bool
}

type preflightProgress struct {
	stage  string
	index  int
	checks []preflightCheck
}

func (progress *preflightProgress) counts() (int, int) {
	hosts := len(progress.checks)
	total := 1 + 2*hosts
	if progress.index < 0 {
		done := 1
		for _, check := range progress.checks {
			if check.phase != "" {
				done++
			}
			if check.skippedTags {
				total--
			}
			if check.tagsDone {
				done++
			}
		}
		if progress.stage == "registry" {
			total++
		}
		return done, total
	}
	checkedTags := progress.index
	for index, check := range progress.checks {
		if check.skippedTags {
			total--
			if index < progress.index {
				checkedTags--
			}
		}
	}
	switch progress.stage {
	case "environment":
		return 1 + progress.index, total
	case "platform":
		return 1 + hosts, total
	case "tags":
		return 1 + hosts + checkedTags, total
	default:
		return 0, total
	}
}

func (a *App) preflightPanel() {
	failedOnly := ui.NewSignal(false)
	page := ui.NewSignal(0)
	ui.Dynamic(func() {
		progress := a.release.preflight.Get()
		if progress == nil {
			return
		}
		stage := a.t("正在检查项目配置", "Checking project configuration")
		switch progress.stage {
		case "registry":
			stage = a.t("正在检查仓库登录和标签", "Checking registry login and tags")
		case "environment":
			stage = a.t("正在检查主机环境", "Checking host environments")
		case "platform":
			stage = a.t("正在复核主机架构", "Verifying host architectures")
		case "tags":
			stage = a.t("正在核对镜像标签", "Checking image tags")
		}
		completed, total := progress.counts()
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				loadingIndicator(func() string { return stage }, a.linkColor())
				ui.Text(stage).Style(s.Grow(1), s.FontWeight(s.Semibold))
				ui.Text(fmt.Sprintf(a.t("已检查 %d/%d 项", "%d/%d checks"), completed, total)).Style(muted)
			})
			ui.ProgressBar(func() float64 { return float64(completed) / float64(total) }).Label(stage).Style(s.Width(s.Fill), s.TextColor(a.linkColor))
			var failed, active, passed int
			var indexes []int
			for index, check := range progress.checks {
				failure := check.phase != "" && check.phase != "ready" && !check.active
				switch {
				case failure:
					failed++
				case check.active:
					active++
				case check.tagsDone:
					passed++
				}
				if !failedOnly.Get() || failure {
					indexes = append(indexes, index)
				}
			}
			const pageSize = 12
			current := min(page.Get(), (len(indexes)-1)/pageSize)
			if len(progress.checks) > hostPickerThreshold {
				ui.Text(fmt.Sprintf(a.t("通过 %d · 失败 %d · 检查中 %d · 等待 %d", "Passed %d · Failed %d · Checking %d · Waiting %d"), passed, failed, active, len(progress.checks)-failed-active-passed)).Style(muted)
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Checkbox(failedOnly, a.t("只看失败", "Failures only")).OnChange(func() { page.Set(0) })
					if len(indexes) > pageSize {
						ui.Text(fmt.Sprintf("%d / %d", current+1, (len(indexes)+pageSize-1)/pageSize))
						a.secondaryIcon("back", "上一页", "Previous").Disabled(current == 0).OnClick(func() { page.Set(current - 1) })
						a.secondaryIcon("next", "下一页", "Next").Disabled((current+1)*pageSize >= len(indexes)).OnClick(func() { page.Set(current + 1) })
					}
				})
				if len(indexes) == 0 {
					ui.Text(a.t("暂无失败项", "No failures yet")).Style(muted)
				}
			}
			hosts := a.release.batchHosts.Get()
			for _, index := range indexes[current*pageSize : min(len(indexes), (current+1)*pageSize)] {
				if index >= len(hosts) {
					break
				}
				host := hosts[index]
				check := progress.checks[index]
				text, tone := a.t("等待检查", "Waiting"), s.Palette.TextMuted
				switch {
				case check.phase != "" && check.phase != "ready":
					text, tone = a.t("未通过", "Failed"), s.Palette.Danger
				case check.active || progress.stage != "project" && index == progress.index:
					text, tone = a.t("检查中", "Checking"), a.linkColor()
				case check.tagsDone || progress.stage == "tags" && index < progress.index:
					text, tone = a.t("已通过", "Passed"), s.Palette.Success
				case check.phase == "ready":
					text = a.t("环境就绪", "Environment ready")
				}
				ui.Column().Style(reviewSection, s.Gap(6)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						if (check.tagsDone || progress.stage == "tags" && index < progress.index) && check.phase == "ready" {
							ui.Icon(shellIcons["check"]).Style(s.TextColor(s.Palette.Success), s.Width(16), s.Height(16))
						} else {
							ui.Icon(shellIcons["server"]).Style(muted, s.Width(16), s.Height(16))
						}
						ui.Text(environmentHostLabel(host)).Style(s.Grow(1), s.MinWidth(0))
						ui.Text(text).Style(s.TextColor(tone), s.NoShrink(true))
					})
					if check.phase != "" && check.phase != "ready" {
						ui.Text(a.releaseTargetReason(releaseCheck{phase: check.phase, problem: check.problem, status: check.status, composeAPI: check.composeAPI})).Style(s.TextColor(s.Palette.Danger))
					}
				})
			}
		})
	})
}

func (a *App) adjustReleaseTargetsButton() {
	ui.Show(func() bool { return len(a.release.targets.Get()) > 0 && !a.release.busy.Get() }, func() {
		a.namedAction(ui.Button(""), "adjust", func() string { return a.t("调整目标", "Adjust targets") }).Style(s.NoShrink(true)).OnClick(func() {
			a.release.adjustingTargets.Set(true)
			a.release.message.Set("")
			a.release.review.Set(nil)
		})
	})
}

func (a *App) releaseConfirmationSummary() {
	ui.DynamicOn(a.release.review.Get, func(review *releaseReview) {
		if review == nil {
			ui.Show(func() bool { return a.release.message.Get() != "" && a.release.host.Get().ID != 0 }, func() {
				a.namedAction(ui.Button(""), "refresh", func() string { return a.t("重新预检", "Run preflight again") }).Style(s.AlignSelf(s.Start)).
					Disabled(a.release.busy).OnClick(a.reviewRelease)
			})
			ui.Show(delayedBusy(func() bool { return a.release.preflight.Get() != nil }), a.preflightPanel, func() {
				hosts := a.release.batchHosts.Get()
				if len(hosts) > hostPickerThreshold {
					ui.Text(fmt.Sprintf(a.t("已选 %d 台主机，可在「调整目标」中查看", "%d hosts selected. Open Adjust targets to view them."), len(hosts))).Style(muted)
				} else {
					for _, host := range hosts {
						ui.Text(environmentHostLabel(host))
					}
				}
			})
			ui.Row().Children(a.adjustReleaseTargetsButton)
			return
		}
		targets := review.batch
		if len(targets) == 0 {
			targets = []batchTarget{{Host: review.host, Check: review.check}}
		}
		var reasons, services, images []string
		hostsByReason := make(map[string][]string)
		reused := make(map[string]string)
		for _, target := range targets {
			for image, id := range target.Check.reused {
				reused[image] = id
			}
			if reason := a.releaseTargetReason(target.Check); reason != "" {
				if len(hostsByReason[reason]) == 0 {
					reasons = append(reasons, reason)
				}
				hostsByReason[reason] = append(hostsByReason[reason], environmentHostLabel(target.Host))
			}
			for _, service := range target.Check.services {
				if !slices.Contains(services, service) {
					services = append(services, service)
				}
			}
			for _, image := range target.Check.images {
				if !slices.Contains(images, image) {
					images = append(images, image)
				}
			}
		}
		if review.mixed && !batchAcceptanceEnabled() {
			reasons = append(reasons, a.t("混合架构发布仍在验收。请通过「调整目标」选择相同架构的主机。",
				"Mixed-architecture releases are still being validated. Use Adjust targets to select hosts with the same architecture."))
		}
		if len(reasons) > 0 {
			// 同一个阻止原因只显示一次，各主机仍有独立的预检状态。
			ui.Row().Style(s.Padding(8, 16), s.Gap(8), s.Radius(6), s.Wrap(true), s.Align(s.Center),
				s.Background(func() s.Color { return a.theme.Get().Warning.Alpha(0.12) })).Role(ui.RoleStatus).Children(func() {
				ui.Column().Style(s.Grow(1), s.Basis(s.Percent(75)), s.MinWidth(0), s.Gap(6)).Children(func() {
					for _, reason := range reasons {
						if names := hostsByReason[reason]; len(names) > 0 && len(names) < len(targets) {
							if len(names) > 3 {
								reason = fmt.Sprintf(a.t("%d 台主机 · %s", "%d hosts · %s"), len(names), reason)
							} else {
								reason = strings.Join(names, " / ") + " · " + reason
							}
						}
						ui.Text(reason).Style(s.TextColor(s.Palette.Warning))
					}
				})
				if slices.ContainsFunc(targets, func(target batchTarget) bool { return target.Check.phase != "ready" }) {
					a.namedAction(ui.ButtonBase().Style(ghostStyle), "refresh", func() string { return a.t("重新预检", "Run preflight again") }).Style(s.AlignSelf(s.Start)).
						Disabled(a.release.busy).OnClick(a.reviewRelease)
				}
			})
		}
		a.releaseScopeNotice(len(targets), review.omittedHosts)

		a.releaseVersionFacts(review, services, images, reused)
		a.releaseTargetFacts(targets, review)
		if len(review.components) > 0 {
			a.componentPreview(review)
			if len(images) == 0 {
				return
			}
		}
		ui.Text(func() string {
			return a.t("发布会更新远端服务。启动前保留目标主机最近 7 个历史 Compose 项目，清理符合条件的旧网络、容器及其可写层。镜像和卷会保留。",
				"Releasing updates remote services. Before startup, the app keeps the 7 newest legacy Compose projects on each target and removes eligible older networks, containers, and their writable layers. Images and volumes are kept.")
		}).Style(muted)
	})
}

func releaseApproved(review *releaseReview) bool {
	if !reviewReady(review) {
		return false
	}
	if len(review.components) > 0 && (review.approveCommands == nil || !review.approveCommands.Get()) {
		return false
	}
	needsConsent := len(review.check.reused) != 0 || slices.ContainsFunc(review.batch, func(target batchTarget) bool { return len(target.Check.reused) != 0 })
	return !needsConsent || review.reuseConfirmed != nil && review.reuseConfirmed.Get()
}

func (a *App) releaseVersionFacts(review *releaseReview, services, images []string, reused map[string]string) {
	ui.Column().Style(reviewSection).Children(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(func() string { return a.t("发布版本", "Release version") }).Style(muted, s.FontSize(12))
			ui.Text(review.tag).Style(s.Font("monospace"), s.FontSize(18), s.FontWeight(s.Semibold), s.BreakAll(true))
			ui.Text(func() string {
				if review.freshTag {
					return a.t("本次使用新标签，项目模板保持不变。", "New tag for this release only. The project template stays unchanged.")
				}
				if review.commit != "" {
					return a.t("由当前 Git 提交生成", "Generated from the current Git commit")
				}
				return a.t("由项目版本标签模板生成", "Generated from the project tag template")
			}).Style(muted, s.FontSize(12))
		})
		ui.Box().Style(s.Gap(12), s.Dynamic(func() s.Attr {
			if a.compact.Get() {
				return s.Columns(s.Repeat(2, s.Fr(1).Min(0)))
			}
			return s.Columns(s.Tracks(s.Fr(2).Min(0), s.Fr(2).Min(0), s.Fr(1).Min(0)))
		})).Children(func() {
			a.releaseReviewFact("部署服务", "Deployment services", strings.Join(services, " / "))
			method := a.t("SSH 直传", "Direct SSH")
			if review.registry.Enabled {
				method = a.t("镜像仓库", "Image registry") + " · " + review.registry.Address
			}
			a.releaseReviewFact("传输方式", "Transfer method", method)
			a.releaseReviewFact("并行度", "Parallelism", strconv.Itoa(max(1, review.parallelism)))
		})
		if len(images) == 0 && len(review.components) > 0 {
			return
		}
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(func() string { return a.t("镜像", "Images") }).Style(muted, s.FontSize(12))
			if len(images) == 0 {
				ui.Text("—").Style(muted)
			}
			for _, image := range images {
				ui.Text(image).Style(s.Font("monospace"), s.FontSize(13), s.BreakAll(true))
				if id := reused[image]; id != "" {
					ui.Text(func() string { return a.t("复用本机镜像，跳过构建", "Reuse local image and skip build") }).Style(muted, s.FontSize(12))
					ui.Text(id).Style(s.Font("monospace"), s.FontSize(12), s.BreakAll(true))
				}
			}
			if len(reused) > 0 && review.reuseConfirmed != nil {
				ui.Text(a.t("已有镜像可能不包含最新代码。需要重新构建时，请换新标签。", "Existing images may omit recent changes. Use a new tag to rebuild.")).Style(s.TextColor(s.Palette.Warning))
				ui.Checkbox(review.reuseConfirmed, a.t("确认复用上述镜像", "Reuse these images")).Disabled(a.release.busy)
			}
		})
	})
}

func (a *App) releaseTargetFacts(targets []batchTarget, review *releaseReview) {
	ui.Column().Style(reviewSection).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Wrap(true), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(func() string {
					return fmt.Sprintf(a.t("本次发布到 %d 台主机", "Release to %d hosts"), len(targets))
				}).Style(section)
				if reviewReady(review) {
					ui.Box().Style(s.NoShrink(true)).Children(func() {
						a.historyResultBadge(a.t("预检通过", "Checks passed"), "success")
					})
				}
			})
			a.adjustReleaseTargetsButton()
		})
		rows := func() {
			list := ui.Column().Style(s.Width(s.Fill), s.Gap(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
			width := list.Size()
			list.Children(func() {
				for index, target := range targets {
					a.releaseTargetRow(index+1, target, func() bool { return width.Get().Width < 340 })
				}
			})
		}
		if len(targets) > hostPickerThreshold {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(322)).Children(rows)
		} else {
			rows()
		}
	})
}

func (a *App) releaseTargetRow(position int, target batchTarget, narrow func() bool) {
	name := fmt.Sprintf("%d. %s", position, target.Host.Name)
	address, platform := accountAddress(target.Host), strings.TrimPrefix(target.Check.platform, "linux/")
	if target.Check.phase == "ready" && target.Check.composeAPI.Maximum != "" {
		address += " · API " + target.Check.composeAPI.Maximum
	}
	if platform == "" {
		platform = "—"
	}
	row := ui.Box().Style(s.Width(s.Fill), s.MinHeight(46), s.Padding(8, 0),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.GapX(12), s.GapY(4), s.Align(s.Center))
	badge := func() {
		label, tone := a.t("待处理", "Blocked"), a.theme.Get().Warning
		switch {
		case target.Check.phase == "ready":
			label, tone = a.t("已通过", "Passed"), a.theme.Get().Success
		case target.Check.phase == "remote" && target.Check.status == hostcheck.NetworkUnavailable:
			label, tone = a.t("离线", "Offline"), a.theme.Get().Danger
		}
		ui.Row().Style(s.Gap(5), s.Align(s.Center), s.JustifySelf(s.End), s.Padding(2, 6), s.Radius(12), s.Background(tone.Alpha(0.12))).Children(func() {
			ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(tone))
			ui.Text(label).Style(s.FontSize(12), s.TextColor(tone))
		})
	}
	row.Children(func() {
		ui.DynamicOn(narrow, func(compact bool) {
			if compact {
				row.Style(s.Columns(s.Tracks(s.Fr(1).Min(0), s.Fr(1).Min(0))))
			} else {
				row.Style(s.Columns(s.Tracks(s.Fr(1).Min(0), s.Fr(1).Min(0), s.Fixed(44), s.Fixed(72))))
			}
			ui.Text(name).Style(s.FontWeight(s.Semibold), s.BreakAll(true))
			if compact {
				badge()
			}
			ui.Text(address).Style(muted, s.Font("monospace"), s.FontSize(12), s.BreakAll(true))
			ui.Text(platform).Style(muted, s.FontSize(12), s.Dynamic(func() s.Attr {
				if compact {
					return s.JustifySelf(s.End)
				}
				return s.Of()
			}))
			if !compact {
				badge()
			}
		})
	})
}

func (a *App) releaseReviewFact(zh, en, value string) {
	if value == "" {
		value = "—"
	}
	ui.Column().Style(s.Gap(4), s.MinWidth(0)).Children(func() {
		ui.Text(func() string { return a.t(zh, en) }).Style(muted, s.FontSize(12))
		ui.Text(value).Style(s.FontWeight(s.Semibold), s.BreakAll(true))
	})
}

func (a *App) releaseTargetReason(check releaseCheck) string {
	if check.problem != "" {
		return check.problem + " · " + a.releaseError(check.phase)
	}
	switch check.phase {
	case "ready":
		return ""
	case "remote":
		return a.dockerCheckLabel(check.status, check.composeAPI)
	default:
		return a.releaseError(check.phase)
	}
}

package desktop

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) watchAutomaticCleanup() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	mygo.RunOnMain(a.startAutomaticCleanup)
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			mygo.RunOnMain(a.startAutomaticCleanup)
		}
	}
}

func (a *App) startAutomaticCleanup() {
	if a.ctx.Err() != nil || a.store == nil || a.retentionLocked() || a.projects.busy.Get() || a.hosts.form.Get() != nil {
		return
	}
	schedule := a.retention.schedule.Get()
	if !schedule.Enabled || time.Now().Before(schedule.Next) {
		return
	}
	a.maintenanceBusy.Set(true)
	a.retention.message.Set(a.t("正在自动检查保留版本", "Checking retained versions automatically"))
	store, hosts := a.store, a.hosts.entries.Get()
	report := a.t("自动清理已移除 %d 个版本的材料，%d 个版本待核对。", "Automatic cleanup removed materials for %d versions. %d versions need verification.")
	saveError := a.t("无法保存自动检查时间，将稍后再试。", "Could not save the automatic cleanup schedule. The app will recheck later.")
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
		defer cancel()
		count, cleaned, pending, retry := runAutomaticCleanup(ctx, store, hosts)
		schedule.Last = time.Now()
		schedule.Next = schedule.Last.Add(24 * time.Hour)
		if retry {
			schedule.Next = schedule.Last.Add(15 * time.Minute)
		}
		saveCtx, stop := context.WithTimeout(a.ctx, 5*time.Second)
		defer stop()
		message := fmt.Sprintf(report, cleaned, pending)
		if count < 1 || store.SaveRetentionPolicy(saveCtx, count, schedule) != nil {
			message = saveError
			schedule.Next = time.Now().Add(15 * time.Minute)
		}
		tasks, _ := store.ReadReleaseTasks(saveCtx)
		mygo.RunOnMain(func() {
			a.retention.schedule.Set(schedule)
			for _, task := range tasks {
				a.replaceReleaseTask(task)
			}
			a.retention.message.Set(message)
			a.maintenanceBusy.Set(false)
		})
	}()
}

func runAutomaticCleanup(ctx context.Context, store *localstate.Store, hosts []localstate.Host) (count, cleaned, pending int, retry bool) {
	count, err := store.RetentionCount(ctx)
	if err != nil || count < 1 {
		return 0, 0, 0, true
	}
	versions, err := store.RetentionVersions(ctx)
	if err != nil {
		return count, 0, 0, true
	}
	for _, version := range versions {
		if ctx.Err() != nil {
			return count, cleaned, pending, true
		}
		if version.Rank <= count || !version.HasMaterials || version.Cleanup != "" {
			continue
		}
		switch cleanReleaseVersion(ctx, store, version, hosts) {
		case cleanupComplete:
			cleaned++
		case cleanupPending:
			pending++
		case cleanupRetry:
			retry = true
		}
	}
	return count, cleaned, pending, retry
}

func (a *App) automaticCleanupTimes() string {
	schedule := a.retention.schedule.Get()
	last := a.t("尚未检查", "No check yet")
	if !schedule.Last.IsZero() {
		last = schedule.Last.Local().Format(time.DateTime)
	}
	next := a.t("客户端空闲时检查", "When the app is idle")
	if !schedule.Next.IsZero() {
		next = schedule.Next.Local().Format(time.DateTime)
	}
	return fmt.Sprintf(a.t("最近检查 %s · 下次检查 %s", "Last check %s · Next check %s"), last, next)
}

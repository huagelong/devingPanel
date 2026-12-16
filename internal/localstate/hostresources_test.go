package localstate

import (
	"reflect"
	"testing"
	"time"
)

func TestResourceHistoryUpgradeAndWorkspace(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	host, err := store.AddHost(ctx, Host{Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.db.Execute(ctx, "ALTER TABLE host_resource_history DROP COLUMN sample"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Millisecond)
	if _, err = store.db.Execute(ctx, "INSERT INTO host_resource_history(host_id,source,collected_ms,run,sequence,cpu) VALUES(?,?,?,?,?,?)", host.ID, "source", now.Add(-time.Minute).UnixMilli(), "run", 0, 12.5); err != nil {
		t.Fatal(err)
	}
	prefs := Workspace{Width: 315, Collapsed: true, HostID: host.ID, ProjectID: 3, ContainerHostID: host.ID}
	if err = store.SaveWorkspace(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if got := store.Workspace(ctx); !reflect.DeepEqual(got, prefs) {
		t.Fatalf("workspace after restart: %+v", got)
	}
	sample := HostResourceSample{CollectedAt: now, CPUPercent: 22, MemoryPercent: 64, ReceiveBytesPerSecond: 90, TransmitBytesPerSecond: 40, Disk: &DiskRates{Read: 0, Write: 512}}
	if err = store.SaveHostResourceSample(ctx, host.ID, "source", "run", 1, sample); err != nil {
		t.Fatal(err)
	}
	points, err := store.HostResourceHistory(ctx, host.ID, "source", now.Add(-time.Hour), now)
	if err != nil || len(points) != 2 || points[0].Sample != nil || points[0].Percent != 12.5 {
		t.Fatalf("upgraded points: %+v %v", points, err)
	}
	got := points[1].Sample
	if got == nil || got.MemoryPercent != 64 || got.ReceiveBytesPerSecond != 90 || got.TransmitBytesPerSecond != 40 || got.Disk == nil || *got.Disk != *sample.Disk {
		t.Fatalf("sample: %+v", got)
	}
}

func TestHostCPUHistoryPreservesSamplingGaps(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	host, err := store.AddHost(ctx, Host{Name: "test host"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Millisecond)
	save := func(at time.Time, source, run string, sequence int64, cpu float64) {
		t.Helper()
		if err := store.SaveHostResourceSample(ctx, host.ID, source, run, sequence, HostResourceSample{CollectedAt: at, CPUPercent: cpu}); err != nil {
			t.Fatal(err)
		}
	}
	save(now.Add(-25*time.Hour), "source", "old", 1, 5)
	save(now.Add(-4*time.Minute), "source", "first", 1, 25)
	save(now.Add(-3*time.Minute), "new-address", "first", 2, 20)
	save(now.Add(-2*time.Minute), "source", "first", 3, 50.5)
	save(now, "source", "second", 1, 10)
	points, err := store.HostResourceHistory(ctx, host.ID, "source", now.Add(-26*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 3 || points[0].Sequence != 1 || points[1].Sequence != 3 ||
		points[1].Percent != 50.5 || points[2].Run != "second" || !points[2].CollectedAt.Equal(now) {
		t.Fatalf("unexpected history: %+v", points)
	}
}
func TestDockerWarningSurvivesConnectionRecovery(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	host, err := store.AddHost(ctx, Host{Name: "recovery"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for index, status := range []string{"docker-missing", "network"} {
		if err := store.SaveHostCheck(ctx, host.ID, "endpoint", status, start.Add(time.Duration(index)*time.Second), index == 0); err != nil {
			t.Fatal(err)
		}
	}
	count := 3
	sample := HostResourceSample{CollectedAt: start.Add(2 * time.Second), RunningContainers: &count}
	if err := store.SaveHostResourceSample(ctx, host.ID, "endpoint", "scan", 1, sample); err != nil {
		t.Fatal(err)
	}
	sample.CollectedAt = sample.CollectedAt.Add(time.Second)
	sample.RunningContainers = nil
	if err := store.SaveHostResourceSample(ctx, host.ID, "endpoint", "scan", 2, sample); err != nil {
		t.Fatal(err)
	}
	latest, err := store.HostSnapshot(ctx, host.ID, "endpoint")
	if err != nil || latest.Status != "docker-missing" || latest.ContainerCountCurrent || latest.RunningContainers == nil || *latest.RunningContainers != 3 {
		t.Fatalf("lost warning or reused stale sample: %+v, %v", latest, err)
	}
	if err := store.SaveHostCheck(ctx, host.ID, "endpoint", "ready", start.Add(5*time.Second), true); err != nil {
		t.Fatal(err)
	}
	latest, err = store.HostSnapshot(ctx, host.ID, "endpoint")
	if err != nil || latest.Status != "ready" {
		t.Fatalf("fresh check did not replace warning: %+v %v", latest, err)
	}
}

func TestHostSnapshotAfterRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	host, err := store.AddHost(ctx, Host{Name: "snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Truncate(time.Millisecond).Add(-48 * time.Hour)
	count := 0
	sample := HostResourceSample{CollectedAt: at, RunningContainers: &count, CPUPercent: 5}
	save := func(sample HostResourceSample) {
		t.Helper()
		if err := store.SaveHostResourceSample(ctx, host.ID, "original", "test", 0, sample); err != nil {
			t.Fatal(err)
		}
	}
	save(sample)
	snapshot, err := store.HostSnapshot(ctx, host.ID, "original")
	if err != nil || snapshot.Status != "online" || !snapshot.ConnectedAt.Equal(at) {
		t.Fatalf("legacy sample: %+v, %v", snapshot, err)
	}
	sample.RunningContainers = nil
	sample.CollectedAt = at.Add(time.Minute)
	save(sample)
	last := at.Add(2 * time.Minute)
	if err = store.SaveHostCheck(ctx, host.ID, "original", "network", at.Add(3*time.Minute), false); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveHostCheck(ctx, host.ID, "original", "ready", last, true); err != nil {
		t.Fatal(err)
	}
	store.Close()
	store, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	snapshot, err = store.HostSnapshot(ctx, host.ID, "original")
	if err != nil || snapshot.Status != "network" || !snapshot.ConnectedAt.Equal(last) || snapshot.RunningContainers == nil || *snapshot.RunningContainers != 0 {
		t.Fatalf("after reopen: %+v, %v", snapshot, err)
	}
	snapshot, err = store.HostSnapshot(ctx, host.ID, "changed")
	if err != nil || snapshot.Status != "" || !snapshot.ConnectedAt.IsZero() || snapshot.RunningContainers != nil {
		t.Fatalf("changed endpoint: %+v, %v", snapshot, err)
	}
}

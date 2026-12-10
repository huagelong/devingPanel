package localstate

import (
	"testing"
	"time"
)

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
	points, err := store.HostCPUHistory(ctx, host.ID, "source", now.Add(-26*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 3 || points[0].Sequence != 1 || points[1].Sequence != 3 ||
		points[1].Percent != 50.5 || points[2].Run != "second" || !points[2].CollectedAt.Equal(now) {
		t.Fatalf("unexpected history: %+v", points)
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

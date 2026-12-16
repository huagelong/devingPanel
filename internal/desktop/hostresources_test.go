package desktop

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestRunningContainerCount(t *testing.T) {
	for output, want := range map[string]int{
		"":                                    0,
		"paused\nrestarting\n":                0,
		"running\r\nexited\ncreated\nrunning": 2,
	} {
		if got := runningContainerCount([]byte(output), nil); got == nil || *got != want {
			t.Fatalf("expected %d running containers for %q", want, output)
		}
	}
	if runningContainerCount([]byte("running\n"), context.DeadlineExceeded) != nil {
		t.Fatal("partial results must not be counted after a failed query")
	}
}

func TestHostCollectionReschedulesAfterIntervalChange(t *testing.T) {
	directory := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		store, err := localstate.Open(ctx, directory)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		updates := make(chan int, 1)
		scans := 0
		go collectHostResources(ctx, store, localstate.DefaultHostCollectionSeconds, updates, func(map[string]time.Time) {
			scans++
		})
		synctest.Wait()
		if scans != 1 {
			t.Fatalf("startup scans = %d, want 1", scans)
		}
		updates <- 10
		synctest.Wait()
		time.Sleep(9 * time.Second)
		synctest.Wait()
		if scans != 1 {
			t.Fatalf("scanned before the new interval: %d", scans)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if scans != 2 {
			t.Fatalf("scans after the new interval = %d, want 2", scans)
		}
		cancel()
		synctest.Wait()
	})
}

func TestParseHostResources(t *testing.T) {
	sample, err := parseHostResources("100 100000000 75000000 2000 3000 50 10\n102 100000400 75000300 2400 3600 54 12\n8000 6000\n81")
	if err != nil {
		t.Fatal(err)
	}
	if sample.CPUPercent != 25 || sample.MemoryPercent != 25 || sample.RootDiskPercent != 81 ||
		sample.ReceiveBytesPerSecond != 200 || sample.TransmitBytesPerSecond != 300 || sample.Disk == nil || sample.Disk.Read != 1024 || sample.Disk.Write != 512 {
		t.Fatalf("unexpected sample: %+v", sample)
	}
	if _, err := parseHostResources("100 100000000 75000000 2000 3000 - -\n102 100000400 75000300 1000 3600 - -\n8000 6000\n81"); err == nil {
		t.Fatal("expected reset network counters to be rejected")
	}
	for _, counters := range []string{"- -", "10 2", "20 0"} {
		sample, err := parseHostResources("100 100 75 2000 3000 20 2\n102 500 375 2400 3600 " + counters + "\n8000 6000\n81")
		if err != nil || sample.Disk != nil || sample.CPUPercent != 25 {
			t.Fatalf("invalid disk fallback: %+v %v", sample, err)
		}
	}
}

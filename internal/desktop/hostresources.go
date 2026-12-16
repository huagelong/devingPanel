package desktop

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"golang.org/x/crypto/ssh"
	"maps"
	"slices"
)

// Both readings use the same SSH session and the remote monotonic uptime.
const hostResourceCommand = `set -e
snapshot() {
  awk 'NR == 1 { print $1 }' /proc/uptime
  awk '$1 == "cpu" {
    printf "%.0f %.0f\n", $2+$3+$4+$5+$6+$7+$8+$9, $5+$6
    exit
  }' /proc/stat
  awk -F: 'NR > 2 {
    name=$1; gsub(/[[:space:]]/, "", name)
    if (name != "lo") {
      fields=$2; sub(/^[[:space:]]+/, "", fields)
      split(fields, n, /[[:space:]]+/); rx+=n[1]; tx+=n[9]
    }
  } END { printf "%.0f %.0f\n", rx, tx }' /proc/net/dev
  if [ -r /proc/diskstats ] && [ -d /sys/block ]; then
    awk -v disks="$(ls /sys/block)" 'BEGIN { split(disks,list); for (i in list) whole[list[i]]=1 }
    NF >= 14 && ($3 in whole) && $3 !~ /^(loop|ram|zram|dm-|md[0-9]|sr[0-9])/ {
      devices++; reads+=$6; writes+=$10
    } END { if (devices) printf "%.0f %.0f\n", reads, writes; else print "- -" }' /proc/diskstats
  else
    echo '- -'
  fi
}
snapshot
sleep 1
snapshot
awk '/^MemTotal:/ {total=$2} /^MemAvailable:/ {available=$2} END {
  if (!total || available == "") exit 1
  print total, available
}' /proc/meminfo
LC_ALL=C df -Pk / | awk 'NR == 2 {sub(/%$/, "", $5); print $5}'
`

func collectHostResources(ctx context.Context, store *localstate.Store, seconds int, updates <-chan int, scanComplete func(map[string]time.Time)) {
	scheduleHostSamples(ctx, store.Hosts, seconds, updates, scanComplete, func(host localstate.Host, run string, sequence int64) error {
		request, cancel := context.WithTimeout(ctx, 10*time.Second)
		sample, status := readHostResources(request, store, host)
		cancel()
		writeCtx, finish := context.WithTimeout(ctx, 5*time.Second)
		defer finish()
		if status != "" {
			return saveObservation(writeCtx, store, host, status, time.Now())
		}
		return store.SaveHostResourceSample(writeCtx, host.ID, hostResourceSource(host), run, sequence, sample)
	})
}

func scheduleHostSamples(ctx context.Context, list func(context.Context) ([]localstate.Host, error), seconds int, updates <-chan int, scanComplete func(map[string]time.Time), sample func(localstate.Host, string, int64) error) {
	ticker := time.NewTicker(time.Duration(seconds) * time.Second)
	defer ticker.Stop()
	flush := time.NewTicker(2 * time.Second)
	defer flush.Stop()
	run := rand.Text()
	var sequence int64
	type outcome struct {
		host localstate.Host
		err  error
	}
	completed := make(chan outcome, 16)
	active := map[int64]bool{}
	failures := map[string]time.Time{}
	var pending []int64
	queued := map[int64]localstate.Host{}
	dirty := false
	publish := func() {
		if dirty && scanComplete != nil && ctx.Err() == nil {
			scanComplete(maps.Clone(failures))
		}
		dirty = false
	}
	enqueue := func() {
		readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		hosts, err := list(readCtx)
		cancel()
		dirty = true
		if err != nil {
			failures[""] = time.Now()
			pending = nil
			clear(queued)
			return
		}
		delete(failures, "")
		sequence++
		current := make(map[int64]localstate.Host, len(hosts))
		for _, host := range hosts {
			if host.Fingerprint == "" || active[host.ID] {
				continue
			}
			if _, waiting := queued[host.ID]; !waiting {
				pending = append(pending, host.ID)
			}
			current[host.ID] = host
		}
		queued = current
	}
	enqueue()
	for ctx.Err() == nil {
		for len(pending) > 0 && len(active) < cap(completed) {
			id := pending[0]
			pending = pending[1:]
			host, ok := queued[id]
			if !ok {
				continue
			}
			delete(queued, id)
			active[id] = true
			go func(run string, sequence int64) { completed <- outcome{host, sample(host, run, sequence)} }(run, sequence)
		}
		if len(active) == 0 {
			publish()
		}
		select {
		case <-ctx.Done():
			return
		case seconds := <-updates:
			ticker.Reset(time.Duration(seconds) * time.Second)
			run = rand.Text()
		case <-ticker.C:
			enqueue()
		case <-flush.C:
			publish()
		case result := <-completed:
			delete(active, result.host.ID)
			source := hostResourceSource(result.host)
			if result.err != nil {
				failures[source] = time.Now()
			} else {
				delete(failures, source)
			}
			dirty = true
		}
	}
}

func hostResourceSource(host localstate.Host) string {
	host.Name, host.Group, host.Note = "", "", ""
	return hostSourceDigest(host)
}

func hostSourceDigest(host localstate.Host) string {
	data, _ := json.Marshal(host)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func readHostResources(ctx context.Context, store *localstate.Store, host localstate.Host) (localstate.HostResourceSample, hostcheck.Status) {
	auth, err := hostAuth(host, "", hostKey{})
	if err != nil {
		return localstate.HostResourceSample{}, hostcheck.InvalidCredential
	}
	client, disconnect, status, err := connectSSHHost(ctx, store, host, host.Fingerprint, auth)
	if err != nil || client == nil {
		if status == "" {
			status = hostcheck.SSHFailed
		}
		return localstate.HostResourceSample{}, status
	}
	defer disconnect()
	sample, err := sampleSSHResources(client)
	if err != nil {
		return sample, "sample-failed"
	}
	return sample, ""
}

func sampleSSHResources(client *ssh.Client) (localstate.HostResourceSample, error) {
	output, err := remoteCommand(client, "sh", "-c", hostResourceCommand)
	if err != nil {
		return localstate.HostResourceSample{}, err
	}
	sample, err := parseHostResources(string(output))
	if err == nil {
		sample.RunningContainers = runningContainerCount(remoteCommand(client, "docker", "container", "ls", "--format", "{{.State}}"))
	}
	return sample, err
}

func runningContainerCount(output []byte, err error) *int {
	if err != nil {
		return nil
	}
	count := 0
	for state := range strings.Lines(string(output)) {
		if strings.TrimSpace(state) == "running" {
			count++
		}
	}
	return &count
}

func parseHostResources(output string) (localstate.HostResourceSample, error) {
	fields := strings.Fields(output)
	if len(fields) != 17 {
		return localstate.HostResourceSample{}, errors.New("invalid host resource output")
	}
	sectors := []string{fields[5], fields[6], fields[12], fields[13]}
	fields = append(append(fields[:5], fields[7:12]...), fields[14:]...)
	var values [13]float64
	for i, field := range fields {
		number, err := strconv.ParseFloat(field, 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 {
			return localstate.HostResourceSample{}, errors.New("invalid host resource value")
		}
		values[i] = number
	}
	elapsed := values[5] - values[0]
	totalCPU, idleCPU := values[6]-values[1], values[7]-values[2]
	rx, tx := values[8]-values[3], values[9]-values[4]
	if elapsed <= 0 || totalCPU <= 0 || idleCPU < 0 || idleCPU > totalCPU || rx < 0 || tx < 0 ||
		values[10] == 0 || values[11] > values[10] {
		return localstate.HostResourceSample{}, errors.New("inconsistent host resource counters")
	}
	sample := localstate.HostResourceSample{
		CollectedAt: time.Now(), CPUPercent: 100 * (1 - idleCPU/totalCPU),
		MemoryPercent: 100 * (1 - values[11]/values[10]), RootDiskPercent: values[12],
		MemoryUsedKiB: values[10] - values[11], MemoryTotalKiB: values[10],
		ReceiveBytesPerSecond: rx / elapsed, TransmitBytesPerSecond: tx / elapsed,
	}
	var counts [4]uint64
	for index, field := range sectors {
		count, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return sample, nil
		}
		counts[index] = count
	}
	if counts[2] >= counts[0] && counts[3] >= counts[1] {
		sample.Disk = &localstate.DiskRates{Read: float64(counts[2]-counts[0]) * 512 / elapsed, Write: float64(counts[3]-counts[1]) * 512 / elapsed}
	}
	return sample, nil
}

// 列表刷新复用同一条已验证的 SSH 连接，完成后只更新对应主机。
func (a *App) refreshHostRow(host localstate.Host) {
	if a.store == nil || a.hosts.refreshing.Peek()[host.ID] {
		return
	}
	busy := maps.Clone(a.hosts.refreshing.Peek())
	busy[host.ID] = true
	a.hosts.refreshing.Set(busy)
	store := a.store
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		defer cancel()
		observation := hostObservation{host: host}
		auth, err := hostAuth(host, "", hostKey{})
		if err != nil {
			observation.message = hostCredentialError(host.Auth)
		} else {
			client, disconnect, status, err := connectSSHHost(ctx, store, host, host.Fingerprint, auth)
			observation.result.Status = status
			if err != nil {
				var fingerprint *hostcheck.FingerprintRequired
				observation.fingerprint = errors.As(err, &fingerprint)
				if !observation.fingerprint {
					observation.message = "connection"
				}
			} else if client != nil {
				defer disconnect()
				observation.result = hostcheck.InspectDocker(client)
				sample, err := sampleSSHResources(client)
				if err == nil {
					if store.SaveHostResourceSample(ctx, host.ID, hostResourceSource(host), rand.Text(), 0, sample) != nil {
						observation.message = "storage-failed"
					}
				} else {
					observation.message = "sample-failed"
				}
			}
		}
		observation.checkedAt = time.Now()
		status := observation.result.Status
		if observation.message == "sample-failed" && status == hostcheck.Ready {
			if saveObservation(a.ctx, store, host, status, observation.checkedAt) != nil {
				observation.message = "storage-failed"
			}
			status = "sample-failed"
		}
		if saveObservation(a.ctx, store, host, status, observation.checkedAt) != nil {
			observation.message = "storage-failed"
		}
		mygo.RunOnMain(func() {
			busy := maps.Clone(a.hosts.refreshing.Peek())
			delete(busy, host.ID)
			a.hosts.refreshing.Set(busy)
			if !slices.Contains(a.hosts.entries.Peek(), host) {
				return
			}
			checks := maps.Clone(a.hosts.checks.Peek())
			checks[host.ID] = observation
			a.hosts.checks.Set(checks)
			a.resourceScanGeneration.Set(a.resourceScanGeneration.Peek() + 1)
		})
	}()
}

func saveObservation(ctx context.Context, store *localstate.Store, host localstate.Host, status hostcheck.Status, at time.Time) error {
	if status == "" {
		status = hostcheck.SSHFailed
	}
	return store.SaveHostCheck(ctx, host.ID, hostResourceSource(host), string(status), at, hostSSHReady(status))
}

func snapshotOnline(sample localstate.HostSnapshot) bool {
	return sample.Status == "online" || sample.Status == "" && !sample.CollectedAt.IsZero() || hostSSHReady(hostcheck.Status(sample.Status))
}

func (a *App) snapshotBadge(sample localstate.HostSnapshot) {
	label, color := a.t("尚未检测", "Not checked"), s.Palette.Text
	switch {
	case sample.Status == "storage-failed" || sample.Status == "sample-failed":
		label, color = a.hostErrorLabel(sample.Status), s.Palette.Warning
	case sample.Status == string(hostcheck.DockerMissing):
		label, color = a.t("Docker 未安装", "Docker not installed"), s.Palette.Warning
	case sample.Status == string(hostcheck.ComposeIncompatible):
		label, color = a.t("API 不兼容", "API mismatch"), s.Palette.Warning
	case snapshotOnline(sample):
		label, color = a.t("在线", "Online"), s.Palette.Success
	case sample.Status != "":
		label, color = a.t("连接失败", "Connection failed"), s.Palette.Danger
	}
	ui.Text(label).Style(s.TextColor(color), pageMotion)
}

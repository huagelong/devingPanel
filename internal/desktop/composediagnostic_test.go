package desktop

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestComposeFailureLogKeepsHostAndExitDetails(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{Host: "web-1", Phase: "deploying", Result: "running"})
	if err != nil {
		t.Fatal(err)
	}
	report := composeDiagnostic{Step: "up", Exit: 1, redactor: strings.NewReplacer("private-value", "[redacted]")}
	report.classify("Bind for 0.0.0.0:8080 failed: port is already allocated\nprivate-value")
	report.readStatus([]byte(`[{"Service":"api","Name":"shop-api-1","State":"exited","ExitCode":42,"Command":"private-value"},{"Service":"db","State":"running","Health":"healthy"}]`))
	report.save(ctx, store, &task, nil)
	task.Result = "failed"
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	history, err := store.ReadReleaseDetails(ctx, task.ID)
	if err != nil || len(history) != 1 || history[0].ComposeFailure == "" || history[0].ComposeFailure != task.ComposeFailure {
		t.Fatalf("missing diagnostics after reloading the release: %v", err)
	}
	lines, err := readReleaseLogLines(ctx, store, []localstate.ReleaseTask{task})
	if err != nil {
		t.Fatal(err)
	}
	text := New(ctx).releaseLogText(lines)
	for _, want := range []string{"docker compose up", "命令退出码 1", "服务 api", "容器 shop-api-1", "容器退出码 42", "端口 8080", "web-1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in failure log: %s", want, text)
		}
	}
	for _, line := range lines {
		if strings.Contains(line.Result, "private-value") || strings.Contains(line.Result, "\"db\"") {
			t.Fatal("unrelated container or raw output persisted")
		}
	}
	app := New(ctx)
	app.english.Set(true)
	if text := app.releaseLogText(lines); !strings.Contains(text, "Host port 8080 is in use") || !strings.Contains(text, "container exit code 42") {
		t.Fatal(text)
	}
}

func TestComposeOutputMasksValuesBeforePersistence(t *testing.T) {
	model := []byte(`{"services":{"api":{"environment":{"DB":"hidden-database"}}}}`)
	report := composeDiagnostic{redactor: composeRedactor(model, map[string]string{"VALUE": "stored-value"}, []projectconfig.Build{{Args: map[string]string{"INPUT": "private-build-arg"}}})}
	output := report.excerpt("failed: hidden-database stored-value private-build-arg\nAuthorization: Bearer hidden-header\nDB_USER=hidden-user\n\x1b[31mstartup failed\x1b[0m", 10)
	for _, banned := range []string{"hidden-", "stored-value", "private-build-arg", "\x1b"} {
		if strings.Contains(output, banned) {
			t.Fatal("unsafe field in output")
		}
	}
	if !strings.Contains(output, "startup failed") || !strings.Contains(output, "[redacted]") {
		t.Fatal("missing redacted error")
	}
}

func TestComposeFailureKeepsBothCommandErrors(t *testing.T) {
	report := composeDiagnostic{redactor: strings.NewReplacer()}
	identifier := strings.Repeat("ab", 32)
	report.classify("Error response from daemon: failed to create endpoint demo (" + identifier + "): plugin unavailable\nDB_USER=hidden-user")
	report.readStatus([]byte("unexpected response"))
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, full := range []bool{false, true} {
		text := New(t.Context()).composeDiagnosticText(string(data), full)
		if !strings.Contains(text, "plugin unavailable") || !strings.Contains(text, "docker compose ps") || !strings.Contains(text, "JSON") || strings.Contains(text, identifier) || strings.Contains(text, "hidden-user") {
			t.Fatal(text)
		}
	}
}

func TestComposeOutputPreservesContainerIDsAndMasksSecrets(t *testing.T) {
	containerID := strings.Repeat("a1b2c3d4", 8)
	opaqueSecret := strings.Repeat("Zx9_", 12)
	report := composeDiagnostic{redactor: strings.NewReplacer()}
	line := fmt.Sprintf(
		"Error response from daemon: Conflict. The container name \"/devinggo-app\" is already in use by container %q. You have to remove (or rename) that container to be able to reuse that name.\nNo such container: %s\nfailed with container %s and payload %s\ncontainer '%s' exited",
		containerID, containerID, containerID, opaqueSecret, containerID,
	)
	output := report.excerpt(line, 10)
	if strings.Count(output, containerID) != 4 {
		t.Fatalf("expected all 4 container IDs preserved, got: %s", output)
	}
	if strings.Contains(output, opaqueSecret) || !strings.Contains(output, "[redacted]") {
		t.Fatalf("expected opaque secret to be redacted, got: %s", output)
	}

	// A 64-hex value that is explicitly configured as an environment secret must still be masked.
	model := []byte(fmt.Sprintf(`{"services":{"api":{"environment":{"KEY":%q}}}}`, containerID))
	secretReport := composeDiagnostic{redactor: composeRedactor(model, nil, nil)}
	masked := secretReport.excerpt(fmt.Sprintf("by container %q", containerID), 10)
	if strings.Contains(masked, containerID) || !strings.Contains(masked, "[redacted]") {
		t.Fatalf("configured secret matching container ID format must stay redacted, got: %s", masked)
	}
}

func TestReleaseFailureSummaryWrapsWithinViewport(t *testing.T) {
	containerID := strings.Repeat("0123456789abcdef", 4)
	report := composeDiagnostic{Step: "up", Exit: 1, redactor: strings.NewReplacer()}
	report.classify(fmt.Sprintf("Error response from daemon: Conflict. The container name \"/devinggo-app\" is already in use by container %q. You have to remove (or rename) that container to be able to reuse that name.", containerID))
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	task := localstate.ReleaseTask{Result: "failed", Phase: "deploying", ComposeFailure: string(encoded)}
	for _, width := range []float32{390, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			panel := ui.NewTester(func() { app.releaseFailureSummary(task) }, width, 400)
			defer panel.Close()
			texts := panel.Texts()
			if len(texts) == 0 {
				t.Fatal("expected failure summary text")
			}
			text := strings.Join(texts, "\n")
			if !strings.Contains(text, "/devinggo-app") || !strings.Contains(text, containerID) {
				t.Fatalf("missing expected conflict text: %s", text)
			}
			for _, label := range texts {
				rect, ok := panel.Find(label)
				if !ok {
					t.Fatalf("could not locate rendered text bounds for %q", label)
				}
				if rect.X+rect.W > width+1 {
					t.Fatalf("failure summary overflows viewport (%v > %v): %q", rect.X+rect.W, width, label)
				}
			}
		})
	}
}

func TestComposeFailureExplainsAPIMismatch(t *testing.T) {
	message := "Error response from daemon: client version 1.53 is too new. Maximum supported API version is 1.41"
	report := composeDiagnostic{Step: "up", redactor: strings.NewReplacer(), StatusError: message}
	report.classify("unable to get image 'example:test': " + message)
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	text := New(t.Context()).composeDiagnosticText(string(data), false)
	if !strings.Contains(text, "Docker API 版本不兼容") || !strings.Contains(text, "1.53") || !strings.Contains(text, "1.41") || !strings.Contains(text, "升级 Docker") {
		t.Fatal(text)
	}
}

func TestComposeStatusAcceptsTextExitCode(t *testing.T) {
	var report composeDiagnostic
	report.readStatus([]byte(`[{"Service":"api","State":"exited","ExitCode":"42"}]`))
	if len(report.Containers) != 1 || report.Containers[0].Exit == nil || *report.Containers[0].Exit != 42 {
		t.Fatalf("missing exit code: %+v", report)
	}
}

func TestComposeReasonOnlyStoresRecognizedFields(t *testing.T) {
	for _, test := range []struct {
		stderr, reason string
		port           int
	}{
		{"listen tcp 0.0.0.0:8081: bind: address already in use", "port", 8081},
		{"Bind for [::]:9090 failed: port is already allocated", "port", 9090},
		{"bind source path does not exist", "mount", 0},
		{"permission denied", "permission", 0},
		{"container name /shop is already in use", "name", 0},
		{"no space left on device", "disk", 0},
		{"dependency failed to start: container api is unhealthy", "health", 0},
		{"unknown message", "", 0},
	} {
		var report composeDiagnostic
		report.classify(test.stderr + "\nprivate-value")
		if report.Reason != test.reason || report.Port != test.port {
			t.Errorf("unexpected classification for %s: %+v", test.stderr, report)
		}
	}
}

func TestComposeDiagnosticsMatchHealthToCorrectContainer(t *testing.T) {
	var report composeDiagnostic
	report.readStatus([]byte(`{"ID":"aaaaaaaaaaaa","Service":"worker","State":"exited","ExitCode":137}
{"ID":"bbbbbbbbbbbb","Service":"api","State":"running","Health":"unhealthy","ExitCode":0}`))
	report.applyInspection([]byte(strings.Repeat("b", 64) + " false 4 1 1 7\n" + strings.Repeat("a", 64) + " true\n"))
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	text := New(t.Context()).composeFailureText(string(data))
	if !strings.Contains(text, "服务 worker · 状态 exited · 容器退出码 137 · 内存不足") || !strings.Contains(text, "服务 api · 状态 running · 健康检查 unhealthy · 连续失败 4 次 · 最近探测退出码 7") {
		t.Fatal(text)
	}
}

func TestComposeExitDiagnosticDocker(t *testing.T) {
	if os.Getenv("PANEL_DOCKER_TEST") != "1" {
		t.Skip("requires a local Docker engine and debian:13-slim")
	}
	project := "panel-check-" + strings.ToLower(rand.Text())
	file := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(file, []byte(`services:
  api:
    image: debian:13-slim
    network_mode: none
    command: ["sh", "-c", "echo startup-failed >&2; echo sample-argument; exit 42"]
`), 0600); err != nil {
		t.Fatal(err)
	}
	compose := func(args ...string) *exec.Cmd {
		return exec.Command("docker", append([]string{"compose", "-p", project, "-f", file}, args...)...)
	}
	t.Cleanup(func() {
		if output, err := compose("down").CombinedOutput(); err != nil {
			t.Errorf("cleanup: %s %v", output, err)
		}
	})
	if output, err := compose("up", "-d", "--no-build", "--pull", "never", "--wait", "--wait-timeout", "10").CombinedOutput(); err == nil {
		t.Fatalf("expected nonzero exit: %s", output)
	}
	data, err := compose("ps", "--all", "--format", "json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var report composeDiagnostic
	report.readStatus(data)
	if len(report.Containers) != 1 || report.Containers[0].Service != "api" || report.Containers[0].State != "exited" || report.Containers[0].Exit == nil || *report.Containers[0].Exit != 42 {
		t.Fatalf("missing actual container failure: %+v", report)
	}
	fallback := composeDiagnostic{StatusError: "invalid JSON", redactor: strings.NewReplacer("sample-argument", "[redacted]")}
	run := func(args ...string) ([]byte, error) {
		return exec.CommandContext(t.Context(), args[0], args[1:]...).CombinedOutput()
	}
	fallback.collectProjectLogs(project, filepath.Dir(file), run)
	if len(fallback.Containers) != 1 || fallback.Containers[0].Service != "api" || !strings.Contains(fallback.Containers[0].Log, "startup-failed") || strings.Contains(fallback.Containers[0].Log, "sample-argument") {
		t.Fatalf("no usable container log after ps failed: %+v", fallback)
	}
	wrongDirectory := composeDiagnostic{redactor: strings.NewReplacer()}
	wrongDirectory.collectProjectLogs(project, filepath.Join(filepath.Dir(file), "other"), run)
	if len(wrongDirectory.Containers) != 0 {
		t.Fatal("logs from another deployment directory")
	}
	if err := os.WriteFile(file, []byte(`services:
  api:
    image: debian:13-slim
    network_mode: none
    command: ["sleep", "30"]
    healthcheck:
      test: ["CMD-SHELL", "exit 7"]
      interval: 1s
      timeout: 1s
      retries: 1
`), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := compose("up", "-d", "--no-build", "--pull", "never", "--wait", "--wait-timeout", "10").CombinedOutput(); err == nil {
		t.Fatalf("expected unhealthy service: %s", output)
	}
	data, err = compose("ps", "--all", "--format", "json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var unhealthy composeDiagnostic
	unhealthy.readStatus(data)
	if len(unhealthy.Containers) != 1 || unhealthy.Containers[0].Health != "unhealthy" {
		t.Fatalf("unexpected status: %+v", unhealthy)
	}
	probe, err := exec.CommandContext(t.Context(), "docker", "container", "inspect", "--format", inspectProbe, "--", unhealthy.Containers[0].id).Output()
	if err != nil {
		t.Fatal(err)
	}
	unhealthy.applyInspection(probe)
	row := unhealthy.Containers[0]
	if row.Failures < 1 || row.ProbeExit == nil || *row.ProbeExit != 7 || row.Exit != nil {
		t.Fatalf("wrong probe result: %+v", row)
	}
}

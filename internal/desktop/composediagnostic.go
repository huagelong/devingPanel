package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

type composeDiagnostic struct {
	API                       hostcheck.ComposeAPI `json:",omitzero"`
	redactor                  *strings.Replacer
	CommandError, StatusError string `json:",omitempty"`
	Step, Reason              string
	Port, Exit                int
	Containers                []containerDiagnostic
}

type containerDiagnostic struct {
	Log                          string `json:",omitempty"`
	LogUnavailable               bool   `json:",omitempty"`
	id                           string
	Service, Name, State, Health string
	Exit                         *int
	OOMKilled                    bool
	ProbeExit                    *int
	Failures                     int
}

var composeObjectName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`)
var composeContainerID = regexp.MustCompile(`^(?:[0-9a-f]{12}|[0-9a-f]{64})$`)
var publishedPort = regexp.MustCompile(`(?:bind for |listen (?:tcp|udp) |host port for |bind host port for |exposing port (?:tcp|udp) )(?:\[[0-9a-f:]+\]|[0-9.]*):([0-9]{1,5})\b`)

func (report *composeDiagnostic) classify(stderr string) {
	report.API = hostcheck.ParseAPIMismatch(stderr)
	report.CommandError = report.excerpt(stderr, 4)
	message := strings.ToLower(stderr)
	switch {
	case strings.Contains(message, "port is already allocated"), strings.Contains(message, "address already in use"):
		report.Reason = "port"
		if match := publishedPort.FindStringSubmatch(message); match != nil {
			if port, err := strconv.ParseUint(match[1], 10, 16); err == nil {
				report.Port = int(port)
			}
		}
	case strings.Contains(message, "non-overlapping ipv4 address pool"):
		report.Reason = "network"
	case strings.Contains(message, "no space left on device"):
		report.Reason = "disk"
	case strings.Contains(message, "permission denied"), strings.Contains(message, "operation not permitted"):
		report.Reason = "permission"
	case strings.Contains(message, "container name") && strings.Contains(message, "already in use"):
		report.Reason = "name"
	case strings.Contains(message, "bind source path does not exist"), strings.Contains(message, "invalid mount config"), strings.Contains(message, "error mounting"):
		report.Reason = "mount"
	case strings.Contains(message, "no such image"), strings.Contains(message, "image not found"):
		report.Reason = "image"
	case strings.Contains(message, "exec format error"):
		report.Reason = "architecture"
	case strings.Contains(message, "executable file not found"):
		report.Reason = "executable"
	case strings.Contains(message, "unhealthy"):
		report.Reason = "health"
	case strings.Contains(message, "timed out"), strings.Contains(message, "timeout waiting"), strings.Contains(message, "deadline exceeded"):
		report.Reason = "timeout"
	}
}

func (report *composeDiagnostic) readStatus(data []byte) {
	containers, err := decodeComposeContainers(data)
	if err != nil {
		report.StatusError = "invalid JSON"
		var syntax *json.SyntaxError
		var mismatch *json.UnmarshalTypeError
		if errors.As(err, &syntax) {
			report.StatusError = fmt.Sprintf("invalid JSON (byte %d)", syntax.Offset)
		} else if errors.As(err, &mismatch) {
			report.StatusError = fmt.Sprintf("JSON field %s: expected %s, got %s", mismatch.Field, mismatch.Type, mismatch.Value)
		}
		if report.Reason == "" {
			report.Reason = "status-unavailable"
		}
		return
	}
	if len(containers) == 0 && report.Reason == "" {
		report.Reason = "no-containers"
	}
	for _, container := range containers {
		if !composeObjectName.MatchString(container.Service) {
			continue
		}
		row := containerDiagnostic{Service: container.Service, id: container.ID}
		if name := strings.TrimPrefix(container.Name, "/"); composeObjectName.MatchString(name) {
			row.Name = name
		}
		switch container.State {
		case "exited", "dead", "restarting":
			if code, err := strconv.Atoi(strings.Trim(string(container.ExitCode), `"`)); err == nil {
				row.Exit = &code
			}
		case "running", "created", "paused", "removing":
		default:
			continue
		}
		row.State = container.State
		switch container.Health {
		case "healthy", "starting", "unhealthy":
			row.Health = container.Health
		}
		if row.State == "running" && (row.Health == "healthy" || row.Health == "") {
			continue
		}
		report.Containers = append(report.Containers, row)
	}
}

const inspectProbe = `{{.Id}} {{.State.OOMKilled}} {{with index .State "Health"}}{{.FailingStreak}} {{range .Log}}{{.ExitCode}} {{end}}{{end}}`

func (report *composeDiagnostic) inspect(ctx context.Context, client *ssh.Client) {
	var ids []string
	for _, row := range report.Containers {
		if composeContainerID.MatchString(row.id) {
			ids = append(ids, row.id)
		}
	}
	if len(ids) == 0 || ctx.Err() != nil {
		return
	}
	args := append([]string{"docker", "container", "inspect", "--format", inspectProbe, "--"}, ids...)
	data, err := remoteCommand(client, args...)
	if err == nil {
		report.applyInspection(data)
	}
}

func (report *composeDiagnostic) applyInspection(data []byte) {
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || len(fields[0]) != 64 || !composeContainerID.MatchString(fields[0]) {
			continue
		}
		for index := range report.Containers {
			row := &report.Containers[index]
			if !composeContainerID.MatchString(row.id) || !strings.HasPrefix(fields[0], row.id) {
				continue
			}
			row.OOMKilled = fields[1] == "true"
			if len(fields) >= 3 {
				row.Failures, _ = strconv.Atoi(fields[2])
			}
			if len(fields) >= 4 {
				if code, err := strconv.Atoi(fields[len(fields)-1]); err == nil {
					row.ProbeExit = &code
				}
			}
		}
	}
}

func (report *composeDiagnostic) save(ctx context.Context, store *localstate.Store, task *localstate.ReleaseTask, err error) {
	var exit *ssh.ExitError
	switch {
	case errors.Is(err, errReleaseComposeCleanup):
		report.Step = "cleanup"
	case errors.As(err, &exit):
		report.Exit = exit.ExitStatus()
	case ctx.Err() != nil:
		report.Reason = "interrupted"
	case err != nil:
		report.Reason = "connection"
	}
	data, encodeErr := json.Marshal(report)
	task.ComposeFailure = string(data)
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if encodeErr != nil || store.AppendComposeFailure(save, task.ID, task.ComposeFailure) != nil {
		log.Printf("could not persist Compose diagnostics for task %d", task.ID)
	}
}

func (report *composeDiagnostic) captureStatus(ctx context.Context, client *ssh.Client, compose []string) []byte {
	if ctx.Err() != nil {
		return nil
	}
	status := composeDiagnostic{Step: "ps", redactor: report.redactor}
	data, err := runRemoteCommand(client, &status, append(slices.Clone(compose), "ps", "--all", "--format", "json")...)
	if err != nil {
		report.StatusError = status.CommandError
		if report.API.Maximum == "" {
			report.API = status.API
		}
		if report.StatusError == "" {
			report.StatusError = report.excerpt(err.Error(), 1)
		}
		if report.Reason == "" {
			report.Reason = "status-unavailable"
		}
		data = nil
	} else {
		report.readStatus(data)
	}
	report.collectContainerLogs(ctx, client, compose)
	report.inspect(ctx, client)
	return data
}

func (a *App) composeFailureText(raw string) string {
	return a.composeDiagnosticText(raw, true)
}

func (report composeDiagnostic) apiMismatch() hostcheck.ComposeAPI {
	if report.API.Maximum != "" {
		return report.API
	}
	return hostcheck.ParseAPIMismatch(report.CommandError + "\n" + report.StatusError)
}

func (report composeDiagnostic) lastCommandError() string {
	var message string
	for line := range strings.SplitSeq(report.CommandError, "\n") {
		if line != "" && line != "[redacted]" {
			message = line
		}
	}
	return message
}

func (a *App) composeDiagnosticText(raw string, full bool) string {
	var report composeDiagnostic
	if json.Unmarshal([]byte(raw), &report) != nil {
		return a.t("无法读取容器诊断记录。", "Could not read container diagnostics.")
	}
	step := "docker compose up --wait"
	switch report.Step {
	case "cleanup":
		step = a.t("启动前清理旧网络", "Pre-start network cleanup")
	case "rollback":
		step = a.t("回滚", "Rollback") + " · " + step
	case "verify":
		step = a.t("核对容器状态和镜像", "Verify container state and image")
	case "ps":
		step = "docker compose ps"
	}
	if report.Exit > 0 {
		step += fmt.Sprintf(a.t(" · 命令退出码 %d", " · command exit code %d"), report.Exit)
	}
	reason := a.composeReason(report)
	if api := report.apiMismatch(); api.Maximum != "" {
		reason = a.dockerCheckLabel(hostcheck.ComposeIncompatible, api)
		if !full && hostcheck.ParseAPIMismatch(report.CommandError).Maximum != "" {
			return step + "\n" + reason
		}
	}
	return a.composeDiagnosticLines(report, step, reason, full)
}

func (a *App) composeReason(report composeDiagnostic) string {
	var reason string
	switch report.Reason {
	case "port":
		reason = a.t("宿主机端口已被占用，请检查端口映射。", "Host port already in use. Check port mappings.")
		if report.Port != 0 {
			reason = fmt.Sprintf(a.t("宿主机端口 %d 已被占用，请检查端口映射。", "Host port %d is in use. Check port mappings."), report.Port)
		}
	case "network":
		reason = a.t("Docker 无法分配新的网络地址段。", "Docker could not allocate a new subnet.")
	case "disk":
		reason = a.t("磁盘空间不足，请检查主机磁盘。", "No space left on the host. Check disk usage.")
	case "permission":
		reason = a.t("权限不足，请检查 Docker 和挂载目录权限。", "Permission denied. Check Docker and mount permissions.")
	case "name":
		reason = a.t("容器名已被占用，请检查同名容器。", "Container name already in use. Check existing containers.")
	case "mount":
		reason = a.t("挂载失败，请检查远端路径是否存在及文件类型是否匹配。", "Mount failed. Check remote paths and file types.")
	case "image":
		reason = a.t("远端找不到镜像，请核对镜像名和标签。", "Remote image missing. Check image names and tags.")
	case "architecture":
		reason = a.t("可执行文件格式错误，请核对镜像架构和启动脚本。", "Invalid executable format. Check image architecture and startup scripts.")
	case "executable":
		reason = a.t("找不到启动程序，请检查镜像入口和启动命令。", "Executable not found. Check the image entrypoint and command.")
	case "health":
		reason = a.t("健康检查未通过，请核对探测命令和服务监听端口。", "Health check failed. Check the probe and service port.")
	case "timeout":
		reason = a.t("等待超时，请检查服务启动耗时和依赖状态。", "Wait timed out. Check startup time and dependencies.")
	case "connection", "interrupted":
		reason = a.t("远端检查中断，请核实容器实际状态。", "Remote check interrupted. Verify the container state.")
	case "no-containers":
		reason = a.t("Compose 未列出此项目的容器，请检查服务配置和镜像。", "Compose listed no containers for this project. Check services and images.")
	case "status-unavailable":
		reason = a.t("无法读取容器状态，请检查目标主机的 Docker 和 Compose。", "Could not read container state. Check Docker and Compose on the host.")
	case "direct-status":
		reason = a.t("Compose 未返回可用状态，以下容器状态来自 Docker。", "Compose returned no usable status. Container states were read directly from Docker.")
	}
	return reason
}

func (a *App) composeDiagnosticLines(report composeDiagnostic, step, reason string, full bool) string {
	lines := []string{step}
	if reason != "" {
		lines = append(lines, reason)
	}
	if report.CommandError != "" {
		message := report.CommandError
		if last := report.lastCommandError(); !full && last != "" {
			message = last
		}
		lines = append(lines, a.t("Docker 报错 · ", "Docker error · ")+message)
	}
	if report.StatusError != "" {
		lines = append(lines, "docker compose ps · "+report.StatusError)
	}
	for _, row := range report.Containers {
		line := a.t("服务 ", "Service ") + row.Service
		if row.Name != "" {
			line += a.t(" · 容器 ", " · container ") + row.Name
		}
		line += a.t(" · 状态 ", " · state ") + row.State
		if row.Exit != nil {
			line += fmt.Sprintf(a.t(" · 容器退出码 %d", " · container exit code %d"), *row.Exit)
		}
		if row.OOMKilled {
			line += a.t(" · 内存不足，容器被系统终止", " · killed due to insufficient memory")
		}
		if row.Health != "" {
			line += a.t(" · 健康检查 ", " · health ") + row.Health
		}
		if row.Failures > 0 {
			line += fmt.Sprintf(a.t(" · 连续失败 %d 次", " · %d consecutive failures"), row.Failures)
		}
		if row.ProbeExit != nil {
			line += fmt.Sprintf(a.t(" · 最近探测退出码 %d", " · last probe exit code %d"), *row.ProbeExit)
		}
		lines = append(lines, line)
		if full && row.Log != "" {
			lines = append(lines, a.t("近期容器日志 · ", "Recent container logs · ")+row.Service, row.Log)
		} else if full && row.LogUnavailable {
			lines = append(lines, a.t("无法读取此容器的近期日志。", "Could not read recent logs for this container."))
		}
	}
	if report.Step == "verify" && reason == "" && len(report.Containers) == 0 {
		lines = append(lines, a.t("未能确认所有服务都在运行本次发布的镜像，请核对服务清单和镜像版本。", "Could not confirm that every service runs this release. Check the service list and image versions."))
	} else if full && report.Step != "cleanup" && (reason == "" || len(report.Containers) > 0) {
		lines = append(lines, a.t("在「容器」中选择此主机，查看对应容器的启动日志。", "Open Containers, select this host and check the container startup log."))
	}
	return strings.Join(lines, "\n")
}

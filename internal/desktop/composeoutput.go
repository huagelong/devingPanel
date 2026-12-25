package desktop

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/projectconfig"
)

var diagnosticSecret = regexp.MustCompile(`(?i)(?:\b(?:pass(?:word|wd)?|pwd|secret|token|api[_-]?key|authorization|credentials?|access[_-]?key|cookie|signature)\b["']?\s*[:= ]|\bbearer\s+|\b[a-z][\w+.-]*://[^\s/@]+@|\b[A-Z][A-Z0-9_]*_[A-Z0-9_]+=|\beyJ[\w-]+\.[\w-]+\.[\w-]+)`)
var diagnosticOpaque = regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}={0,2}`)
var diagnosticContainerID = regexp.MustCompile(`(?i:\bcontainer(?:\s+id)?)(?:\s*[:=]\s*|\s+)["']?([0-9a-f]{64})\b`)

func redactDiagnosticOpaque(line string) string {
	allowed := diagnosticContainerID.FindAllStringSubmatchIndex(line, -1)
	matches := diagnosticOpaque.FindAllStringIndex(line, -1)
	if len(matches) == 0 {
		return line
	}
	var out strings.Builder
	cursor := 0
	for _, match := range matches {
		out.WriteString(line[cursor:match[0]])
		keep := false
		for _, sub := range allowed {
			if sub[2] == match[0] && sub[3] == match[1] {
				keep = true
				break
			}
		}
		if keep {
			out.WriteString(line[match[0]:match[1]])
		} else {
			out.WriteString("[redacted]")
		}
		cursor = match[1]
	}
	out.WriteString(line[cursor:])
	return out.String()
}

func composeRedactor(model []byte, variables map[string]string, builds []projectconfig.Build) *strings.Replacer {
	var config struct {
		Services map[string]struct{ Environment map[string]*string }
	}
	if json.Unmarshal(model, &config) != nil || len(config.Services) == 0 {
		return nil
	}
	var values []string
	add := func(value string) {
		values = append(values, strings.FieldsFunc(value, func(char rune) bool { return char == '\n' || char == '\r' })...)
	}
	for _, service := range config.Services {
		for _, value := range service.Environment {
			if value != nil {
				add(*value)
			}
		}
	}
	for _, value := range variables {
		add(value)
	}
	for _, build := range builds {
		for _, value := range build.Args {
			add(value)
		}
	}
	slices.SortFunc(values, func(left, right string) int { return len(right) - len(left) })
	var pairs []string
	for _, value := range slices.Compact(values) {
		pairs = append(pairs, value, "[redacted]")
	}
	return strings.NewReplacer(pairs...)
}

func (report *composeDiagnostic) excerpt(raw string, limit int) string {
	if report.redactor == nil || strings.TrimSpace(raw) == "" {
		return ""
	}
	clean := buildControl.ReplaceAllString(strings.ToValidUTF8(raw, "�"), "")
	if strings.Contains(clean, "PRIVATE KEY-----") {
		return "[redacted]"
	}
	var lines []string
	for line := range strings.Lines(clean) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 4096 || buildCredentials.MatchString(line) || buildEnvironment.MatchString(line) || diagnosticSecret.MatchString(line) {
			line = "[redacted]"
		} else {
			line = redactDiagnosticOpaque(report.redactor.Replace(line))
			if chars := []rune(line); len(chars) > 360 {
				line = string(chars[:360]) + "…"
			}
		}
		lines = append(lines, line)
	}
	return strings.Join(lines[max(0, len(lines)-limit):], "\n")
}

const containerStatusFormat = `{"ID":{{json .Id}},"Name":{{json .Name}},"Service":{{json (index .Config.Labels "com.docker.compose.service")}},"State":{{json .State.Status}},"ExitCode":{{.State.ExitCode}},"Health":{{with index .State "Health"}}{{json .Status}}{{else}}""{{end}}}`

func (report *composeDiagnostic) collectContainerLogs(ctx context.Context, client *ssh.Client, compose []string) {
	project, directory := slices.Index(compose, "--project-name"), slices.Index(compose, "--project-directory")
	if project < 0 || directory < 0 || project+1 >= len(compose) || directory+1 >= len(compose) || ctx.Err() != nil {
		return
	}
	request, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	run := func(args ...string) ([]byte, error) {
		if request.Err() != nil {
			return nil, request.Err()
		}
		session, err := client.NewSession()
		if err != nil {
			return nil, err
		}
		defer session.Close()
		stop := context.AfterFunc(request, func() { _ = session.Close() })
		defer stop()
		var tail containerLogTail
		session.Stdout = &tail
		command := remoteShellCommand(args)
		if args[1] == "logs" {
			command += " 2>&1"
		}
		err = session.Run(command)
		return tail.data, err
	}
	report.collectProjectLogs(compose[project+1], compose[directory+1], run)
}

func (report *composeDiagnostic) collectProjectLogs(project, directory string, run func(...string) ([]byte, error)) {
	data, err := run("docker", "container", "ls", "--all", "--quiet", "--no-trunc", "--filter", "label=com.docker.compose.project="+project, "--filter", "label=com.docker.compose.project.working_dir="+directory)
	if err != nil {
		return
	}
	var ids []string
	for _, id := range strings.Fields(string(data)) {
		if len(id) == 64 && composeContainerID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	if len(report.Containers) == 0 {
		status, inspectErr := run(append([]string{"docker", "container", "inspect", "--format", containerStatusFormat, "--"}, ids...)...)
		if inspectErr != nil {
			return
		}
		var fallback composeDiagnostic
		fallback.readStatus(status)
		report.Containers = fallback.Containers
		if len(report.Containers) > 0 && (report.Reason == "status-unavailable" || report.Reason == "no-containers") {
			report.Reason = "direct-status"
		}
	}
	remaining := 3
	for index := range report.Containers {
		row := &report.Containers[index]
		if !composeContainerID.MatchString(row.id) {
			continue
		}
		match := slices.IndexFunc(ids, func(id string) bool { return strings.HasPrefix(id, row.id) })
		if match < 0 {
			continue
		}
		output, logErr := run("docker", "logs", "--tail", "10", "--", ids[match])
		if logErr == nil && len(output) < containerLogMaxBytes {
			row.Log = report.excerpt(string(output), 10)
		} else {
			row.LogUnavailable = true
		}
		remaining--
		if remaining == 0 {
			break
		}
	}
}

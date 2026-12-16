package desktop

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestEffectiveProjectEnvironment(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project, err := store.ImportProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, variable := range []localstate.EnvironmentVariable{
		{Name: "REGION", Value: "common"},
		{Name: "EMPTY", Value: ""},
		{Name: "REGION", HostID: 8, Value: "override"},
		{Name: "REGION", HostID: 9, Value: "other"},
	} {
		if err := store.SaveEnvironmentVariable(ctx, project.ID, variable); err != nil {
			t.Fatal(err)
		}
	}
	for hostID, region := range map[int64]string{8: "override", 9: "other", 10: "common"} {
		values, err := effectiveProjectEnvironment(ctx, store, project.ID, hostID)
		if err != nil || !maps.Equal(values, map[string]string{"REGION": region, "EMPTY": ""}) {
			t.Fatalf("incorrect effective values for host %d: %v", hostID, err)
		}
	}
}

func TestReleaseEnvironmentComposeRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "docker", "compose", "version").Run(); err != nil {
		t.Skip("Docker Compose is unavailable")
	}
	directory := t.TempDir()
	values := map[string]string{
		"EMPTY": "", "SPECIAL": ` $HOME ${MISSING} $$ # a\'b\" `, "TRAILING_SLASH": `a\`, "TAB": "a\tb",
	}
	environment, err := releaseEnvironment(localstate.ReleaseTask{}, projectconfig.Manifest{}, values)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := releaseEnvironment(localstate.ReleaseTask{}, projectconfig.Manifest{}, map[string]string{"devingpanel_image_WEB": "invalid"}); err == nil {
		t.Fatal("accepted a reserved image key")
	}
	if err := os.WriteFile(filepath.Join(directory, ".env"), []byte(environment), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "compose.yaml"), []byte("services:\n  probe:\n    image: busybox\n"), 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(ctx, "docker", "compose", "config", "--environment")
	command.Dir = directory
	// The generated file supplies the test values. Inherited variables with
	// the same names would take precedence over the file.
	for _, entry := range command.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, exists := values[strings.ToUpper(name)]; !exists && !strings.EqualFold(name, "DEVINGPANEL_DOLLAR") {
			command.Env = append(command.Env, entry)
		}
	}
	output, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	actual := make(map[string]string)
	for _, line := range strings.Split(string(output), "\n") {
		key, value, found := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if _, expected := values[key]; found && expected {
			actual[key] = value
		}
	}
	if !maps.Equal(values, actual) {
		t.Fatalf("Compose parsed %q, want %q", actual, values)
	}
}

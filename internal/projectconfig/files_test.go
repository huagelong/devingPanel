package projectconfig

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const exampleManifest = `version: 1
name: 测试项目
tag: "{timestamp}"
` + dockerConfig

const dockerConfig = `builds:
  - service: web
    dockerfile: Dockerfile
    image: example/web
    platform: auto
    args:
      PROFILE: "true"
deploy:
  compose:
    files:
      - compose.yaml
      - compose/override.yaml
`

func TestSaveCreatesMissingComposeFiles(t *testing.T) {
	dir := t.TempDir()
	manifest, err := Parse([]byte(exampleManifest))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Save(dir, nil, manifest); err == nil {
		t.Fatal("expected missing Dockerfile to block save")
	}
	for _, name := range manifest.Deploy.Compose.Files {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("failed save left %s: %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(dir, nil, manifest); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(dir); err != nil {
		t.Fatal(err)
	}
	sources, err := manifest.ComposeSources(dir)
	if err != nil || len(sources) != 3 {
		t.Fatalf("expected base, override and release images: %v", err)
	}
	if !strings.Contains(string(sources[0].Data), "image: example/web") || strings.Contains(string(sources[0].Data), "${") {
		t.Fatalf("expected configured image in generated Compose: %s", sources[0].Data)
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return
	}
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		return
	}
	args := []string{"compose", "-p", "compose-test", "-f", filepath.Join(dir, "compose.yaml")}
	checkImage := func(args []string, want string) {
		t.Helper()
		cmd := exec.Command("docker", append(args, "config", "--images")...)
		cmd.Env = append(os.Environ(), "DEVINGPANEL_IMAGE_WEB=example/web:release-test")
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("expected image %s, got %s (%v)", want, out, err)
		}
	}
	checkImage(args, "example/web")
	for _, source := range sources[1:] {
		path := filepath.Join(dir, source.Path)
		if err := os.WriteFile(path, source.Data, 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-f", path)
	}
	checkImage(args, "example/web:release-test")
}

func TestManifestRequiresIntegerVersionOne(t *testing.T) {
	for _, source := range []string{exampleManifest, nativeManifest, nativeManifest + dockerConfig} {
		for _, line := range []string{"", "version: 0", "version: 2", "version: 3", "version: 1.0", `version: "1"`, "version: null", "version: true"} {
			if _, err := Parse([]byte(strings.Replace(source, "version: 1", line, 1))); !errors.Is(err, ErrVersionField) {
				t.Errorf("version line %q: expected ErrVersionField, got %v", line, err)
			}
		}
	}
}

func TestSaveRejectsUnsupportedVersionWithoutOverwriting(t *testing.T) {
	m, err := Parse([]byte(nativeManifest))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	original, err := Save(dir, nil, m)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{0, 2, 3} {
		m.Version = version
		if _, err := Save(dir, original, m); !errors.Is(err, ErrVersionField) {
			t.Fatalf("version %d: expected ErrVersionField, got %v", version, err)
		}
	}
	loaded, data, err := Load(dir)
	if err != nil || loaded.Version != 1 || string(data) != string(original) {
		t.Fatalf("invalid save modified original file: %v, %s", err, data)
	}
}

func TestParseRejectsInvalidManifest(t *testing.T) {
	for name, source := range map[string]string{
		"unknown key":             strings.Replace(exampleManifest, "name:", "Name:", 1),
		"duplicate field":         exampleManifest + "name: duplicate\n",
		"duplicate version":       "version: 1\n" + exampleManifest,
		"wrong version case":      strings.Replace(exampleManifest, "version:", "Version:", 1),
		"no content":              "version: 1\nname: demo\ntag: latest\n",
		"no builds":               nativeManifest + "deploy: {compose: {files: [compose.yaml]}}\n",
		"no compose":              strings.Split(exampleManifest, "deploy:")[0],
		"position without builds": nativeManifest + "docker_index: 1\n",
		"null builds":             nativeManifest + "builds: null\n",
		"null components":         exampleManifest + "components: null\n",
		"wrong case":              strings.Replace(nativeManifest, "components:", "Components:", 1),
		"extra document":          exampleManifest + "---\n{}\n",
		"unquoted arg":            strings.Replace(exampleManifest, `"true"`, "true", 1),
		"null arg":                strings.Replace(exampleManifest, `"true"`, "null", 1),
		"outside project":         strings.Replace(exampleManifest, "Dockerfile", "../Dockerfile", 1),
		"invalid UTF-8":           exampleManifest + "\xff",
		"oversize":                exampleManifest + strings.Repeat(" ", 64*1024),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(source))
			if err == nil {
				t.Fatal("invalid manifest accepted")
			}
		})
	}
}

func TestSaveChecksFilesAndExternalChanges(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "compose"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("Dockerfile", "FROM scratch\n")
	write("compose.yaml", "services: {web: {image: old:web}}\n")
	write("compose/override.yaml", "services: {web: {image: '${DEVINGPANEL_IMAGE_WEB}'}}\n")
	manifest, err := Parse([]byte(exampleManifest))
	if err != nil {
		t.Fatal(err)
	}
	first, err := Save(dir, nil, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Save(dir, nil, manifest); !errors.Is(err, ErrChanged) {
		t.Fatalf("expected existing-file conflict, got %v", err)
	}
	loaded, baseline, err := Load(dir)
	if err != nil || loaded.Name != manifest.Name || string(first) != string(baseline) {
		t.Fatalf("configuration did not round-trip: %v", err)
	}
	loaded.Name = "改名"
	updated, err := Save(dir, baseline, loaded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Save(dir, baseline, manifest); !errors.Is(err, ErrChanged) {
		t.Fatalf("expected stale edit conflict, got %v", err)
	}
	write("compose/override.yaml", "services: {web: {image: wrong:web}}\n")
	if _, err := Save(dir, updated, loaded); err == nil {
		t.Fatal("invalid Compose image accepted")
	}
	actual, err := os.ReadFile(filepath.Join(dir, Filename))
	if err != nil || string(actual) != string(updated) {
		t.Fatalf("failed save modified existing configuration: %v", err)
	}
	for name, unsupported := range map[string]string{
		"include":        "include: [other.yaml]\n",
		"build":          "services: {web: {build: .}}\n",
		"extra env file": "services: {web: {env_file: local.env}}\n",
		"extra document": "{}\n---\n{}\n",
		"oversize":       "#" + strings.Repeat(" ", 2<<20),
	} {
		t.Run(name, func(t *testing.T) {
			// The base file still supplies the correct image. The override
			// must be rejected for its own contents.
			write("compose.yaml", "services: {web: {image: '${DEVINGPANEL_IMAGE_WEB}'}}\n")
			write("compose/override.yaml", unsupported)
			if _, err := Save(dir, updated, loaded); err == nil || !strings.Contains(err.Error(), "compose/override.yaml") {
				t.Fatalf("expected save error identifying the Compose override, got %v", err)
			}
			if _, err := loaded.ComposeSources(dir); err == nil {
				t.Fatal("publish accepted an invalid Compose override")
			}
			actual, err := os.ReadFile(filepath.Join(dir, Filename))
			if err != nil || string(actual) != string(updated) {
				t.Fatalf("failed save modified existing configuration: %v", err)
			}
		})
	}
	const validOverride = "services: {web: {env_file: [{path: ./.env}]}}\n"
	write("compose/override.yaml", validOverride)
	sources, err := loaded.ComposeSources(dir)
	if err != nil || len(sources) != 2 || string(sources[1].Data) != validOverride {
		t.Fatalf("expected original Compose files in order, got %v", err)
	}
	if err := os.Remove(filepath.Join(dir, Filename)); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(dir, updated, loaded); !errors.Is(err, ErrChanged) {
		t.Fatalf("expected deleted file conflict, got %v", err)
	}
}

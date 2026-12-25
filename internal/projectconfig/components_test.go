package projectconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const nativeManifest = `version: 1
name: example
tag: "{timestamp}"
components:
  - name: api
    kind: java
    workdir: .
    command: mvn package
    output: target/app.jar
    directory: /opt/apps/api
    user: nobody
    unit: api
    runtime: /usr/bin/java
    environment: "PORT=API_PORT APP_MODE"
    health: http://127.0.0.1:8080/health
  - name: web
    kind: static
    workdir: .
    command: npm run build
    output: dist
    directory: /opt/apps/web
`

func TestManifestVersionOneRoundtrip(t *testing.T) {
	for name, source := range map[string]string{
		"Docker":       exampleManifest,
		"applications": nativeManifest,
		"mixed":        nativeManifest + "docker_index: 1\n" + dockerConfig,
	} {
		t.Run(name, func(t *testing.T) {
			m, err := Parse([]byte(source))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if len(m.Builds) > 0 {
				if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			var baseline []byte
			for _, tag := range []string{"{timestamp}", "latest"} {
				m.Tag = tag
				if _, err := Save(dir, baseline, m); err != nil {
					t.Fatal(err)
				}
				loaded, data, err := Load(dir)
				if err != nil || !reflect.DeepEqual(loaded, m) || !strings.HasPrefix(string(data), "version: 1\n") {
					t.Fatalf("unexpected saved manifest: %v\n%s", err, data)
				}
				baseline = data
			}
			if name == "applications" {
				files, err := os.ReadDir(dir)
				if err != nil || len(files) != 1 || files[0].Name() != Filename || len(m.Components) != 2 || m.Components[0].Unit != "api" || len(m.Builds) != 0 {
					t.Fatalf("unexpected application config or files: %+v %v %v", m, files, err)
				}
			}
		})
	}
}

func TestComponentManifestRejectsUnsafeOrAmbiguousFields(t *testing.T) {
	for _, pair := range [][2]string{{"name: web", "name: API"}, {"unit: api", "unit: api.service"}, {"user: nobody", "user: root"}, {"runtime: /usr/bin/java", "runtime: /usr/bin/java;rm"}, {"output: dist", "output: ../dist"}, {"workdir: .", "workdir: /tmp"}, {"health: http://127.0.0.1", "health: http://example.invalid"}, {"API_PORT", "wrong-value"}, {"directory: /opt/apps/web", "directory: /opt/apps/api/sub"}, {"kind: static", "kind: unknown"}, {"command: npm", "Command: npm"}, {"directory: /opt/apps/api", "directory: /opt/../etc"}, {"health: http://127.0.0.1:8080/health", "health: HTTP://127.0.0.1:8080/health"}, {"health: http://127.0.0.1:8080/health", "health: TCP://127.0.0.1:8080"}, {"health: http://127.0.0.1:8080/health", "health: http://127.0.0.1:8080/{a,b}"}, {"health: http://127.0.0.1:8080/health", "health: http://127.0.0.1:8080/[1-9]"}} {
		if _, err := Parse([]byte(strings.Replace(nativeManifest, pair[0], pair[1], 1))); err == nil {
			t.Errorf("accepted %s", pair[1])
		}
	}
	ipv6Health := strings.Replace(nativeManifest, "http://127.0.0.1:8080/health", "http://[::1]:8080/health", 1)
	if _, err := Parse([]byte(ipv6Health)); err != nil {
		t.Errorf("rejected valid IPv6 health check: %v", err)
	}
	for _, tc := range []Component{
		{Name: "svc", Kind: "go", Workdir: ".", Command: "go build", Output: "app", Directory: "/opt/apps/go", Unit: "svc", User: "nobody", Runtime: "/usr/bin/go"},
		{Name: "svc", Kind: "go", Workdir: ".", Command: "go build", Output: "app", Directory: "/opt/apps/go", Unit: "svc", User: "nobody", Options: "-v"},
		{Name: "svc", Kind: "go", Workdir: ".", Command: "go build", Output: "app", Directory: "/opt/apps/go", Unit: "svc", User: "nobody", Entry: "main"},
		{Name: "svc", Kind: "java", Workdir: ".", Command: "mvn package", Output: "app.jar", Directory: "/opt/apps/java", Unit: "svc", User: "nobody", Runtime: "/usr/bin/java", Entry: "Main"},
		{Name: "svc", Kind: "custom", Workdir: ".", Command: "make", Output: "dist", Directory: "/opt/apps/custom", Unit: "svc", User: "nobody", Entry: "app", Options: "-x"},
	} {
		if err := tc.Validate(); err == nil {
			t.Errorf("accepted unused fields on %s: %+v", tc.Kind, tc)
		}
	}
	interpreted := Component{Name: "svc", Kind: "custom", Workdir: ".", Command: "make", Output: "dist", Directory: "/opt/apps/custom", Unit: "svc", User: "nobody", Entry: "app.py", Runtime: "/usr/bin/python3", Options: "-u"}
	if err := interpreted.Validate(); err != nil {
		t.Errorf("rejected valid interpreted custom component: %v", err)
	}
	if !interpreted.Service() {
		t.Errorf("expected custom component with unit to be a service")
	}

	// One-shot (no systemd) custom component tests.
	oneShotScript := Component{
		Name: "migrate", Kind: "custom", Workdir: ".", Command: "cp deploy.sh dist/deploy.sh",
		Output: "dist", Directory: "/opt/apps/migrate", Entry: "deploy.sh", Args: "--force",
		Environment: "DB_URL", Persist: "state", PreStart: []string{"/usr/bin/env true"},
		PostStart: []string{"-/usr/bin/env echo done"}, Timeout: "30",
	}
	if oneShotScript.Service() {
		t.Errorf("expected custom component without unit not to be a service")
	}
	if err := oneShotScript.Validate(); err != nil {
		t.Errorf("rejected valid one-shot custom script: %v", err)
	}
	oneShotRuntime := oneShotScript
	oneShotRuntime.Name = "seed"
	oneShotRuntime.Directory = "/opt/apps/seed"
	oneShotRuntime.Runtime = "/usr/bin/python3"
	oneShotRuntime.Options = "-u"
	oneShotRuntime.Entry = "seed.py"
	if err := oneShotRuntime.Validate(); err != nil {
		t.Errorf("rejected valid one-shot custom script with runtime: %v", err)
	}
	oneShotBadUser := oneShotScript
	oneShotBadUser.User = "nobody"
	if err := oneShotBadUser.Validate(); err == nil {
		t.Errorf("expected error when one-shot custom component sets user")
	}
	mTwoOneShots := Manifest{Version: 1, Name: "tasks", Tag: "{timestamp}", Components: []Component{oneShotScript, oneShotRuntime}}
	if err := mTwoOneShots.Validate(); err != nil {
		t.Errorf("expected multiple one-shot custom components not to collide on empty unit: %v", err)
	}
}
func TestMixedSelectionMaintainsGroupOrder(t *testing.T) {
	native, _ := Parse([]byte(nativeManifest))
	docker, _ := Parse([]byte(exampleManifest))
	native.Builds = docker.Builds
	native.Deploy = docker.Deploy
	native.DockerIndex = 1
	if err := native.Validate(); err != nil {
		t.Fatal(err)
	}
	if selected := native.Selected([]string{"api"}); selected.DockerIndex != 0 || len(selected.Components) != 1 || selected.Components[0].Name != "web" || len(selected.Builds) != 1 {
		t.Fatal(selected)
	}
	if selected := native.Selected([]string{"api", "web"}); len(selected.Builds) != 1 || selected.DockerIndex != 0 || len(selected.Components) != 0 || selected.Validate() != nil {
		t.Fatal(selected)
	}
	if selected := native.Selected([]string{"api", "web", "compose"}); selected.Validate() == nil {
		t.Fatal("empty selection accepted")
	}
	if selected := native.Selected([]string{"compose"}); len(selected.Deploy.Compose.Files) != 0 || len(selected.Builds) != 0 || selected.Validate() != nil {
		t.Fatal(selected)
	}
}

func TestParseStaticSiteWithOptionalCompose(t *testing.T) {
	const site = `version: 1
name: panel-demo
tag: "{timestamp}"
components:
  - name: web
    kind: static
    workdir: .
    command: node build.cjs
    output: dist
    directory: /opt/panel-demo/web
`
	const compose = `docker_index: 1
builds:
  - service: gateway
    dockerfile: Dockerfile
    image: shop-gateway
    platform: auto
deploy:
  compose:
    files: [compose.yaml]
`
	static, err := Parse([]byte(site))
	if err != nil {
		t.Fatal(err)
	}
	if len(static.Components) != 1 || static.Components[0].Kind != "static" || len(static.Builds) != 0 {
		t.Fatalf("unexpected static site: %+v", static)
	}
	mixed, err := Parse([]byte(site + compose))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mixed.Components, static.Components) || mixed.DockerIndex != 1 ||
		len(mixed.Builds) != 1 || mixed.Builds[0].Service != "gateway" ||
		!reflect.DeepEqual(mixed.Deploy.Compose.Files, []string{"compose.yaml"}) {
		t.Fatalf("unexpected mixed project: %+v", mixed)
	}
}

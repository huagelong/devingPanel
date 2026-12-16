package desktop

import (
	"crypto/rand"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestRegistryAuthPathAllowsOnlyGeneratedDirectories(t *testing.T) {
	if path := "/tmp/devingpanel-registry-" + strings.ToLower(rand.Text()); !registryAuthPath.MatchString(path) {
		t.Fatalf("generated path rejected: %s", path)
	}
	for _, path := range []string{"/tmp/devingpanel-registry-../", "/tmp/devingpanel-registry-aaaaaaaaaaaaaaaaaaaaaaaaaa/config.json", "/etc/docker"} {
		if registryAuthPath.MatchString(path) {
			t.Fatalf("unsafe path accepted: %s", path)
		}
	}
}

func TestRegistryPushChecksAllTagsBeforeWriting(t *testing.T) {
	config := localstate.RegistrySettings{Address: "registry.example.test:5443"}
	images := []string{config.Address + "/project/web:test", config.Address + "/project/worker:test"}
	for _, test := range []struct {
		name, reply               string
		inspectErr, pushErr, want error
	}{
		{"existing", "{}", nil, nil, errRegistryTag},
		{"inaccessible", "unauthorized", errors.New("inspect"), nil, errRegistryTag},
		{"absent", "no such manifest: " + images[1], errors.New("inspect"), nil, nil},
		{"interrupted", "manifest unknown: manifest unknown", errors.New("inspect"), errors.New("push"), errRegistryPush},
	} {
		t.Run(test.name, func(t *testing.T) {
			var commands []string
			err := checkAndPushRegistryImages(config, images, func(args ...string) ([]byte, error) {
				commands = append(commands, strings.Join(args, " "))
				if args[0] == "manifest" {
					if args[2] == images[0] {
						return []byte("no such manifest: " + images[0]), errors.New("inspect")
					}
					return []byte(test.reply), test.inspectErr
				}
				return nil, test.pushErr
			})
			if !errors.Is(err, test.want) {
				t.Fatalf("unexpected outcome: %v", err)
			}
			if len(commands) < 2 || !strings.HasPrefix(commands[1], "manifest inspect ") {
				t.Fatalf("all tags must be checked first: %v", commands)
			}
			if test.want == errRegistryTag && slices.ContainsFunc(commands, func(command string) bool { return strings.HasPrefix(command, "image push ") }) {
				t.Fatalf("a blocked release pushed an image: %v", commands)
			}
		})
	}
}

func TestRegistryAddressAndLayout(t *testing.T) {
	if got, err := registryAddress(" HTTPS.example.test:5443 "); err != nil || got != "https.example.test:5443" {
		t.Fatalf("unexpected normalized address: %q %v", got, err)
	}
	for _, invalid := range []string{"http://registry.example.test", "https://name@registry.example.test", "registry.example.test/project", "registry.example.test:65536"} {
		if _, err := registryAddress(invalid); err == nil {
			t.Fatalf("accepted invalid endpoint %q", invalid)
		}
	}
	for _, width := range []int{1440, 390} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			a := New(t.Context())
			a.page.Set(settings)
			a.settingsSection.Set(settingsRegistry)
			a.compact.Set(width < 768)
			a.dataStatus.Set("ready")
			a.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(a.View, float32(width), 850)
			defer tester.Close()
			for _, label := range []string{"Registry 地址", "用户名", "访问令牌", "测试登录", "发布使用镜像仓库"} {
				rect, found := tester.Find(label)
				if !found || rect.X < 0 || rect.X+rect.W > float32(width) {
					t.Fatalf("%q outside window: %v", label, rect)
				}
			}
			captureDesktopLayout(t, tester, "registry-"+strconv.Itoa(width)+".png")
		})
	}
}

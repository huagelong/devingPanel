package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

var errRegistryConfig = errors.New("invalid registry settings")
var errRegistryTag = errors.New("registry tag already exists or could not be checked")
var errRegistryPush = errors.New("registry push result is unknown")

func registryMatchesImages(config localstate.RegistrySettings, images []string) bool {
	return !slices.ContainsFunc(images, func(image string) bool { return !strings.HasPrefix(image, config.Address+"/") })
}

func registryPushOutcome(err error) (string, string) {
	if errors.Is(err, errRegistryTag) {
		return "registry-tag", "failed"
	}
	return "registry-push", "unknown"
}

func registryAddress(value string) (string, error) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "https://")
	endpoint, err := url.Parse("https://" + value)
	if err != nil || endpoint.Hostname() == "" || !validHostAddress(endpoint.Hostname()) || endpoint.User != nil ||
		endpoint.Path != "" || endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" || strings.ContainsAny(value, "/?#@") {
		return "", errRegistryConfig
	}
	if port := endpoint.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return "", errRegistryConfig
		}
	}
	if strings.HasSuffix(value, ":") {
		return "", errRegistryConfig
	}
	return strings.ToLower(endpoint.Host), nil
}

func registryDockerConfig(config localstate.RegistrySettings, token []byte) ([]byte, error) {
	if address, err := registryAddress(config.Address); err != nil || address != config.Address ||
		config.Username == "" || strings.ContainsAny(config.Username, ":\r\n\x00") || len(token) == 0 || bytes.ContainsAny(token, "\r\n\x00") {
		return nil, errRegistryConfig
	}
	raw := append([]byte(config.Username+":"), token...)
	defer clear(raw)
	return json.Marshal(map[string]any{"auths": map[string]any{config.Address: map[string]string{
		"auth": base64.StdEncoding.EncodeToString(raw),
	}}})
}

func withRegistryDockerConfig(config localstate.RegistrySettings, token []byte, action func(string) error) error {
	data, err := registryDockerConfig(config, token)
	if err != nil {
		return err
	}
	defer clear(data)
	dir, err := os.MkdirTemp("", "devingpanel-registry-")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), data, 0600); err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}
	return errors.Join(action(dir), os.RemoveAll(dir))
}

func registryDockerCommand(ctx context.Context, store *localstate.Store, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"--config", dir}, args...)...)
	configureBackgroundCommand(cmd)
	if err := applyDockerProxy(ctx, store, cmd); err != nil {
		return nil, err
	}
	cmd.Stdin = stdin
	return cmd.CombinedOutput()
}

func testRegistry(ctx context.Context, store *localstate.Store, config localstate.RegistrySettings, token []byte) error {
	return withRegistryDockerConfig(config, token, func(dir string) error {
		_, err := registryDockerCommand(ctx, store, dir, bytes.NewReader(token), "login", "--username", config.Username, "--password-stdin", config.Address)
		return err
	})
}

func registryManifestMissing(output []byte) bool {
	message := strings.TrimSpace(strings.ToLower(string(output)))
	return strings.HasPrefix(message, "no such manifest:") ||
		strings.HasPrefix(message, "manifest unknown:") || strings.HasSuffix(message, ": manifest unknown")
}

func pushRegistryImages(ctx context.Context, store *localstate.Store, config localstate.RegistrySettings, images []string) error {
	token, err := mygo.Secrets.Get(config.CredentialRef)
	if err != nil {
		return errRegistryConfig
	}
	defer clear(token)
	return withRegistryDockerConfig(config, token, func(dir string) error {
		return checkAndPushRegistryImages(config, images, func(args ...string) ([]byte, error) {
			return registryDockerCommand(ctx, store, dir, nil, args...)
		})
	})
}

func preflightRegistry(ctx context.Context, store *localstate.Store, config localstate.RegistrySettings, images []string) string {
	if !registryMatchesImages(config, images) {
		return "registry-image"
	}
	token, err := mygo.Secrets.Get(config.CredentialRef)
	if err != nil {
		return "registry-settings"
	}
	defer clear(token)
	if testRegistry(ctx, store, config, token) != nil {
		return "registry-login"
	}
	err = withRegistryDockerConfig(config, token, func(dir string) error {
		return checkRegistryTags(config, images, func(args ...string) ([]byte, error) {
			return registryDockerCommand(ctx, store, dir, nil, args...)
		})
	})
	if err != nil {
		return "registry-tag"
	}
	return ""
}

func checkRegistryTags(config localstate.RegistrySettings, images []string, run func(...string) ([]byte, error)) error {
	if !registryMatchesImages(config, images) {
		return errRegistryConfig
	}
	checked := make(map[string]bool)
	for _, image := range images {
		if checked[image] {
			continue
		}
		output, err := run("manifest", "inspect", image)
		if err == nil || !registryManifestMissing(output) {
			return errRegistryTag
		}
		checked[image] = true
	}
	return nil
}

func checkAndPushRegistryImages(config localstate.RegistrySettings, images []string, run func(...string) ([]byte, error)) error {
	if err := checkRegistryTags(config, images, run); err != nil {
		return err
	}
	pushed := make(map[string]bool, len(images))
	for _, image := range images {
		if pushed[image] {
			continue
		}
		if _, err := run("image", "push", image); err != nil {
			return errRegistryPush
		}
		pushed[image] = true
	}
	return nil
}

var registryAuthPath = regexp.MustCompile(`^/tmp/devingpanel-registry-[a-z2-7]{26}$`)

func cleanRegistryAuth(client *ssh.Client, directory string) error {
	if !registryAuthPath.MatchString(directory) {
		return errRegistryConfig
	}
	_, err := remoteCommand(client, "sh", "-c", registryCleanupScript, "sh", directory)
	return err
}

func cleanupExpiredRegistryAuth(ctx context.Context, store *localstate.Store, client *ssh.Client, host localstate.Host) {
	directories, err := store.ExpiredRegistryAuth(ctx, host, time.Now())
	if err != nil {
		return
	}
	for _, directory := range directories {
		if ctx.Err() != nil {
			return
		}
		if cleanRegistryAuth(client, directory) == nil {
			_ = store.ForgetRegistryAuth(ctx, directory)
		}
	}
}

func pullRegistryImages(ctx context.Context, store *localstate.Store, client *ssh.Client, host localstate.Host, task localstate.ReleaseTask, config localstate.RegistrySettings) error {
	if !registryMatchesImages(config, task.Images) {
		return errRegistryConfig
	}
	token, err := mygo.Secrets.Get(config.CredentialRef)
	if err != nil {
		return errRegistryConfig
	}
	defer clear(token)
	data, err := registryDockerConfig(config, token)
	if err != nil {
		return err
	}
	defer clear(data)
	directory := "/tmp/devingpanel-registry-" + strings.ToLower(rand.Text())
	if err := store.TrackRegistryAuth(ctx, task.ID, host, directory, time.Now()); err != nil {
		return err
	}
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	session.Stdin = bytes.NewReader(data)
	session.Stdout, session.Stderr = io.Discard, io.Discard
	err = session.Run(remoteShellCommand(append([]string{"sh", "-c", registryPullScript, "sh", directory}, task.Images...)))
	if err != nil {
		// A disconnected session may still be starting on the host. Keep its
		// record until the task is closed and eligible for expiry.
		var exited *ssh.ExitError
		if !errors.As(err, &exited) {
			return err
		}
		if cleanupErr := cleanRegistryAuth(client, directory); cleanupErr != nil {
			return errors.Join(err, cleanupErr)
		}
	}
	return errors.Join(err, store.ForgetRegistryAuth(ctx, directory))
}

const registryCleanupBody = `if [ -L "$dir" ]; then exit 1; fi
if [ ! -e "$dir" ]; then exit 0; fi
[ -d "$dir" ] && [ -O "$dir" ] || exit 1
rm -f -- "$dir/config.json"
rmdir -- "$dir"`

const registryCleanupScript = `set -eu
dir=$1
` + registryCleanupBody

const registryPullScript = `set -eu
umask 077
dir=$1
shift
mkdir -- "$dir"
cleanup() {
    ` + registryCleanupBody + `
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
cat > "$dir/config.json"
for image do
    docker --config "$dir" image pull "$image"
done
trap - EXIT
cleanup`

package hostcheck

import (
	"context"
	"errors"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

type Endpoint struct {
	Address string
	User    string
	Port    int
}

func (e Endpoint) NetworkAddress() string {
	return net.JoinHostPort(e.Address, strconv.Itoa(e.Port))
}

type FingerprintRequired struct {
	Expected string
	Observed string
}

func (*FingerprintRequired) Error() string { return "SSH host key is unverified or changed" }

type Status string

const (
	Ready               Status = "ready"
	NetworkUnavailable  Status = "network"
	ProxyUnavailable    Status = "proxy"
	ProxyCredential     Status = "proxy-credential"
	JumpUnavailable     Status = "jump"
	JumpFingerprint     Status = "jump-fingerprint"
	JumpCredential      Status = "jump-credential"
	SSHFailed           Status = "ssh"
	InvalidCredential   Status = "credential"
	DockerMissing       Status = "docker-missing"
	DockerDenied        Status = "docker-denied"
	DockerUnavailable   Status = "docker-unavailable"
	ComposeUnavailable  Status = "compose-unavailable"
	ComposeIncompatible Status = "compose-incompatible"
)

type Result struct {
	Status         Status
	Architecture   string
	System         string
	DockerVersion  string
	ComposeVersion string
	ComposeAPI     ComposeAPI
	DockerID       string
}

// Check stops during key exchange if the host fingerprint has not been accepted.
func Check(ctx context.Context, endpoint Endpoint, trusted string, auth ssh.AuthMethod, route ...Proxy) (Result, error) {
	return CheckThrough(ctx, Jump{Endpoint: endpoint, Fingerprint: trusted, Auth: auth}, nil, route...)
}

// Connect exposes the same fingerprint verification to SSH operations after
// preflight. Canceling ctx closes the underlying connection.
func Connect(ctx context.Context, endpoint Endpoint, trusted string, auth ssh.AuthMethod, route ...Proxy) (*ssh.Client, func(), Status, error) {
	connection, status, err := dialRoute(ctx, endpoint.NetworkAddress(), route)
	if err != nil {
		return nil, nil, status, nil
	}
	return connectSSH(ctx, connection, endpoint, trusted, auth)
}

func connectSSH(ctx context.Context, connection net.Conn, endpoint Endpoint, trusted string, auth ssh.AuthMethod) (*ssh.Client, func(), Status, error) {
	stop := context.AfterFunc(ctx, func() { _ = connection.Close() })
	disconnect := func() {
		stop()
		_ = connection.Close()
	}
	var keyError *FingerprintRequired
	hostKeys := ssh.SupportedAlgorithms().HostKeys
	hostKeys = slices.DeleteFunc(hostKeys, func(key string) bool { return key == ssh.KeyAlgoED25519 })
	config := &ssh.ClientConfig{
		User:              endpoint.User,
		HostKeyAlgorithms: append([]string{ssh.KeyAlgoED25519}, hostKeys...),
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			observed := ssh.FingerprintSHA256(key)
			if observed == trusted {
				return nil
			}
			keyError = &FingerprintRequired{Expected: trusted, Observed: observed}
			return keyError
		},
	}
	if auth != nil {
		config.Auth = []ssh.AuthMethod{auth}
	}
	conn, channels, requests, err := ssh.NewClientConn(connection, endpoint.NetworkAddress(), config)
	if err != nil {
		disconnect()
		if keyError != nil {
			return nil, nil, "", keyError
		}
		if ctx.Err() != nil {
			return nil, nil, NetworkUnavailable, nil
		}
		if strings.Contains(err.Error(), "ssh: unable to authenticate, attempted methods") {
			return nil, nil, InvalidCredential, nil
		}
		return nil, nil, SSHFailed, nil
	}
	return ssh.NewClient(conn, channels, requests), disconnect, Ready, nil
}

const dockerLookup = "command -v docker || exit 1"

const DockerPath = "PATH=/usr/local/bin:/usr/bin:/bin"

type ComposeAPI struct {
	Requested string
	Maximum   string
}

var apiMismatch = regexp.MustCompile(`(?i)\bclient version ([0-9]{1,3}\.[0-9]{1,3}) is too new\.\s+Maximum supported API version is ([0-9]{1,3}\.[0-9]{1,3})(?:\s|$)`)

func ParseAPIMismatch(message string) ComposeAPI {
	match := apiMismatch.FindStringSubmatch(message)
	if match == nil {
		return ComposeAPI{}
	}
	return ComposeAPI{Requested: match[1], Maximum: match[2]}
}

func ProbeCompose(client *ssh.Client) (ComposeAPI, Status) {
	return probeCompose(func(version string) (string, error) {
		command := `env -i ` + DockerPath + ` HOME="$HOME"`
		if version != "" {
			command += " DOCKER_API_VERSION=" + version
		}
		return output(client, command+" docker compose ls --format json >/dev/null")
	})
}

func probeCompose(query func(string) (string, error)) (ComposeAPI, Status) {
	message, err := query("")
	if err == nil {
		return ComposeAPI{}, Ready
	}
	api := ParseAPIMismatch(message)
	if api.Maximum == "" {
		return ComposeAPI{}, ComposeUnavailable
	}
	if _, err := query(api.Maximum); err != nil {
		return api, ComposeIncompatible
	}
	return api, Ready
}

func InspectDocker(client *ssh.Client) Result {
	result := Result{Status: Ready}
	var err error
	result.Architecture, _ = output(client, "uname -m")
	if system, err := output(client, "uname -sr"); err == nil {
		result.System = system
	}
	if _, err := output(client, dockerLookup); err != nil {
		var exit *ssh.ExitError
		if errors.As(err, &exit) && exit.ExitStatus() == 1 {
			result.Status = DockerMissing
		} else {
			result.Status = SSHFailed
		}
		return result
	}
	result.DockerVersion, err = output(client, `LC_ALL=C docker version --format '{{.Server.Version}}'`)
	if err != nil || result.DockerVersion == "" {
		result.Status = DockerUnavailable
		if result.ComposeAPI = ParseAPIMismatch(result.DockerVersion); result.ComposeAPI.Maximum != "" {
			result.Status = ComposeIncompatible
		} else if strings.Contains(strings.ToLower(result.DockerVersion), "permission denied") {
			result.Status = DockerDenied
		}
		result.DockerVersion = ""
		return result
	}
	result.ComposeVersion, err = output(client, "docker compose version --short")
	if err != nil || result.ComposeVersion == "" {
		result.Status = ComposeUnavailable
		result.ComposeVersion = ""
	}
	if result.Status == Ready {
		info, err := output(client, `docker info --format '{{.ID}} {{.Architecture}}'`)
		fields := strings.Fields(info)
		if err != nil || len(fields) != 2 {
			result.Status = DockerUnavailable
		} else {
			result.DockerID, result.Architecture = fields[0], fields[1]
			result.ComposeAPI, result.Status = ProbeCompose(client)
		}
	}
	return result
}

func output(client *ssh.Client, command string) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	// Keep the command output bounded and never show raw remote diagnostics.
	buffer := &limitedOutput{}
	session.Stdout = buffer
	session.Stderr = buffer
	err = session.Run(command)
	return strings.TrimSpace(string(buffer.data)), err
}

type limitedOutput struct {
	data []byte
	mu   sync.Mutex
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := max(0, 4096-len(b.data))
	b.data = append(b.data, p[:min(remaining, len(p))]...)
	return len(p), nil
}

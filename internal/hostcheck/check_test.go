package hostcheck

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestComposeAPINegotiation(t *testing.T) {
	const mismatch = "Error response from daemon: client version 1.53 is too new. Maximum supported API version is 1.41"
	for _, test := range []struct {
		name, failure string
		fallbackFails bool
		want          Status
		versions      []string
	}{
		{"native", "", false, Ready, []string{""}},
		{"compatible", mismatch, false, Ready, []string{"", "1.41"}},
		{"still blocked", mismatch, true, ComposeIncompatible, []string{"", "1.41"}},
		{"permission", "permission denied", false, ComposeUnavailable, []string{""}},
		{"unexpected version", mismatch + ";bad", false, ComposeUnavailable, []string{""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls []string
			api, status := probeCompose(func(version string) (string, error) {
				calls = append(calls, version)
				if test.failure != "" && (version == "" || test.fallbackFails) {
					return test.failure, errors.New("query failed")
				}
				return "", nil
			})
			if status != test.want || !slices.Equal(calls, test.versions) {
				t.Fatalf("status %s, calls %q", status, calls)
			}
			if len(calls) == 2 && (api.Requested != "1.53" || api.Maximum != "1.41") || len(calls) == 1 && api != (ComposeAPI{}) {
				t.Fatalf("unexpected API versions: %+v", api)
			}
		})
	}
}

func TestComposeRetriesWithVerifiedDockerAPI(t *testing.T) {
	if os.Getenv("PANEL_DOCKER_TEST") != "1" {
		t.Skip("requires Docker Compose")
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("API-Version", "1.53")
		writer.Header().Set("Content-Type", "application/json")
		switch {
		case request.Method != http.MethodGet && request.Method != http.MethodHead:
			t.Errorf("unexpected write: %s", request.Method)
			writer.WriteHeader(http.StatusMethodNotAllowed)
		case request.URL.Path == "/_ping":
			fmt.Fprint(writer, "OK")
		case request.URL.Path == "/v1.41/containers/json":
			fmt.Fprint(writer, "[]")
		default:
			writer.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(writer, `{"message":"client version 1.53 is too new. Maximum supported API version is 1.41"}`)
		}
	}))
	defer server.Close()
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(server.URL, "http://"))
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_TLS_VERIFY", "")
	api, status := probeCompose(func(version string) (string, error) {
		command := exec.CommandContext(t.Context(), "docker", "compose", "ls", "--format", "json")
		command.Env = append(os.Environ(), "DOCKER_API_VERSION="+version)
		data, err := command.CombinedOutput()
		return string(data), err
	})
	if api.Maximum != "1.41" || status != Ready {
		t.Fatalf("failed Compose negotiation: %+v, %s", api, status)
	}
}

func TestDebianMissingDockerReportsExpectedExit(t *testing.T) {
	if os.Getenv("PANEL_DOCKER_TEST") != "1" {
		t.Skip("requires a local Docker engine and debian:13-slim")
	}
	command := exec.CommandContext(t.Context(), "docker", "run", "--rm", "--network=none", "--read-only", "debian:13-slim", "sh", "-c", dockerLookup)
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("missing docker: %v, %s", err, output)
	}
}

func TestUnverifiedFingerprintStopsBeforeAuthentication(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, trusted := range []string{"", "SHA256:old"} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan bool, 1)
		go func() {
			defer listener.Close()
			conn, err := listener.Accept()
			if err != nil {
				done <- false
				return
			}
			defer conn.Close()
			authenticated := false
			config := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
				authenticated = true
				return nil, errors.New("test rejected credentials")
			}}
			config.AddHostKey(signer)
			_, _, _, _ = ssh.NewServerConn(conn, config)
			done <- authenticated
		}()
		endpoint := Endpoint{Address: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "test"}
		_, err = Check(context.Background(), endpoint, trusted, ssh.Password("test-only"))
		_ = listener.Close()
		if <-done {
			t.Fatal("authentication ran before the fingerprint was accepted")
		}
		var fingerprint *FingerprintRequired
		if !errors.As(err, &fingerprint) || fingerprint.Expected != trusted || fingerprint.Observed != ssh.FingerprintSHA256(signer.PublicKey()) {
			t.Fatalf("expected first-use or mismatch result, got %v", err)
		}
	}
}

package hostcheck

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestProxyStillChecksTargetFingerprint(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"http", "socks5"} {
		t.Run(kind, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			done := make(chan error, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					done <- err
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				if err := acceptTestTunnel(conn, kind); err != nil {
					done <- err
					return
				}
				var authenticated bool
				config := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
					authenticated = true
					return nil, errors.New("unexpected SSH authentication")
				}}
				config.AddHostKey(signer)
				_, _, _, _ = ssh.NewServerConn(conn, config)
				if authenticated {
					done <- errors.New("proxy route skipped fingerprint verification")
					return
				}
				done <- nil
			}()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			target := Endpoint{Address: "target.example", Port: 22, User: "qa"}
			_, err = Check(ctx, target, "SHA256:previous", ssh.Password("fixture"), Proxy{Kind: kind, Address: listener.Addr().String()})
			var fingerprint *FingerprintRequired
			if !errors.As(err, &fingerprint) || fingerprint.Expected != "SHA256:previous" || fingerprint.Observed != ssh.FingerprintSHA256(signer.PublicKey()) {
				t.Fatalf("expected target fingerprint mismatch, got %v", err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func acceptTestTunnel(conn net.Conn, kind string) error {
	if kind == "http" {
		req, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return err
		}
		if req.Method != http.MethodConnect || req.Host != "target.example:22" {
			return errors.New("unexpected HTTP CONNECT request")
		}
		_, err = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		return err
	}
	greeting := make([]byte, 3)
	if _, err := io.ReadFull(conn, greeting); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return err
	}
	request := make([]byte, 5+len("target.example")+2)
	if _, err := io.ReadFull(conn, request); err != nil {
		return err
	}
	if request[3] != 3 || int(request[4]) != len("target.example") || string(request[5:len(request)-2]) != "target.example" {
		return errors.New("SOCKS5 proxy did not receive the unresolved target name")
	}
	_, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 22})
	return err
}

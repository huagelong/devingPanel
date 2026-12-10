package hostcheck

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
)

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

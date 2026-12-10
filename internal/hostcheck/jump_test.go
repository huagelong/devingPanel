package hostcheck

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestConnectThroughVerifiesJumpAndTarget(t *testing.T) {
	target, targetDone := serveTestJump(t, nil)
	jump, jumpDone := serveTestJump(t, &target.Endpoint)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	untrusted := jump
	untrusted.Fingerprint = "SHA256:old"
	if client, _, status, _ := ConnectThrough(ctx, target, []Jump{untrusted}); client != nil || status != JumpFingerprint {
		t.Fatalf("expected jump fingerprint error, got %s", status)
	}

	staleTarget := target
	staleTarget.Fingerprint = "SHA256:old"
	client, _, _, err := ConnectThrough(ctx, staleTarget, []Jump{jump})
	var fingerprint *FingerprintRequired
	if client != nil || !errors.As(err, &fingerprint) || fingerprint.Observed != target.Fingerprint {
		t.Fatalf("expected target fingerprint error, got %v", err)
	}
	client, closeRoute, status, err := ConnectThrough(ctx, target, []Jump{jump})
	if client == nil || err != nil {
		t.Fatalf("trusted jump to trusted target failed: %s, %v", status, err)
	}
	closeRoute()
	for _, done := range []<-chan struct{}{targetDone, jumpDone} {
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("test SSH connections did not close")
		}
	}
}

func serveTestJump(t *testing.T, forward *Endpoint) (Jump, <-chan struct{}) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer listener.Close()
		connections := 2
		if forward != nil {
			connections = 3
		}
		for range connections {
			raw, err := listener.Accept()
			if err != nil {
				return
			}
			_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
			conn, channels, requests, err := ssh.NewServerConn(raw, config)
			if err == nil {
				go ssh.DiscardRequests(requests)
				for request := range channels {
					if forward == nil || request.ChannelType() != "direct-tcpip" {
						_ = request.Reject(ssh.UnknownChannelType, "test only")
						continue
					}
					target, err := net.DialTimeout("tcp", forward.NetworkAddress(), time.Second)
					if err != nil {
						_ = request.Reject(ssh.ConnectionFailed, "test target unavailable")
						continue
					}
					channel, requests, err := request.Accept()
					if err != nil {
						_ = target.Close()
						continue
					}
					go ssh.DiscardRequests(requests)
					go func() {
						_, _ = io.Copy(target, channel)
						_ = target.Close()
					}()
					go func() {
						_, _ = io.Copy(channel, target)
						_ = channel.Close()
					}()
				}
				_ = conn.Close()
			}
			_ = raw.Close()
		}
	}()
	return Jump{
		Endpoint:    Endpoint{Address: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "qa"},
		Fingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
	}, done
}

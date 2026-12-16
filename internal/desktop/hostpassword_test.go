package desktop

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"golang.org/x/crypto/ssh"
)

func TestHostFormPasswordSurvivesFingerprintRetry(t *testing.T) {
	for _, paste := range []bool{false, true} {
		t.Run(map[bool]string{false: "typed", true: "pasted"}[paste], func(t *testing.T) {
			checkFormPasswordRetry(t, paste)
		})
	}
}

func checkFormPasswordRetry(t *testing.T, paste bool) {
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
	defer listener.Close()
	const fixture = "local-test !#$%+ end"
	cfg := &ssh.ServerConfig{PasswordCallback: func(meta ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if meta.User() != "root" || string(p) != fixture {
			return nil, errors.New("fixture mismatch")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	go func() {
		for i := 0; i < 2; i++ {
			c, e := listener.Accept()
			if e != nil {
				return
			}
			sc, _, _, _ := ssh.NewServerConn(c, cfg)
			if sc != nil {
				sc.Close()
			}
			c.Close()
		}
	}()
	a := New(context.Background())
	f := newHostForm(localstate.Host{})
	f.address.Set("127.0.0.1")
	f.port.Set(strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
	tt := ui.NewTester(func() { a.renderHostForm(f) }, 600, 900)
	defer tt.Close()
	label, ok := tt.Find("SSH 密码")
	if !ok {
		t.Fatal("missing password label")
	}
	tt.ClickAt(ui.Point{X: label.X + 15, Y: label.Y + label.H + 14})
	if paste {
		tt.Type("replace this")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.SetClipboard(fixture)
		tt.Key(ui.Cmd, ui.KeyV)
	} else {
		tt.Type(fixture)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		h, ok := f.snapshot()
		if !ok {
			t.Fatal("invalid form snapshot")
		}
		f.busy.Set(true)
		tt.Frame()
		auth, err := hostAuth(h, f.password.Get(), f.copyKeyDraft())
		if err != nil {
			t.Fatal(err)
		}
		cli, closeConn, status, err := hostcheck.Connect(ctx, h.Endpoint, f.trusted, auth)
		f.busy.Set(false)
		if attempt == 0 {
			var pending *hostcheck.FingerprintRequired
			if !errors.As(err, &pending) {
				t.Fatal("expected fingerprint challenge")
			}
			f.pending.Set(pending)
			f.trusted = pending.Observed
			tt.Frame()
			continue
		}
		if cli == nil || status != hostcheck.Ready || err != nil {
			t.Fatalf("authentication failed: %v %v", status, err)
		}
		closeConn()
	}
}

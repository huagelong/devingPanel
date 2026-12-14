package desktop

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

type hostTerminal struct {
	host   localstate.Host
	cancel context.CancelFunc
	view   *ui.Signal[*terminal.Terminal]
	status *ui.Signal[string]
}

type sshTerminalConn struct {
	*io.PipeReader
	io.Writer
	session    *ssh.Session
	disconnect func()
}

func (c *sshTerminalConn) Resize(cols, rows int) error {
	return c.session.WindowChange(rows, cols)
}

func (c *sshTerminalConn) Close() error {
	c.disconnect()
	return c.PipeReader.Close()
}

func startSSHTerminal(client *ssh.Client, disconnect func(), onExit func(error)) (*sshTerminalConn, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	reader, writer := io.Pipe()
	session.Stdout, session.Stderr = writer, writer
	input, err := session.StdinPipe()
	if err == nil {
		err = session.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{ssh.ECHO: 1})
	}
	if err == nil {
		err = session.Shell()
	}
	if err != nil {
		_ = reader.Close()
		_ = writer.Close()
		_ = session.Close()
		return nil, err
	}
	go func() {
		err := session.Wait()
		_ = writer.Close()
		disconnect()
		onExit(err)
	}()
	return &sshTerminalConn{PipeReader: reader, Writer: input, session: session, disconnect: disconnect}, nil
}

func (a *App) openHostTerminal(host localstate.Host) {
	if a.store == nil || a.hosts.terminal.Get() != nil {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	dialog := &hostTerminal{host: host, cancel: cancel, view: ui.NewSignal[*terminal.Terminal](nil), status: ui.NewSignal("connecting")}
	a.hosts.terminal.Set(dialog)
	store := a.store
	go func() {
		timer := time.AfterFunc(15*time.Second, cancel)
		defer timer.Stop()
		report := func(status string) {
			mygo.RunOnMain(func() {
				if a.hosts.terminal.Get() == dialog {
					dialog.status.Set(status)
				}
			})
		}
		auth, err := hostAuth(host, "", hostKey{})
		if err != nil {
			report("credentials")
			return
		}
		client, disconnect, status, err := connectSSHHost(ctx, store, host, host.Fingerprint, auth)
		var fingerprint *hostcheck.FingerprintRequired
		switch {
		case errors.As(err, &fingerprint):
			report("fingerprint")
			return
		case err != nil || client == nil:
			report(string(statusOrSSHFailure(status)))
			return
		}
		conn, err := startSSHTerminal(client, disconnect, func(exitErr error) {
			if exitErr == nil {
				report("exited")
			} else {
				report("disconnected")
			}
		})
		if err != nil {
			disconnect()
			report("shell")
			return
		}
		timer.Stop()
		mygo.RunOnMain(func() {
			if a.hosts.terminal.Get() != dialog {
				_ = conn.Close()
				return
			}
			view, err := terminal.New(terminal.Options{
				Conn: conn, NoClipboardWrite: true, NoExitMessage: true,
				OpenLink: func(string) bool { return true },
			})
			if err != nil {
				_ = conn.Close()
				dialog.status.Set("emulator")
				return
			}
			dialog.view.Set(view)
			if dialog.status.Get() == "connecting" {
				dialog.status.Set("connected")
			}
		})
	}()
}

func statusOrSSHFailure(status hostcheck.Status) hostcheck.Status {
	if status == "" {
		return hostcheck.SSHFailed
	}
	return status
}

func (a *App) renderHostTerminal() {
	ui.DialogFor(a.hosts.terminal, func(dialog *hostTerminal, element ui.Element) {
		ui.OnCleanup(dialog.close)
		element.Style(dialogMotion, s.Width(s.Fill), s.MaxWidth(960), s.Height(s.Percent(86)), s.Padding(16), s.Gap(12)).
			Children(func() {
				ui.Text(func() string { return a.t("连接", "Connect") }).Style(section)
				ui.Text(dialog.host.Name + " · " + dialog.host.User + "@" + dialog.host.NetworkAddress()).Style(muted)
				renderTerminalView(dialog)
				ui.Text(func() string { return a.terminalStatusLabel(dialog.status.Get()) }).Style(muted)
				ui.Row().Style(s.Justify(s.End)).Children(func() {
					ui.Button(func() string { return a.t("关闭", "Close") }).OnClick(func() { a.hosts.terminal.Set(nil) })
				})
			})
	})
}

func (dialog *hostTerminal) close() {
	dialog.cancel()
	if view := dialog.view.Peek(); view != nil {
		_ = view.Close()
	}
}

func renderTerminalView(dialog *hostTerminal) {
	ui.DynamicOn(dialog.view.Get, func(view *terminal.Terminal) {
		if view != nil {
			terminal.View(view).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Focus()
		}
	})
}

func (a *App) terminalStatusLabel(status string) string {
	switch status {
	case "connecting":
		return a.t("正在建立 SSH 会话…", "Opening SSH session…")
	case "connected":
		return a.t("SSH 已连接", "SSH connected")
	case "exited":
		return a.t("远端会话已结束。", "The remote session ended.")
	case "disconnected":
		return a.t("SSH 会话已断开。", "The SSH session disconnected.")
	case "fingerprint":
		return a.t("请先测试连接并核对主机指纹。", "Test the connection and verify the host fingerprint first.")
	case "credentials":
		return a.t("无法读取 SSH 凭据。请检查主机的认证设置。", "Could not read SSH credentials. Check the host authentication settings.")
	case "shell":
		return a.t("SSH 已连接，但无法启动远端终端。", "SSH connected, but the remote terminal could not start.")
	case "emulator":
		return a.t("无法初始化本机终端组件。", "Could not initialize the terminal component.")
	default:
		return a.hostStatusLabel(hostcheck.Status(status))
	}
}

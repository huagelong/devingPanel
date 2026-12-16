package hostcheck

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/proxy"
)

// Proxy contains the connection configuration and in-memory authentication for one request.
type Proxy struct {
	Kind, Address, Username, Password string
}

var errProxyCredential = errors.New("proxy authentication failed")

func dialRoute(ctx context.Context, target string, route []Proxy) (net.Conn, Status, error) {
	dialer := &net.Dialer{}
	if len(route) == 0 {
		conn, err := dialer.DialContext(ctx, "tcp", target)
		return conn, NetworkUnavailable, err
	}
	if len(route) != 1 {
		return nil, ProxyUnavailable, errors.New("invalid proxy route")
	}
	settings := route[0]
	var conn net.Conn
	var err error
	switch settings.Kind {
	case "http":
		conn, err = dialHTTPProxy(ctx, dialer, target, settings)
	case "socks5":
		var auth *proxy.Auth
		if settings.Username != "" || settings.Password != "" {
			if len(settings.Username) == 0 || len(settings.Username) > 255 || len(settings.Password) == 0 || len(settings.Password) > 255 {
				return nil, ProxyCredential, errProxyCredential
			}
			auth = &proxy.Auth{User: settings.Username, Password: settings.Password}
		}
		var tunnel proxy.Dialer
		tunnel, err = proxy.SOCKS5("tcp", settings.Address, auth, dialer)
		if err == nil {
			conn, err = tunnel.(proxy.ContextDialer).DialContext(ctx, "tcp", target)
		}
		// The pinned SOCKS5 library wraps the negotiation error in net.OpError.
		var opErr *net.OpError
		if errors.As(err, &opErr) && (opErr.Err.Error() == "username/password authentication failed" || opErr.Err.Error() == "no acceptable authentication methods") {
			err = errProxyCredential
		}
	default:
		err = errors.New("unsupported proxy type")
	}
	if errors.Is(err, errProxyCredential) {
		return nil, ProxyCredential, err
	}
	return conn, ProxyUnavailable, err
}

type bufferedProxyConn struct {
	net.Conn
	reader io.Reader
}

func (c bufferedProxyConn) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

func dialHTTPProxy(ctx context.Context, dialer *net.Dialer, target string, settings Proxy) (net.Conn, error) {
	if strings.Contains(settings.Username, ":") {
		return nil, errProxyCredential
	}
	conn, err := dialer.DialContext(ctx, "tcp", settings.Address)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	keep := false
	defer func() {
		stop()
		if !keep {
			_ = conn.Close()
		}
	}()
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Host: target}, Host: target, Header: make(http.Header)}
	if settings.Username != "" || settings.Password != "" {
		token := base64.StdEncoding.EncodeToString([]byte(settings.Username + ":" + settings.Password))
		req.Header.Set("Proxy-Authorization", "Basic "+token)
	}
	if err := req.Write(conn); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(io.LimitReader(conn, 64<<10))
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusProxyAuthRequired {
		return nil, errProxyCredential
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New("HTTP proxy rejected CONNECT")
	}
	if !stop() {
		return nil, ctx.Err()
	}
	// A proxy can send a target banner with the response headers. Keep the
	// bytes already buffered, then read the SSH stream without the header limit.
	buffered, err := reader.Peek(reader.Buffered())
	if err != nil {
		return nil, err
	}
	keep = true
	return bufferedProxyConn{Conn: conn, reader: io.MultiReader(bytes.NewReader(buffered), conn)}, nil
}

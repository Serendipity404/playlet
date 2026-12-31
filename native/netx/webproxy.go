package netx

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// WebProxy lets a verification WebView use a source route while keeping the
// upstream proxy address and credentials out of the browser process.
type WebProxy struct {
	Port  int
	Close func()
}

func (m *Manager) OpenWebProxy(source string, allowedHost func(string) bool) (*WebProxy, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	server := &http.Server{
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 8 * time.Second,
		MaxHeaderBytes:    16 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host, port, err := net.SplitHostPort(r.Host)
			if r.Method != http.MethodConnect || err != nil || port != "443" || !allowedHost(strings.ToLower(host)) {
				http.Error(w, "Verification host not allowed", http.StatusForbidden)
				return
			}
			requestCtx, stop := context.WithTimeout(r.Context(), 15*time.Second)
			defer stop()
			profile, proxied := m.Resolve(source)
			upstream, err := dialWebTunnel(requestCtx, profile, proxied, net.JoinHostPort(host, port))
			if err != nil {
				http.Error(w, "Verification connection failed", http.StatusBadGateway)
				return
			}
			defer upstream.Close()
			client, buffer, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer client.Close()
			disconnect := context.AfterFunc(ctx, func() {
				client.Close()
				upstream.Close()
			})
			defer disconnect()
			if _, err := client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
				return
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = io.Copy(upstream, buffer)
				// Browsers reuse the HTTPS connection until either endpoint closes.
				upstream.Close()
			}()
			_, _ = io.Copy(client, upstream)
			client.Close()
			<-done
		}),
	}
	context.AfterFunc(ctx, func() { _ = server.Close() })
	go func() {
		_ = server.Serve(listener)
		cancel()
	}()
	return &WebProxy{Port: listener.Addr().(*net.TCPAddr).Port, Close: cancel}, nil
}

func dialWebTunnel(ctx context.Context, profile Profile, proxied bool, address string) (net.Conn, error) {
	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	if !proxied {
		return dialer.DialContext(ctx, "tcp", address)
	}
	switch profile.Protocol {
	case ProtoSOCKS4:
		return dialSOCKS4(ctx, dialer, profile, "tcp", address)
	case ProtoSOCKS5:
		return dialSOCKS5(ctx, dialer, profile, "tcp", address)
	}
	proxyAddr := net.JoinHostPort(profile.Host, strconv.Itoa(profile.Port))
	var conn net.Conn
	var err error
	if profile.Protocol == ProtoHTTPS {
		conn, err = (&tls.Dialer{NetDialer: dialer}).DialContext(ctx, "tcp", proxyAddr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", proxyAddr)
	}
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			conn.Close()
		}
	}()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Host: address}, Host: address, Header: make(http.Header)}
	if profile.Username != "" || profile.Password != "" {
		req.SetBasicAuth(profile.Username, profile.Password)
		req.Header.Set("Proxy-Authorization", req.Header.Get("Authorization"))
		req.Header.Del("Authorization")
	}
	if err = req.Write(conn); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CONNECT rejected: HTTP %d", resp.StatusCode)
	}
	_ = conn.SetDeadline(time.Time{})
	ok = true
	return &bufferedTunnel{Conn: conn, reader: reader}, nil
}

type bufferedTunnel struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedTunnel) Read(p []byte) (int, error) { return c.reader.Read(p) }

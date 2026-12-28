package netx

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

func newProfileID(name string, existing map[string]Profile) string {
	base := "proxy"
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			base += string(r)
		}
	}
	if base == "proxy" {
		base = "profile"
	}
	for i := 0; i < 10; i++ {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			b = [4]byte{byte(time.Now().UnixNano()), byte(time.Now().UnixNano() >> 8), byte(len(existing)), 0x5a}
		}
		id := base + "-" + hex.EncodeToString(b[:])
		if _, exists := existing[id]; !exists {
			return id
		}
	}
	return base + "-" + fmt.Sprint(time.Now().UnixNano(), 16)
}

func (m *Manager) clientFor(profile Profile, proxied bool, opts ...Option) *http.Client {
	var co clientOptions
	for _, opt := range opts {
		opt(&co)
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
		TLSClientConfig:       co.tlsConfig,
	}
	if co.tlsConfig != nil {
		transport.TLSClientConfig = co.tlsConfig.Clone()
	}
	if proxied {
		switch profile.Protocol {
		case ProtoHTTP, ProtoHTTPS:
			pu, err := proxyURL(profile)
			if err == nil {
				transport.Proxy = func(req *http.Request) (*url.URL, error) {
					if isLocalHost(req.URL.Hostname()) {
						return nil, nil
					}
					return pu, nil
				}
			}
		case ProtoSOCKS5, ProtoSOCKS4:
			transport.Proxy = nil
			transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				if isLocalHost(splitHostPort(addr)) {
					return dialer.DialContext(ctx, network, addr)
				}
				if profile.Protocol == ProtoSOCKS4 {
					return dialSOCKS4(ctx, dialer, profile, network, addr)
				}
				return dialSOCKS5(ctx, dialer, profile, network, addr)
			}
		}
	}
	client := &http.Client{Transport: transport}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("重定向次数过多")
		}
		if co.allowedHost != nil && !co.allowedHost(req.URL.Hostname()) {
			return errors.New("重定向目标不在允许列表")
		}
		return nil
	}
	return client
}

type directDialer struct{ d *net.Dialer }

func (d directDialer) Dial(network, addr string) (net.Conn, error) {
	return d.d.Dial(network, addr)
}

type contextDialer interface {
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
}

func dialSOCKS5(ctx context.Context, direct *net.Dialer, p Profile, network, addr string) (net.Conn, error) {
	var auth *proxy.Auth
	if p.Username != "" || p.Password != "" {
		auth = &proxy.Auth{User: p.Username, Password: p.Password}
	}
	d, err := proxy.SOCKS5("tcp", net.JoinHostPort(p.Host, fmt.Sprint(p.Port)), auth, directDialer{direct})
	if err != nil {
		return nil, err
	}
	if cd, ok := d.(contextDialer); ok {
		return cd.DialContext(ctx, network, addr)
	}
	type reply struct {
		conn net.Conn
		err  error
	}
	ch := make(chan reply, 1)
	go func() {
		conn, err := d.Dial(network, addr)
		ch <- reply{conn, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.conn, r.err
	}
}

func dialSOCKS4(ctx context.Context, direct *net.Dialer, p Profile, network, addr string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, errors.New("SOCKS4 仅支持 TCP")
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	portNum, err := net.LookupPort("tcp", portStr)
	if err != nil {
		return nil, err
	}
	conn, err := direct.DialContext(ctx, "tcp", net.JoinHostPort(p.Host, fmt.Sprint(p.Port)))
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	}
	req := []byte{4, 1, byte(portNum >> 8), byte(portNum), 0, 0, 0, 1}
	req = append(req, []byte(p.Username)...)
	req = append(req, 0)
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			copy(req[4:8], v4)
		} else {
			copy(req[4:8], []byte{0, 0, 0, 0})
			req = append(req, []byte(host)...)
			req = append(req, 0)
		}
	} else {
		// SOCKS4a: 0.0.0.1 signals that the hostname follows.
		req = append(req, []byte(host)...)
		req = append(req, 0)
	}
	if _, err := conn.Write(req); err != nil {
		_ = conn.Close()
		return nil, err
	}
	resp := make([]byte, 8)
	if _, err := readFull(conn, resp); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if resp[0] != 0 && resp[0] != 4 || resp[1] != 0x5a {
		_ = conn.Close()
		switch resp[1] {
		case 0x5b:
			return nil, errors.New("SOCKS4 请求被拒绝")
		case 0x5c:
			return nil, errors.New("SOCKS4 需要 ident")
		case 0x5d:
			return nil, errors.New("SOCKS4 认证失败")
		default:
			return nil, fmt.Errorf("SOCKS4 连接失败 (%d)", resp[1])
		}
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func readFull(conn net.Conn, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := conn.Read(buf[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

var _ = binary.BigEndian
var _ = tls.VersionTLS12

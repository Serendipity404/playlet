package netx

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestProfileCRUDAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxy.json")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	secret := "very-secret-pass"
	v, err := m.Save(Profile{Name: "Work", Protocol: "socks5h", Host: "127.0.0.1", Port: 1080, Username: "alice"}, &secret)
	if err != nil {
		t.Fatal(err)
	}
	if v.ID == "" || !v.HasAuth || v.Protocol != ProtoSOCKS5 {
		t.Fatalf("unexpected view %+v", v)
	}
	raw, _ := json.Marshal(m.State())
	if strings.Contains(string(raw), secret) {
		t.Fatal("state leaked password")
	}
	// nil password preserves existing secret.
	if _, err := m.Save(Profile{ID: v.ID, Name: "Work2", Protocol: "http", Host: "10.0.0.1", Port: 8080, Username: "alice"}, nil); err != nil {
		t.Fatal(err)
	}
	if p, _ := m.Profile(v.ID); p.Password != secret || p.Name != "Work2" {
		t.Fatalf("password not preserved: %+v", p)
	}
	// empty string clears password.
	empty := ""
	if _, err := m.Save(Profile{ID: v.ID, Name: "Work2", Protocol: "http", Host: "10.0.0.1", Port: 8080, Username: "alice"}, &empty); err != nil {
		t.Fatal(err)
	}
	if p, _ := m.Profile(v.ID); p.Password != "" {
		t.Fatal("password not cleared")
	}
	if err := m.SetDefault(v.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.SetRoute("hongguo", "profile:"+v.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.SetRoute("guipian", RouteDirect); err != nil {
		t.Fatal(err)
	}
	// Reopen persisted state.
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, proxied := reopened.Resolve("hongguo")
	if !proxied || p.ID != v.ID {
		t.Fatalf("route not persisted: %+v %v", p, proxied)
	}
	if _, proxied := reopened.Resolve("guipian"); proxied {
		t.Fatal("direct route not persisted")
	}
	if p, proxied := reopened.Resolve("other"); !proxied || p.ID != v.ID {
		t.Fatal("default inheritance failed")
	}
	if err := reopened.Delete(v.ID); err != nil {
		t.Fatal(err)
	}
	if _, proxied := reopened.Resolve("other"); proxied {
		t.Fatal("default not cleared after delete")
	}
	if _, err := reopened.OpenProfileForTest("missing"); err == nil {
		t.Fatal("expected missing error")
	}
}

func TestValidationAndRouteErrors(t *testing.T) {
	m, _ := Open("")
	cases := []Profile{
		{Name: "", Protocol: "http", Host: "a", Port: 1},
		{Name: "x", Protocol: "ftp", Host: "a", Port: 1},
		{Name: "x", Protocol: "http", Host: "a", Port: 0},
		{Name: "x", Protocol: "http", Host: "a b", Port: 80},
		{Name: "x", Protocol: "socks4", Host: "a", Port: 80, Password: "p"},
	}
	for i, p := range cases {
		if _, err := m.Save(p, nil); err == nil {
			t.Fatalf("case %d should fail", i)
		}
	}
	if err := m.SetDefault("nope"); err == nil {
		t.Fatal("expected default error")
	}
	if err := m.SetRoute("x", "profile:nope"); err == nil {
		t.Fatal("expected route error")
	}
	if err := m.SetRoute("", RouteDirect); err == nil {
		t.Fatal("expected source error")
	}
}

func (m *Manager) OpenProfileForTest(id string) (Profile, error) {
	p, ok := m.Profile(id)
	if !ok {
		return Profile{}, fmt.Errorf("missing profile")
	}
	return p, nil
}

func TestLocalBypass(t *testing.T) {
	for _, h := range []string{"localhost", "127.0.0.1", "192.168.1.2", "10.0.0.1", "::1", "printer.local"} {
		if !isLocalHost(h) {
			t.Fatalf("%s should bypass", h)
		}
	}
	for _, h := range []string{"example.com", "8.8.8.8", "raw.githubusercontent.com"} {
		if isLocalHost(h) {
			t.Fatalf("%s should not bypass", h)
		}
	}
}

func authHeaderOK(r *http.Request, user, pass string) bool {
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	return r.Header.Get("Proxy-Authorization") == want
}

func TestHTTPProxyAuthAndTestProxy(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.String())
		mu.Unlock()
		if !authHeaderOK(r, "u", "p") {
			w.Header().Set("Proxy-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ip":"203.0.113.9"}`))
	}))
	defer srv.Close()
	host, portStr, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port := 0
	fmt.Sscanf(portStr, "%d", &port)
	m, _ := Open("")
	pass := "p"
	v, err := m.Save(Profile{Name: "HttpProxy", Protocol: "http", Host: host, Port: port, Username: "u"}, &pass)
	if err != nil {
		t.Fatal(err)
	}
	res := m.TestProxy(context.Background(), v.ID, "http://example.invalid/ip", 5*time.Second)
	if !res.OK || res.IP != "203.0.113.9" || res.Status != 200 || res.LatencyMs < 0 {
		t.Fatalf("unexpected test result %+v", res)
	}
	// Wrong password should fail with 407.
	bad := "bad"
	v2, err := m.Save(Profile{Name: "Bad", Protocol: "http", Host: host, Port: port, Username: "u"}, &bad)
	if err != nil {
		t.Fatal(err)
	}
	if res := m.TestProxy(context.Background(), v2.ID, "http://example.invalid/ip", 5*time.Second); res.OK {
		t.Fatalf("bad auth unexpectedly succeeded: %+v", res)
	}
	// Local targets must bypass the proxy even when a default proxy is set.
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("direct-local"))
	}))
	defer local.Close()
	if err := m.SetDefault(v.ID); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", local.URL, nil)
	resp, err := m.Client("any").Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "direct-local" {
		t.Fatalf("local request was not bypassed: %s", body)
	}
	// Explicit route direct and profile override.
	pass2 := "p"
	if _, err := m.Save(Profile{ID: "p2", Name: "P2", Protocol: "http", Host: host, Port: port, Username: "u"}, &pass2); err != nil {
		t.Fatal(err)
	}
	_ = m.SetRoute("directsrc", RouteDirect)
	if _, proxied := m.Resolve("directsrc"); proxied {
		t.Fatal("direct route wrong")
	}
	_ = m.SetRoute("specialsrc", "profile:p2")
	if p, proxied := m.Resolve("specialsrc"); !proxied || p.ID != "p2" {
		t.Fatal("profile route wrong")
	}
	mu.Lock()
	requestCount := len(seen)
	mu.Unlock()
	if requestCount < 2 {
		t.Fatalf("proxy not hit as expected: %v", seen)
	}
}

func TestProxyTestErrors(t *testing.T) {
	m, _ := Open("")
	if res := m.TestProxy(context.Background(), "missing", "https://example.com", time.Second); res.Error == "" {
		t.Fatal("missing profile should error")
	}
	if res := m.TestProxy(context.Background(), "", "ftp://example.com", time.Second); res.Error == "" {
		t.Fatal("invalid URL should error")
	}
	// Closed local port -> connection refused.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().(*net.TCPAddr)
	ln.Close()
	pass := ""
	v, err := m.Save(Profile{Name: "Dead", Protocol: "http", Host: "127.0.0.1", Port: addr.Port}, &pass)
	if err != nil {
		t.Fatal(err)
	}
	if res := m.TestProxy(context.Background(), v.ID, "http://example.invalid/", time.Second); res.OK || res.Error == "" {
		t.Fatalf("dead proxy should error: %+v", res)
	}
}

func generateTestCert(t *testing.T, host string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{host},
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

// TestHTTPSConnect verifies CONNECT tunneling with proxy authentication.
func TestHTTPSConnect(t *testing.T) {
	cert, pool := generateTestCert(t, "example.invalid")
	var gotAuth string
	var mu sync.Mutex
	proxyListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxyListener.Close()
	go func() {
		for {
			conn, err := proxyListener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				mu.Lock()
				gotAuth = req.Header.Get("Proxy-Authorization")
				mu.Unlock()
				if !authHeaderOK(req, "u", "secret") {
					_, _ = c.Write([]byte("HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\n\r\n"))
					return
				}
				_, _ = c.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
				tlsConn := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
				if err := tlsConn.Handshake(); err != nil {
					return
				}
				inner, err := http.ReadRequest(bufio.NewReader(tlsConn))
				if err != nil {
					return
				}
				_ = inner
				_, _ = tlsConn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 9\r\nConnection: close\r\n\r\nvia-https"))
			}(conn)
		}
	}()
	host, portStr, _ := net.SplitHostPort(proxyListener.Addr().String())
	port := 0
	fmt.Sscanf(portStr, "%d", &port)
	m, _ := Open("")
	secret := "secret"
	v, err := m.Save(Profile{Name: "Connect", Protocol: "http", Host: host, Port: port, Username: "u"}, &secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetDefault(v.ID); err != nil {
		t.Fatal(err)
	}
	client := m.Client("src", WithTLSConfig(&tls.Config{RootCAs: pool}))
	resp, err := client.Get("https://example.invalid/secure")
	if err != nil {
		t.Fatalf("CONNECT request failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "via-https" {
		t.Fatalf("unexpected CONNECT body %q", body)
	}
	mu.Lock()
	auth := gotAuth
	mu.Unlock()
	if auth == "" {
		t.Fatal("proxy did not receive authorization")
	}
}

func readSOCKSAddr(r io.Reader, atyp byte) (string, error) {
	var host string
	switch atyp {
	case 1:
		b := make([]byte, 4)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		host = net.IP(b).String()
	case 3:
		var n [1]byte
		if _, err := io.ReadFull(r, n[:]); err != nil {
			return "", err
		}
		b := make([]byte, n[0])
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		host = string(b)
	case 4:
		b := make([]byte, 16)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		host = net.IP(b).String()
	default:
		return "", fmt.Errorf("bad atyp %d", atyp)
	}
	p := make([]byte, 2)
	if _, err := io.ReadFull(r, p); err != nil {
		return "", err
	}
	return net.JoinHostPort(host, fmt.Sprint(binary.BigEndian.Uint16(p))), nil
}

func serveCannedHTTP(c net.Conn, body string) {
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	_ = req
	fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
}

func startSOCKS5(t *testing.T, user, pass string) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				hdr := make([]byte, 2)
				if _, err := io.ReadFull(c, hdr); err != nil || hdr[0] != 5 {
					return
				}
				methods := make([]byte, hdr[1])
				if _, err := io.ReadFull(c, methods); err != nil {
					return
				}
				needAuth := user != "" || pass != ""
				method := byte(0)
				if needAuth {
					method = 2
				}
				_, _ = c.Write([]byte{5, method})
				if needAuth {
					if method == 0 || method != 2 {
						return
					}
					ver := make([]byte, 2)
					if _, err := io.ReadFull(c, ver); err != nil || ver[0] != 1 {
						return
					}
					u := make([]byte, ver[1])
					if _, err := io.ReadFull(c, u); err != nil {
						return
					}
					pl := make([]byte, 1)
					if _, err := io.ReadFull(c, pl); err != nil {
						return
					}
					pw := make([]byte, pl[0])
					if _, err := io.ReadFull(c, pw); err != nil {
						return
					}
					if string(u) != user || string(pw) != pass {
						_, _ = c.Write([]byte{1, 1})
						return
					}
					_, _ = c.Write([]byte{1, 0})
				}
				req := make([]byte, 4)
				if _, err := io.ReadFull(c, req); err != nil || req[0] != 5 || req[1] != 1 {
					return
				}
				if _, err := readSOCKSAddr(c, req[3]); err != nil {
					return
				}
				_, _ = c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				serveCannedHTTP(c, "via-socks5")
			}(c)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func TestSOCKS5Auth(t *testing.T) {
	addr, stop := startSOCKS5(t, "user", "pw")
	defer stop()
	host, portStr, _ := net.SplitHostPort(addr)
	port := 0
	fmt.Sscanf(portStr, "%d", &port)
	m, _ := Open("")
	pw := "pw"
	v, err := m.Save(Profile{Name: "S5", Protocol: "socks5", Host: host, Port: port, Username: "user"}, &pw)
	if err != nil {
		t.Fatal(err)
	}
	_ = m.SetDefault(v.ID)
	client := m.Client("src")
	resp, err := client.Get("http://example.invalid/via-socks5")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "via-socks5" {
		t.Fatalf("unexpected body %q", body)
	}
	// Wrong password.
	bad := "wrong"
	v2, _ := m.Save(Profile{Name: "S5bad", Protocol: "socks5", Host: host, Port: port, Username: "user"}, &bad)
	_ = m.Delete(v.ID)
	_ = m.SetDefault(v2.ID)
	if _, err := m.Client("src").Get("http://example.invalid/"); err == nil {
		t.Fatal("wrong SOCKS5 credentials should fail")
	}
}

func startSOCKS4a(t *testing.T, expectUser string, reject bool) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				hdr := make([]byte, 8)
				if _, err := io.ReadFull(c, hdr); err != nil || hdr[0] != 4 || hdr[1] != 1 {
					return
				}
				readCString := func() (string, error) {
					var out []byte
					var b [1]byte
					for {
						if _, err := io.ReadFull(c, b[:]); err != nil {
							return "", err
						}
						if b[0] == 0 {
							return string(out), nil
						}
						out = append(out, b[0])
					}
				}
				user, err := readCString()
				if err != nil {
					return
				}
				if hdr[4] == 0 && hdr[5] == 0 && hdr[6] == 0 && hdr[7] == 1 {
					if _, err := readCString(); err != nil { // domain
						return
					}
				}
				if reject || user != expectUser {
					_, _ = c.Write([]byte{0, 0x5b, 0, 0, 0, 0, 0, 0})
					return
				}
				_, _ = c.Write([]byte{0, 0x5a, 0, 0, 0, 0, 0, 0})
				serveCannedHTTP(c, "via-socks4")
			}(c)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func TestSOCKS4a(t *testing.T) {
	addr, stop := startSOCKS4a(t, "ident", false)
	defer stop()
	host, portStr, _ := net.SplitHostPort(addr)
	port := 0
	fmt.Sscanf(portStr, "%d", &port)
	m, _ := Open("")
	v, err := m.Save(Profile{Name: "S4", Protocol: "socks4a", Host: host, Port: port, Username: "ident"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = m.SetDefault(v.ID)
	resp, err := m.Client("src").Get("http://example.invalid/s4")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "via-socks4" {
		t.Fatalf("unexpected body %q", body)
	}
	addr2, stop2 := startSOCKS4a(t, "ident", true)
	defer stop2()
	h2, p2, _ := net.SplitHostPort(addr2)
	pn := 0
	fmt.Sscanf(p2, "%d", &pn)
	v2, err := m.Save(Profile{ID: "s4reject", Name: "S4R", Protocol: "socks4", Host: h2, Port: pn, Username: "ident"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = m.SetDefault(v2.ID)
	if _, err := m.Client("src").Get("http://example.invalid/s4"); err == nil {
		t.Fatal("SOCKS4 reject should fail")
	}
}

func TestAllowedHostRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	m, _ := Open("")
	client := m.Client("src", WithAllowedHost(func(host string) bool { return host == "allowed.invalid" }))
	req, _ := http.NewRequest("GET", redirect.URL, nil)
	if _, err := client.Do(req); err == nil {
		t.Fatal("redirect to disallowed host should fail")
	}
}

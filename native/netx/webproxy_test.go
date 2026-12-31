package netx

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestRoutedClientUsesUpdatedProfile(t *testing.T) {
	m, _ := Open("")
	proxy := func(name string) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, name)
		}))
		t.Cleanup(server.Close)
		addr := server.Listener.Addr().(*net.TCPAddr)
		p, err := m.Save(Profile{Name: name, Protocol: ProtoHTTP, Host: addr.IP.String(), Port: addr.Port}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	first, second := proxy("first"), proxy("second")
	client := m.RoutedClient("example")
	for _, step := range []struct{ id, body string }{{first, "first"}, {second, "second"}} {
		if err := m.SetRoute("example", "profile:"+step.id); err != nil {
			t.Fatal(err)
		}
		resp, err := client.Get("http://example.invalid/")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(body) != step.body {
			t.Fatalf("want %q, got %q (%v)", step.body, body, err)
		}
	}
}

func TestWebProxyUsesSourceRouteAndRestrictsDestinations(t *testing.T) {
	m, _ := Open("")
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "supjav.com:443" || !authHeaderOK(r, "fixture", "password") {
			http.Error(w, "bad CONNECT", http.StatusUnauthorized)
			return
		}
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\ntunnel")
	}))
	defer proxy.Close()
	addr := proxy.Listener.Addr().(*net.TCPAddr)
	password := "password"
	p, err := m.Save(Profile{Name: "fixture", Protocol: ProtoHTTP, Host: addr.IP.String(), Port: addr.Port, Username: "fixture"}, &password)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetRoute("supjav", "profile:"+p.ID); err != nil {
		t.Fatal(err)
	}
	bridge, err := m.OpenWebProxy("supjav", func(host string) bool { return host == "supjav.com" })
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.Close()
	for _, scenario := range []struct {
		host string
		code int
	}{{"supjav.com:443", 200}, {"other.invalid:443", 403}, {"supjav.com:80", 403}} {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", bridge.Port), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Host: scenario.host}, Host: scenario.host}
		if err = req.Write(conn); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		reader := bufio.NewReader(conn)
		resp, err := http.ReadResponse(reader, req)
		if err != nil || resp.StatusCode != scenario.code {
			conn.Close()
			t.Fatalf("%s: want HTTP %d, got %v (%v)", scenario.host, scenario.code, resp, err)
		}
		if scenario.code == 200 {
			buf := make([]byte, len("tunnel"))
			if _, err := io.ReadFull(reader, buf); err != nil || string(buf) != "tunnel" {
				conn.Close()
				t.Fatalf("tunnel bytes: %q (%v)", buf, err)
			}
		}
		conn.Close()
	}
}

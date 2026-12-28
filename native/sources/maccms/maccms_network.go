package maccms

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var errMacURL = errors.New("MacCMS 仅支持公网 HTTP 或 HTTPS 地址")

var macIPv6Global = netip.MustParsePrefix("2000::/3")

// IsGlobalUnicast also accepts documentation, transition and shared networks.
var macReserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"), // Azure platform virtual address
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func macPublic(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !macIPv6Global.Contains(ip)) {
		return false
	}
	for _, prefix := range macReserved {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

var macDNSLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func macValidHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return macPublic(ip)
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	labels := strings.Split(host, ".")
	if len(host) > 253 || len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if !macDNSLabel.MatchString(label) {
			return false
		}
	}
	tld := labels[len(labels)-1]
	return tld[0] >= 'a' && tld != "localhost" && tld != "local" && tld != "internal" && !strings.HasSuffix(host, ".home.arpa")
}

func macValidURL(u *url.URL) bool {
	if u == nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if strings.ContainsAny(u.String(), "\\\r\n\t ") || strings.HasSuffix(u.Host, ":") || !macValidHost(u.Hostname()) {
		return false
	}
	if strings.HasPrefix(u.Host, "[") && !strings.Contains(u.Hostname(), ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	return true
}

type macNetwork struct {
	lookup func(context.Context, string, string) ([]netip.Addr, error)
	dial   func(context.Context, string, string) (net.Conn, error)
}

func macDefaultNetwork() macNetwork {
	return macNetwork{lookup: net.DefaultResolver.LookupNetIP, dial: (&net.Dialer{Timeout: 5 * time.Second}).DialContext}
}

func (n macNetwork) addresses(ctx context.Context, host string) ([]netip.Addr, error) {
	if !macValidHost(host) {
		return nil, errMacURL
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip.Unmap()}, nil
	}
	ips, err := n.lookup(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("MacCMS 域名解析失败")
	}
	for _, ip := range ips {
		if !macPublic(ip) {
			return nil, errMacURL
		}
	}
	return ips, nil
}

func (n macNetwork) dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errMacURL
	}
	ips, err := n.addresses(ctx, host)
	if err != nil {
		return nil, err
	}
	// Dial numeric addresses only. A second hostname lookup could rebind to a local IP.
	for _, ip := range ips {
		var conn net.Conn
		conn, err = n.dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil || ctx.Err() != nil {
			return conn, err
		}
	}
	return nil, err
}

func (n macNetwork) client() *http.Client {
	return &http.Client{

		Transport: &http.Transport{DialContext: n.dialPublic, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 || !macValidURL(req.URL) || (via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https") {
				return errMacURL
			}
			req.Header.Del("Referer")
			return nil
		},
	}
}

// Limit DNS work triggered by a single untrusted list of covers or media routes.
func (n macNetwork) publicHosts(ctx context.Context) func(*url.URL) bool {
	checked := make(map[string]bool)
	return func(u *url.URL) bool {
		host := strings.ToLower(u.Hostname())
		if ok, found := checked[host]; found {
			return ok
		}
		if len(checked) >= 32 || ctx.Err() != nil {
			return false
		}
		_, err := n.addresses(ctx, host)
		checked[host] = err == nil
		return err == nil
	}
}

// Client keeps DNS resolution on the selected proxy. Direct connections use
// the validated numeric dialer, including after redirects.
func (p *Provider) Client(u *url.URL) (*http.Client, error) {
	if !macValidURL(u) {
		return nil, errMacURL
	}
	if p.routes != nil {
		if profile, proxied := p.routes.Resolve(p.id); proxied {
			c, err := p.routes.ClientForProfile(profile.ID)
			if err != nil {
				return nil, err
			}
			c.CheckRedirect = p.client.CheckRedirect
			return c, nil
		}
	}
	return p.client, nil
}
func (p *Provider) publicHosts(ctx context.Context) func(*url.URL) bool {
	if p.routes != nil {
		if _, proxied := p.routes.Resolve(p.id); proxied {
			return macValidURL
		}
	}
	return p.network.publicHosts(ctx)
}

package lansync

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"runtime"
	"strings"
	"time"
)

const handshakeTimeout = 8 * time.Second

var errPair = errors.New("配对失败")

// A fixed-size invitation contains no hostname or persistent device identity.
// Only the initiating screen gets the secret, and only while waiting.
type invitation struct {
	Version byte
	IP      [4]byte
	Port    uint16
	Expires int64
	Pin     [sha256.Size]byte
	Secret  [16]byte
}

func (i invitation) deadline() time.Time { return time.UnixMilli(i.Expires) }

func (i invitation) encode() string {
	b := make([]byte, binary.Size(i))
	binary.Encode(b, binary.BigEndian, i)
	return base64.RawURLEncoding.EncodeToString(b)
}

func parseCode(code string, loopback bool) (invitation, error) {
	var i invitation
	if len(code) > 128 {
		return i, errPair
	}
	code = strings.TrimSpace(code)
	if len(code) != base64.RawURLEncoding.EncodedLen(binary.Size(i)) {
		return i, errPair
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(code)
	if err != nil {
		return i, errPair
	}
	if _, err := binary.Decode(b, binary.BigEndian, &i); err != nil {
		return i, errPair
	}
	remaining := time.Until(i.deadline())
	ip := netip.AddrFrom4(i.IP)
	if i.Version != 1 || i.Port == 0 || remaining <= 0 || remaining > lifetime+30*time.Second ||
		(!loopback && !ip.IsPrivate()) || (loopback && ip != netip.MustParseAddr("127.0.0.1")) {
		return invitation{}, errPair
	}
	return i, nil
}

// Bind to a concrete address. For outgoing connections require a directly
// connected private network too, so a pasted code cannot select a WAN route.
func localNetwork(loopback bool, peer net.IP) (*net.IPNet, error) {
	if loopback {
		return &net.IPNet{IP: net.IPv4(127, 0, 0, 1).To4(), Mask: net.CIDRMask(8, 32)}, nil
	}
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		n, ok := addr.(*net.IPNet)
		if ok && n.IP.To4() != nil && n.IP.IsPrivate() && (peer == nil || n.Contains(peer)) {
			return n, nil
		}
	}
	// Android can deny the netlink dump used by InterfaceAddrs. Ask the
	// kernel which local address it would use for link-local multicast.
	// No datagram is sent. Limit this fallback to private IPv4 neighbours.
	if runtime.GOOS == "android" && len(addrs) == 0 {
		conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(224, 0, 0, 1), Port: 9})
		if err == nil {
			defer conn.Close()
			n := &net.IPNet{IP: conn.LocalAddr().(*net.UDPAddr).IP, Mask: net.CIDRMask(24, 32)}
			if n.IP.IsPrivate() && (peer == nil || n.Contains(peer)) {
				return n, nil
			}
		}
	}
	return nil, errPair
}

type hostConfig struct {
	listener *net.TCPListener
	network  *net.IPNet
	cert     tls.Certificate
}

func listen(loopback bool, expires time.Time) (*hostConfig, invitation, error) {
	var i invitation
	network, err := localNetwork(loopback, nil)
	if err != nil {
		return nil, i, err
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, i, err
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: expires,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		return nil, i, err
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: network.IP})
	if err != nil {
		return nil, i, err
	}
	if err = ln.SetDeadline(expires); err != nil {
		ln.Close()
		return nil, i, err
	}
	i = invitation{Version: 1, IP: [4]byte(network.IP.To4()), Port: uint16(ln.Addr().(*net.TCPAddr).Port), Expires: expires.UnixMilli(), Pin: sha256.Sum256(der)}
	rand.Read(i.Secret[:])
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return &hostConfig{listener: ln, network: network, cert: cert}, i, nil
}

func (i invitation) connect(ctx context.Context, host *hostConfig, loopback bool) (net.Conn, error) {
	if host != nil {
		// Exactly one attempt, even if authentication fails.
		c, err := host.listener.Accept()
		host.listener.Close()
		if err != nil {
			return nil, err
		}
		peer := c.RemoteAddr().(*net.TCPAddr).IP
		if !host.network.Contains(peer) || (!loopback && !peer.IsPrivate()) {
			c.Close()
			return nil, errPair
		}
		return c, nil
	}
	ip := net.IP(i.IP[:])
	network, err := localNetwork(loopback, ip)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: handshakeTimeout, LocalAddr: &net.TCPAddr{IP: network.IP}}
	addr := net.TCPAddr{IP: ip, Port: int(i.Port)}
	return dialer.DialContext(ctx, "tcp4", addr.String())
}

func (i invitation) secure(raw net.Conn, host *hostConfig) *tls.Conn {
	config := &tls.Config{MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true}
	if host != nil {
		config.Certificates = []tls.Certificate{host.cert}
		return tls.Server(raw, config)
	}
	// This ephemeral certificate has no DNS identity. Verify the entire DER
	// against the out-of-band pin inside the handshake, before sending a secret.
	config.InsecureSkipVerify = true
	config.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) != 1 || sha256.Sum256(cs.PeerCertificates[0].Raw) != i.Pin {
			return errPair
		}
		return nil
	}
	return tls.Client(raw, config)
}

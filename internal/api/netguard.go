package api

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// errBlockedAddr se devuelve al intentar conectarse a una dirección no pública.
var errBlockedAddr = errors.New("dirección no permitida (red privada, loopback o metadata)")

// publicOnly rechaza conexiones a direcciones que no son de Internet: evita que el servicio
// se use para llegar a la red interna de Cloud Run o al servidor de metadata (SSRF).
// Se evalúa en cada conexión, después de resolver DNS, así que también cubre redirecciones.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("%w: %s", errBlockedAddr, host)
	}
	if !allowedIP(ip.Unmap()) {
		return fmt.Errorf("%w: %s", errBlockedAddr, ip)
	}
	return nil
}

var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("64:ff9b::/96"), // NAT64
}

func allowedIP(ip netip.Addr) bool {
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// safeClient es el cliente HTTP de los trabajos: solo IPs públicas, con timeouts y pocas redirecciones.
func safeClient(timeout time.Duration, hostAllowed func(string) bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: timeout,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       30 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("demasiadas redirecciones")
			}
			if !hostAllowed(req.URL.Hostname()) {
				return fmt.Errorf("redirección a un host no permitido: %s", req.URL.Hostname())
			}
			return nil
		},
	}
}

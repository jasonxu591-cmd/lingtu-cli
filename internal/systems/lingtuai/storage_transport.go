package lingtuai

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/download"
)

// Each PUT has its own transport and a single request body. Only TCP dialing
// falls back across addresses, before any request bytes have been submitted.
type storageTransport struct {
	proxy func(*http.Request) (*url.URL, error)
}

func (s storageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := req.URL.Hostname()
	ips, err := download.PublicAddresses(req.Context(), host)
	if err != nil {
		req.Body.Close()
		return nil, err
	}
	return s.roundTripPublic(req, ips, &http.Transport{DisableKeepAlives: true, DisableCompression: true})
}

func (s storageTransport) roundTripPublic(req *http.Request, ips []net.IPAddr, transport *http.Transport) (*http.Response, error) {
	proxy, err := s.proxy(req)
	if err != nil {
		req.Body.Close()
		return nil, err
	}
	port := req.URL.Port()
	if port == "" {
		port = "443"
	}
	if proxy == nil {
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialStorage(ctx, network, ips, port)
		}
	} else {
		// CONNECT to the vetted IP. Keep the signed Host header and use the
		// original hostname for SNI and certificate verification inside the tunnel.
		host := req.URL.Hostname()
		req = req.Clone(req.Context())
		req.Host = req.URL.Host
		req.URL.Host = net.JoinHostPort(ips[0].String(), port)
		transport.Proxy = http.ProxyURL(proxy)
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{}
		}
		transport.TLSClientConfig.ServerName = host
		if proxy.Scheme == "https" {
			// The outer TLS connection authenticates the proxy's own hostname.
			transport.DialTLSContext = (&tls.Dialer{}).DialContext
		}
	}
	return transport.RoundTrip(req)
}

func dialStorage(ctx context.Context, network string, ips []net.IPAddr, port string) (net.Conn, error) {
	var err error
	for i, ip := range ips {
		var dialer net.Dialer
		// Leave time for alternative routes. The last route and TLS handshake
		// use the request deadline rather than imposing a second 15s limit.
		if i < len(ips)-1 {
			dialer.Timeout = 3 * time.Second
		}
		var conn net.Conn
		conn, err = dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, err
}

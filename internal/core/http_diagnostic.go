package core

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"syscall"
)

type proxyConnectError struct{ status int }

func (*proxyConnectError) Error() string { return "HTTP proxy rejected CONNECT" }

var apiTransport = func() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, response *http.Response) error {
		if response.StatusCode != http.StatusOK {
			return &proxyConnectError{status: response.StatusCode}
		}
		return nil
	}
	return transport
}()

// DescribeHTTPFailure reports fixed descriptions only. Transport errors may contain full URLs,
// proxy credentials, internal addresses, or arbitrary remote text.
func DescribeHTTPFailure(err error, failure *Error) {
	var proxy *proxyConnectError
	var dns *net.DNSError
	var op *net.OpError
	var timeout net.Error
	var certificate *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	switch {
	case errors.Is(err, context.Canceled):
		failure.Code, failure.Message = "HTTP_CANCELED", "HTTP 请求已取消"
	case errors.As(err, &proxy):
		failure.HTTPStatus = proxy.status
		failure.Code, failure.Message = "HTTP_PROXY_CONNECT", "HTTP 代理拒绝建立连接，请检查代理设置"
		if proxy.status == http.StatusProxyAuthRequired {
			failure.Code, failure.Message = "HTTP_PROXY_AUTH_REQUIRED", "HTTP 代理要求认证，请检查代理登录和配置"
		}
	case errors.As(err, &op) && op.Op == "proxyconnect":
		failure.Code, failure.Message = "HTTP_PROXY_CONNECT", "无法连接 HTTP 代理，请检查代理地址及网络"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		failure.Code, failure.Message = "HTTP_TIMEOUT", "HTTP 请求超时"
	case errors.As(err, &dns):
		failure.Code, failure.Message = "HTTP_DNS", "DNS 解析失败，请检查网络的 DNS 设置"
	case errors.As(err, &certificate):
		failure.Code, failure.Message = "HTTP_TLS_CERTIFICATE", "TLS 证书验证失败，请检查系统时间和受信任证书"
	case errors.As(err, &record), errors.As(err, &alert):
		failure.Code, failure.Message = "HTTP_TLS", "TLS 握手失败，请检查 HTTPS 连接"
	case errors.Is(err, syscall.ECONNREFUSED):
		failure.Code, failure.Message = "HTTP_CONNECTION_REFUSED", "服务器连接被拒绝"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ECONNABORTED), errors.Is(err, syscall.EPIPE), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		failure.Code, failure.Message = "HTTP_CONNECTION_CLOSED", "HTTP 连接中断，未能完整收到响应"
	case errors.As(err, &op):
		failure.Code, failure.Message = "HTTP_CONNECTION", "无法完成网络连接，请检查网络及防火墙设置"
	default:
		failure.Code = "HTTP_TRANSPORT"
	}
}

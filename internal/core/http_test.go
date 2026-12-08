package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPTransportDiagnosticUsesPublicMessages(t *testing.T) {
	for _, test := range []struct {
		name, code string
		cause      error
	}{
		{"timeout", "HTTP_TIMEOUT", context.DeadlineExceeded},
		{"dns", "HTTP_DNS", &net.DNSError{Err: "private.example", Name: "private.example"}},
		{"proxy", "HTTP_PROXY_CONNECT", &net.OpError{Op: "proxyconnect", Err: errors.New("private.example")}},
		{"closed", "HTTP_CONNECTION_CLOSED", io.ErrUnexpectedEOF},
		{"unknown", "HTTP_TRANSPORT", errors.New("private.example")},
	} {
		t.Run(test.name, func(t *testing.T) {
			failure := &Error{}
			DescribeHTTPFailure(&url.Error{Op: "Get", URL: "https://private.example/?token=private-token", Err: test.cause}, failure)
			raw, _ := json.Marshal(failure)
			if failure.Code != test.code || strings.Contains(string(raw), "private") {
				t.Fatalf("%s", raw)
			}
		})
	}
}

func TestHTTPProxyAndTLSReturnSafeDiagnostics(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			t.Errorf("got proxy method %s", r.Method)
		}
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	tlsServer := httptest.NewTLSServer(http.NotFoundHandler())
	defer tlsServer.Close()
	client := NewClient(tlsServer.URL, "fixture-key", "Authorization", "fixture", "test")
	transport := apiTransport.Clone()
	defer transport.CloseIdleConnections()
	transport.Proxy = http.ProxyURL(proxyURL)
	client.HTTP.Transport = transport
	var out any
	failure := Classify(client.JSON(t.Context(), http.MethodGet, "/accounts", nil, &out))
	if failure.Type != "network" || failure.Stage != "http_request" || failure.Code != "HTTP_PROXY_AUTH_REQUIRED" || failure.HTTPStatus != 407 {
		t.Fatalf("%+v", *failure)
	}
	failure = Classify(client.JSON(t.Context(), http.MethodPost, "/accounts", nil, &out))
	if failure.Type != "outcome_unknown" || failure.Retryable {
		t.Fatalf("%+v", *failure)
	}
	client.HTTP.Transport = apiTransport
	failure = Classify(client.JSON(t.Context(), http.MethodGet, "/accounts", nil, &out))
	if failure.Code != "HTTP_TLS_CERTIFICATE" || failure.HTTPStatus != 0 {
		t.Fatalf("%+v", *failure)
	}
}

func TestRequestsNeverReplayAndDoNotFollowRedirects(t *testing.T) {
	var calls, leaks atomic.Int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaks.Add(1) }))
	defer sink.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	c := NewClient(server.URL, "ltak_secret", "Authorization", "fixture", "test")
	var out any
	if err := c.JSON(context.Background(), "POST", "/generate", map[string]string{"prompt": "private"}, &out); err == nil {
		t.Fatal("redirect must fail")
	}
	if calls.Load() != 1 || leaks.Load() != 0 {
		t.Fatalf("calls=%d leaks=%d", calls.Load(), leaks.Load())
	}
}
func TestAmbiguousSubmissionAndSensitiveBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("not JSON secret-key")) }))
	defer server.Close()
	c := NewClient(server.URL, "secret-key", "Authorization", "fixture", "test")
	var out any
	err := c.JSON(context.Background(), "POST", "/generate", nil, &out)
	if Classify(err).Type != "outcome_unknown" {
		t.Fatalf("%v", err)
	}
	b, _ := json.Marshal(Classify(err))
	if strings.Contains(string(b), "secret-key") {
		t.Fatal("body leaked")
	}
}
func TestRateLimitAndTimeout(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "42")
		w.Header().Set("X-Request-ID", "req-1")
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"code":"LIMITED"},"message":"secret-key"}`))
	}))
	defer s.Close()
	c := NewClient(s.URL, "secret-key", "Authorization", "fixture", "test")
	var v any
	e := Classify(c.JSON(context.Background(), "GET", "/tasks/1", nil, &v))
	if e.Type != "rate_limit" || e.RetryAfter != 42 || e.RequestID != "req-1" || !e.Retryable || calls.Load() != 1 {
		t.Fatalf("%+v calls=%d", e, calls.Load())
	}
}
func TestOriginPolicy(t *testing.T) {
	for _, raw := range []string{"http://example.com", "https://user:password@example.com", "https://example.com/path", "https://example.com?token=secret", "//example.com", "http://127.0.0.1:1234"} {
		if ValidateOrigin(raw, "production") == nil {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"http://127.0.0.1:1234", "http://[::1]:1234", "https://api.example.com"} {
		if err := ValidateOrigin(raw, "development"); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	if RetryAfter("not a delay", time.Now()) != 0 {
		t.Fatal("bad retry value accepted")
	}
}

func TestOrganizationContextCoversAllIdeaTransportsAndRejectsInvalidScope(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Organization-Id") != "org-a" || r.Header.Get("Authorization") != "Bearer ltak_fixture" {
			t.Error("organization or identity missing")
		}
		if r.URL.Path == "/text" {
			w.Header().Set("Content-Type", "text/markdown")
			w.Write([]byte("content"))
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer server.Close()
	c := NewClient(server.URL, "ltak_fixture", "Authorization", "create", "test")
	c.Organization = "org-a"
	var out any
	if err := c.JSON(context.Background(), "GET", "/json", nil, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := c.TextHeaders(context.Background(), "GET", "/text", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.MultipartFile(context.Background(), "/upload", "image.png", []byte("fixture"), &out); err != nil {
		t.Fatal(err)
	}
	c.Organization = "org\r\ninjected"
	if err := c.JSON(context.Background(), "GET", "/json", nil, &out); err == nil {
		t.Fatal("invalid organization accepted")
	}
	c.Organization = "org-a"
	c.Service = "audio"
	if err := c.JSON(context.Background(), "GET", "/json", nil, &out); err == nil {
		t.Fatal("organization leaked to another service")
	}
	if calls.Load() != 3 {
		t.Fatal(calls.Load())
	}
}

func TestSafeDiagnosticText(t *testing.T) {
	value := SafeDiagnosticText(`额度不足 Authorization: Bearer hidden-session api_key="other-key" client_secret=private-secret cookie=session-cookie https://cdn.example/a?signature=signed-url actual-key`+"\n\x1b\u202e", "actual-key")
	for _, secret := range []string{"hidden-session", "other-key", "private-secret", "session-cookie", "signed-url", "actual-key", "cdn.example", "\n", "\x1b", "\u202e"} {
		if strings.Contains(value, secret) {
			t.Fatalf("diagnostic leaked %q: %s", secret, value)
		}
	}
	if !strings.Contains(value, "额度不足") {
		t.Fatal(value)
	}
	if len([]rune(SafeDiagnosticText(strings.Repeat("错", 600), ""))) != 512 {
		t.Fatal("diagnostic must be bounded")
	}
}

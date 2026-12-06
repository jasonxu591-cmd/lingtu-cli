package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTextUsesSameAuthenticationLimitsAndErrorPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get("Idempotency-Key") != "read-1" {
			t.Error("text path lost auth or operation header")
		}
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			w.Write([]byte("# 正文\n"))
		case "/large":
			w.Header().Set("Content-Type", "text/markdown")
			w.Write([]byte(strings.Repeat("x", MaxJSON+1)))
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<h1>Login</h1>"))
		default:
			w.WriteHeader(402)
			w.Write([]byte(`{"error":"private text","code":"QUOTA_EXCEEDED","quota":{"metric":"agent","remaining":0,"limit":100,"resetAt":"2026-10-27T00:00:00+08:00"},"membershipUrl":"/membership"}`))
		}
	}))
	defer server.Close()
	c := NewClient(server.URL, "fixture-key", "Authorization", "fixture", "test")
	headers := map[string]string{"Idempotency-Key": "read-1"}
	content, err := c.TextHeaders(context.Background(), "GET", "/ok", headers)
	if err != nil || content != "# 正文\n" {
		t.Fatal(content, err)
	}
	for _, path := range []string{"/large", "/html"} {
		if _, err = c.TextHeaders(context.Background(), "GET", path, headers); err == nil || Classify(err).Type != "invalid_response" {
			t.Fatal(path, err)
		}
	}
	_, err = c.TextHeaders(context.Background(), "GET", "/quota", headers)
	e := Classify(err)
	if e.Type != "quota" || e.Quota == nil || e.Quota.Remaining != 0 || e.MembershipURL != server.URL+"/membership" {
		t.Fatalf("%+v", e)
	}
}

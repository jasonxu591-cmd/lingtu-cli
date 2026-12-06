package lingtuai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func TestCheckBindingContract(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		pending    bool
		key, kind  string
	}{
		{"pending", `{"code":-1,"message":"请先绑定apiKey","data":null}`, 200, true, "", ""},
		{"approved", `{"code":0,"data":{"key":"sk-test","createdAt":"2026-06-25 14:30:34"}}`, 200, false, "sk-test", ""},
		{"other business error", `{"code":-1,"message":"secret-token"}`, 200, false, "", "api"},
		{"pending with payload", `{"code":-1,"message":"请先绑定apiKey","data":{"key":"sk-secret"}}`, 200, false, "", "api"},
		{"no code", `{"data":{"key":"sk-test"}}`, 200, false, "", "invalid_response"},
		{"null data", `{"code":0,"data":null}`, 200, false, "", "invalid_response"},
		{"empty key", `{"code":0,"data":{"key":""}}`, 200, false, "", "invalid_response"},
		{"wrong key type", `{"code":0,"data":{"key":123}}`, 200, false, "", "invalid_response"},
		{"invalid json", `secret-token`, 200, false, "", "invalid_response"},
		{"authentication", `{"code":"secret-token"}`, 401, false, "", "authentication"},
		{"rate limit", `{}`, 429, false, "", "rate_limit"},
		{"server error", `{}`, 503, false, "", "api"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				q := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != "/v1/apiKeyBind/check" || q.Get("platform") != "LOCAL" || q.Get("externUid") != "id +/&" || q.Get("token") != "secret-token" || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
					t.Error("wrong binding request")
				}
				w.Header().Set("X-Request-ID", "secret-token")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client := New(core.NewClient(server.URL, "", "x-api-key", "lingtuai", "test"), "testing")
			key, pending, err := client.CheckBinding(context.Background(), "id +/&", "secret-token")
			if calls != 1 || key != tc.key || pending != tc.pending {
				t.Fatal("unexpected binding result")
			}
			if tc.kind == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || core.Classify(err).Type != tc.kind {
				t.Fatal("wrong error", err)
			}
			if err != nil {
				e := core.Classify(err)
				if strings.Contains(fmt.Sprintf("%+v", e), "secret-token") || e.Retryable || e.RequestID != "" {
					t.Fatal("unsafe failure")
				}
			}
		})
	}
}

func TestCheckBindingDoesNotRedirectOrSendExistingKey(t *testing.T) {
	redirected := 0
	sink := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected++ }))
	defer sink.Close()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := New(core.NewClient(server.URL, "", "x-api-key", "lingtuai", "test"), "testing")
	if _, _, err := client.CheckBinding(context.Background(), "id", "token"); err == nil || calls != 1 || redirected != 0 {
		t.Fatal("redirect followed")
	}
	client.API.Key = "sk-existing"
	if _, _, err := client.CheckBinding(context.Background(), "id", "token"); err == nil || calls != 1 {
		t.Fatal("credential-bearing pickup allowed")
	}
}

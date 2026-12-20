package lingtuai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishTransportPreservesIdentityAndRepeatedQuery(t *testing.T) {
	c := api(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ai-test-key" || r.Header.Get("Authorization") != "" {
			t.Error("wrong auth")
		}
		if r.URL.Path != "/openapi/creatorAccount/pageList" || len(r.URL.Query()["usernames"]) != 2 || r.URL.Query().Get("valid") != "true" {
			t.Error(r.URL.String())
		}
		fmt.Fprint(w, `{"code":0,"data":{"list":[{"id":9007199254740993,"creatorId":"gid"}]}}`)
	})
	out, e := c.Publish(context.Background(), "GET", "/openapi/creatorAccount/pageList", map[string]any{"pageNumber": json.Number("1"), "pageSize": json.Number("20"), "valid": true, "usernames": []any{"a+b", "second"}})
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), "9007199254740993") {
		t.Fatal(string(raw))
	}
}
func TestPublishRejectsUnregisteredRoutesAndCredentials(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		p            map[string]any
	}{
		{"GET", "https://other.example/openapi/creatorPost/detail", map[string]any{}},
		{"GET", "/admin/creator/post/detail", map[string]any{"postId": "p"}},
		{"POST", "/openapi/creatorPost/cancel", map[string]any{}},
		{"GET", "/openapi/creatorPost/detail", map[string]any{"postId": "p", "options": map[string]any{"Authorization": "secret"}}},
		{"POST", "/v1/relay/chat/completions", map[string]any{"model": "m", "messages": []any{}, "stream": true}},
	} {
		if ValidatePublish(tc.method, tc.path, tc.p) == nil {
			t.Fatal("accepted invalid route or payload", tc.path)
		}
	}
}
func TestPublishWritesOnceOnLostResponseAndRelayShape(t *testing.T) {
	requests := 0
	c := api(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path == "/v1/relay/chat/completions" {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"schedule"}}]}`)
			return
		}
		w.WriteHeader(503)
	})
	if _, e := c.Publish(context.Background(), "POST", "/openapi/creatorPost/cancel", map[string]any{"postId": "p"}); e == nil || requests != 1 {
		t.Fatal(e, requests)
	}
	result, e := c.Publish(context.Background(), "POST", "/v1/relay/chat/completions", map[string]any{"model": "m", "messages": []any{}})
	if e != nil || result["data"] == nil || requests != 2 {
		t.Fatal(result, e, requests)
	}
}

func TestPublishCoverUsesAccountFieldsAndImageContentType(t *testing.T) {
	calls := 0
	c := api(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/openapi/tiktokshop/creatorAccount/photo/upload" {
			t.Error(r.URL.Path)
		}
		if e := r.ParseMultipartForm(1 << 20); e != nil {
			t.Error(e)
		}
		if r.FormValue("creatorId") != "123" || r.FormValue("returnCoverFileId") != "true" {
			t.Error(r.Form)
		}
		f, h, e := r.FormFile("file")
		if e != nil {
			t.Error(e)
		} else {
			f.Close()
			if h.Header.Get("Content-Type") != "image/jpeg" {
				t.Error(h.Header)
			}
		}
		fmt.Fprint(w, `{"code":0,"data":{"coverFileId":321,"photoUri":"cover-uri"}}`)
	})
	path := filepath.Join(t.TempDir(), "cover.jpg")
	os.WriteFile(path, []byte("cover bytes"), 0600)
	result, e := c.PublishCover(context.Background(), "123", path)
	if e != nil || !strings.Contains(string(result), "coverFileId") || calls != 1 {
		t.Fatal(string(result), e, calls)
	}
}

func TestPublishVoidManagementResultIsAccepted(t *testing.T) {
	count := 0
	c := api(t, func(w http.ResponseWriter, r *http.Request) { count++; fmt.Fprint(w, `{"code":0,"data":null}`) })
	value, e := c.Publish(context.Background(), "POST", "/openapi/creatorPost/cancel", map[string]any{"postId": "one"})
	if e != nil || count != 1 || string(value["data"].(json.RawMessage)) != "null" {
		t.Fatal(value, e, count)
	}
}

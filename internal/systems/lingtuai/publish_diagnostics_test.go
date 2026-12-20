package lingtuai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func TestPublishRetainsSanitizedDiagnosticsWithoutReplaying(t *testing.T) {
	for _, status := range []int{200, 429, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			c := api(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("X-Request-ID", "request-56")
				w.Header().Set("Retry-After", "12")
				w.WriteHeader(status)
				fmt.Fprint(w, `{"code":8123,"message":"商品发布被拒绝 apiKey=other-secret Bearer session-secret https://files.example/x?signature=signed-secret ai-test-key","data":{"token":"private-body"}}`)
			})
			_, err := c.Publish(context.Background(), "POST", "/openapi/creatorPost/create", map[string]any{
				"businessId": "4678855", "businessType": "VIDEO", "creatorId": "creator", "title": "Caption", "platform": "TIKTOK_SHOP", "mediaType": "VIDEO",
			})
			if err == nil {
				t.Fatal("accepted rejection")
			}
			e := core.Classify(err)
			if e.HTTPStatus != status || e.RequestID != "request-56" || e.UpstreamCode == nil || !strings.Contains(e.UpstreamMessage, "商品发布被拒绝") || calls != 1 {
				t.Fatalf("%+v calls=%d", e, calls)
			}
			if status == 503 && (e.Type != "outcome_unknown" || e.Retryable) {
				t.Fatal(e)
			}
			encoded, _ := json.Marshal(e)
			for _, secret := range []string{"other-secret", "session-secret", "signed-secret", "ai-test-key", "private-body", "files.example"} {
				if strings.Contains(string(encoded), secret) {
					t.Fatalf("leaked %s: %s", secret, encoded)
				}
			}
		})
	}
}

func TestPublishDiagnosticMsgFallbackAndUnsafeRequestID(t *testing.T) {
	c := api(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "ai-test-key")
		fmt.Fprint(w, `{"code":901,"msg":"账号权限不足"}`)
	})
	_, err := c.Publish(context.Background(), "POST", "/openapi/creatorPost/cancel", map[string]any{"postId": "p"})
	e := core.Classify(err)
	if e.UpstreamMessage != "账号权限不足" || e.RequestID != "" || e.HTTPStatus != 200 {
		t.Fatalf("%+v", e)
	}
}

package lingtuai

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountSummaryUsesActualFieldsAndPreservesPoints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/user/info" || r.Method != "GET" || r.Header.Get("x-api-key") != "ai-test" || r.Header.Get("Authorization") != "" {
			t.Error(r.URL, r.Header)
		}
		fmt.Fprint(w, `{"code":0,"data":{"userId":123,"nickname":"AI账号","username":"fallback","remainPoint":9007199254740993.125,"phone":"private","companyInfo":{"secret":"private"},"key":"private"}}`)
	}))
	defer server.Close()
	out, err := New(core.NewClient(server.URL, "ai-test", "x-api-key", "lingtuai", "test"), "testing").AccountSummary(context.Background())
	if err != nil || out.ID != "123" || out.Name != "AI账号" || out.RemainingPoints != "9007199254740993.125" {
		t.Fatal(out, err)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "private") {
		t.Fatal("private user payload escaped")
	}
}
func TestAccountSummaryRejectsMissingOrInvalidMoney(t *testing.T) {
	for _, body := range []string{`{"userId":1}`, `{"userId":1,"remainPoint":null}`, `{"userId":1,"remainPoint":"NaN"}`, `{"userId":null,"remainPoint":0}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"code":0,"data":%s}`, body) }))
		_, err := New(core.NewClient(server.URL, "key", "x-api-key", "lingtuai", "test"), "testing").AccountSummary(context.Background())
		server.Close()
		if err == nil {
			t.Fatal("accepted", body)
		}
	}
}

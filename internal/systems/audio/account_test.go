package audio

import (
	"context"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAudioAccountSnapshotAndExactCreditUnits(t *testing.T) {
	for _, tc := range []struct {
		balance, state, available, frozen string
		valid                             bool
	}{
		{`{"available":"12345","frozen":"6"}`, "ready", "1234.5", "0.6", true},
		{`{"available":"0","frozen":"0"}`, "ready", "0.0", "0.0", true},
		{`{"available":"9007199254740993123","frozen":"10"}`, "ready", "900719925474099312.3", "1.0", true},
		{`null`, "needs-authorization", "", "", true},
		{`null`, "ready", "", "", false},
		{`{"available":"1.2","frozen":"0"}`, "ready", "", "", false},
		{`{"available":"-1","frozen":"0"}`, "ready", "", "", false},
	} {
		t.Run(tc.state+tc.balance, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != "/api/credits/status?includeBalance=1" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer audio-test" {
					t.Error(r.URL, r.Header)
				}
				fmt.Fprintf(w, `{"account":{"id":7,"subject":"123","name":"声音账号"},"state":%q,"balance":%s}`, tc.state, tc.balance)
			}))
			defer server.Close()
			out, err := (Client{API: core.NewClient(server.URL, "audio-test", "Authorization", "audio", "test")}).AccountSnapshot(context.Background())
			if (err == nil) != tc.valid {
				t.Fatal(out, err)
			}
			if tc.valid && (out.AvailableCredits != tc.available || out.FrozenCredits != tc.frozen) {
				t.Fatal(out)
			}
		})
	}
}

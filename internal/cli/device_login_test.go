package cli

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/credentials"
)

func TestBatchDeviceLoginOpensOnePageAndVerifiesEachProduct(t *testing.T) {
	var mu sync.Mutex
	challenges := map[string]string{}
	proofs := map[string]string{}
	completed := map[string]bool{}
	account := "http://127.0.0.1:3456"
	gateway := func(system, code, deviceCode, key string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var body map[string]string
			if r.Method == "POST" {
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			switch r.URL.Path {
			case "/api/agent/auth":
				fmt.Fprintf(w, `{"accountOrigin":%q,"deviceAuthorization":true}`, account)
			case "/api/agent/auth/login":
				challenges[system] = body["challenge"]
				fmt.Fprintf(w, `{"deviceCode":%q,"userCode":%q,"verificationUrl":%q,"expiresIn":30,"interval":5}`,
					deviceCode, code, account+"/account/cli/authorize?code="+code)
			case "/api/agent/auth/poll":
				hash := sha256.Sum256([]byte(body["verifier"]))
				if body["deviceCode"] != deviceCode || base64.RawURLEncoding.EncodeToString(hash[:]) != challenges[system] {
					t.Error("incorrect proof for product")
				}
				proofs[system] = body["verifier"]
				fmt.Fprintf(w, `{"state":"approved","credential":%q}`, key)
			case "/api/agent/auth/complete":
				if body["deviceCode"] != deviceCode || body["verifier"] != proofs[system] {
					t.Error("incorrect handoff proof")
				}
				completed[system] = true
				fmt.Fprint(w, `{"state":"completed"}`)
			case "/api/agent/auth/status", "/api/v1/account/balance", "/api/auth/me":
				if r.Header.Get("Authorization") != "Bearer "+key || !completed[system] {
					t.Error("wrong product credential or handoff order")
				}
				switch system {
				case "link2":
					fmt.Fprint(w, `{"data":{"points":0,"sharedCredits":{"status":"unauthorized","availableUnits":null}}}`)
				case "paijian":
					fmt.Fprint(w, `{"data":{"user":{"id":"fixture","status":"active"}}}`)
				default:
					fmt.Fprint(w, `{"verified":true}`)
				}
			default:
				t.Error("unexpected path", r.URL)
				http.NotFound(w, r)
			}
			if r.Method == "POST" && r.Header.Get("Authorization") != "" {
				t.Error("device proof routes received a credential")
			}
		}
	}
	createKey, link2Key := "ltak_"+strings.Repeat("c", 43), "ltak_"+strings.Repeat("l", 43)
	createCode, link2Code := strings.Repeat("b", 43), strings.Repeat("m", 43)
	createOrigin, _ := ideaSetup(t, gateway("create", "ABCD-2345", createCode, createKey))
	navigation := httptest.NewServer(gateway("link2", "EFGH-6789", link2Code, link2Key))
	defer navigation.Close()
	paijianCode, paijianKey := strings.Repeat("p", 43), "ltak_"+strings.Repeat("j", 43)
	paijian := httptest.NewServer(gateway("paijian", "JKLM-2345", paijianCode, paijianKey))
	defer paijian.Close()
	t.Setenv("LINGTU_TESTING_CREATE_API_KEY", "")
	t.Setenv("LINGTU_TESTING_LINK2_API_KEY", "")
	t.Setenv("LINGTU_TESTING_PAIJIAN_API_KEY", "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Environments["testing"]["link2"] = config.System{Origin: navigation.URL}
	cfg.Environments["testing"]["paijian"] = config.System{Origin: paijian.URL}
	if err = config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	code, result, stdout, stderr := createInvoke(t, "login", "--systems", "create,link2,paijian", "--no-browser", "--json")
	if code != 0 || strings.Count(stderr, "/account/cli/authorize?") != 1 ||
		!strings.Contains(stderr, "code=ABCD-2345&code=EFGH-6789&code=JKLM-2345") ||
		!strings.Contains(stderr, "灵途拍剪 JKLM-2345") {
		t.Fatal(code, stdout, stderr)
	}
	for _, value := range []string{createCode, link2Code, paijianCode, createKey, link2Key, paijianKey} {
		if strings.Contains(stdout+stderr, value) {
			t.Fatal("authorization secret leaked")
		}
	}
	data := result["data"].(map[string]any)
	for i, product := range data["products"].([]any) {
		row := product.(map[string]any)
		system := []string{"create", "link2", "paijian"}[i]
		if row["system"] != system || row["verified"] != true || row["configured"] != true {
			t.Fatal(row)
		}
	}
	for _, target := range []struct{ system, origin, key string }{
		{"create", createOrigin, createKey}, {"link2", navigation.URL, link2Key}, {"paijian", paijian.URL, paijianKey},
	} {
		key, _, err := credentials.Get("testing", target.system, target.origin)
		if err != nil || key != target.key {
			t.Fatal("product credential was not saved", target.system, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(challenges) != 3 || challenges["create"] != challenges["link2"] || challenges["create"] != challenges["paijian"] || len(completed) != 3 {
		t.Fatal("requests did not form one completed device login")
	}
}

func TestParseDeviceSystemsRejectsOtherIdentityAndDuplicates(t *testing.T) {
	for _, input := range []string{"", "link2", "link2,lingtuai", "create,create", "create,,link2"} {
		if _, err := parseDeviceSystems(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
	if out, err := parseDeviceSystems("link2, create,paijian,audio"); err != nil || !reflect.DeepEqual(out, []string{"link2", "create", "paijian", "audio"}) {
		t.Fatal(out, err)
	}
}

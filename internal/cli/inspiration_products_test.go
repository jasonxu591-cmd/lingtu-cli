package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProductArchiveFlow(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("missing existing credential")
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/products":
			fmt.Fprint(w, `{"items":[],"storage":{"remainingBytes":1024}}`)
		case r.Method == "POST" && r.URL.Path == "/api/products":
			fmt.Fprint(w, `{"id":"p-1"}`)
		case r.Method == "POST" && r.URL.Path == "/api/products/p-1/images":
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			data, _ := io.ReadAll(file)
			if string(data) != "fixture" || header.Filename != "cup.png" {
				t.Error("incorrect image")
			}
			fmt.Fprint(w, `{"id":"m-1","title":"cup","imageUrl":"/api/products/p-1/images/m-1","uploadedBy":{"id":"u-1"},"uploadedAt":"2026-10-27T00:00:00Z"}`)
		case r.Method == "GET" && r.URL.Path == "/api/products/p-1":
			fmt.Fprint(w, `{"product":{"id":"p-1","name":"随行杯"},"images":[{"id":"m-1","imageUrl":"/api/products/p-1/images/m-1"}]}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})
	file := filepath.Join(t.TempDir(), "cup.png")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	commands := [][]string{{"list"}, {"create", "--name", "随行杯", "--description", "蓝色杯身"}, {"images", "upload", "p-1", file}, {"get", "p-1"}}
	for _, args := range commands {
		argv := append([]string{"inspiration", "products"}, args...)
		argv = append(argv, "--json")
		code, result, _, stderr := createInvoke(t, argv...)
		if code != 0 || result["ok"] != true {
			t.Fatal(code, result, stderr)
		}
		if args[0] == "images" && result["data"].(map[string]any)["imageUrl"] != "/api/products/p-1/images/m-1" {
			t.Fatal(result)
		}
	}
	if calls()[1].Body["name"] != "随行杯" || calls()[1].Body["description"] != "蓝色杯身" {
		t.Fatal(calls()[1])
	}
	if len(calls()) != 4 {
		t.Fatal(calls())
	}
}

func TestProductInvalidInputNeverRequests(t *testing.T) {
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected network") })
	for _, args := range [][]string{{"create"}, {"create", "--name", strings.Repeat("杯", 201)}, {"get", "../other"}, {"images", "upload", "../other", "unused"}, {"images", "reference-url", "p-1", "../other"}, {"images", "reference-url", "../other", "m-1"}} {
		argv := append([]string{"inspiration", "products"}, args...)
		argv = append(argv, "--json")
		code, _, _, _ := createInvoke(t, argv...)
		if code != 2 {
			t.Fatal(args, code)
		}
	}
	if len(calls()) != 0 {
		t.Fatal(calls())
	}
}

func TestProductMutationsNeverReplay(t *testing.T) {
	for _, response := range []string{"invalid-json", `{}`, `{"id":"m-1","imageUrl":"https://public.example/wrong.png"}`} {
		t.Run(response, func(t *testing.T) {
			_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, response) })
			file := filepath.Join(t.TempDir(), "cup.png")
			os.WriteFile(file, []byte("fixture"), 0600)
			for _, args := range [][]string{{"create", "--name", "杯"}, {"images", "upload", "p-1", file}} {
				argv := append([]string{"inspiration", "products"}, args...)
				argv = append(argv, "--json")
				code, _, _, stderr := createInvoke(t, argv...)
				// A create response containing a valid ID is usable; image responses must carry a private path.
				if response != `{"id":"m-1","imageUrl":"https://public.example/wrong.png"}` || args[0] != "create" {
					if code == 0 || !strings.Contains(stderr, "outcome_unknown") {
						t.Fatal(code, stderr)
					}
				}
			}
			if len(calls()) != 2 {
				t.Fatal(calls())
			}
		})
	}
}

func TestProductReferenceURL(t *testing.T) {
	code, capability, _, stderr := createInvoke(t, "capabilities", "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	capabilities := capability["data"].(map[string]any)["capabilities"].([]any)
	found := false
	for _, c := range capabilities {
		info := c.(map[string]any)
		if info["name"] == "inspiration" {
			for _, op := range info["operations"].([]any) {
				if op == "products images reference-url" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("product reference command missing from advertised capability")
	}

	expires := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	link := "https://bucket.example/image.png?X-Tos-Signature=example&X-Tos-Expires=3600"
	_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/api/products/p-1/images/m-1/reference-url" || len(body) != 0 {
			t.Errorf("unexpected request: %s %s %s", r.Method, r.URL.Path, body)
		}
		json.NewEncoder(w).Encode(map[string]any{"url": link, "expiresIn": 3600, "expiresAt": expires})
	})
	code, result, _, stderr := createInvoke(t, "inspiration", "products", "images", "reference-url", "p-1", "m-1", "--json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	data := result["data"].(map[string]any)
	if data["url"] != link || data["expiresAt"] != expires || data["expiresIn"] != float64(3600) {
		t.Fatal(data)
	}
	if len(calls()) != 1 || calls()[0].Auth == "" {
		t.Fatal(calls())
	}
}

func TestProductReferenceURLInvalidResponse(t *testing.T) {
	for _, kind := range []string{"http", "credentials", "expired", "duration", "missing"} {
		t.Run(kind, func(t *testing.T) {
			_, calls := ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				data := map[string]any{"url": "https://bucket.example/image.png?signature=example", "expiresIn": 3600, "expiresAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
				switch kind {
				case "http":
					data["url"] = "http://bucket.example/image.png"
				case "credentials":
					data["url"] = "https://secret@bucket.example/image.png"
				case "expired":
					data["expiresAt"] = time.Now().Add(-time.Second).UTC().Format(time.RFC3339)
				case "duration":
					data["expiresIn"] = 7200
				case "missing":
					delete(data, "expiresAt")
				}
				json.NewEncoder(w).Encode(data)
			})
			code, _, _, stderr := createInvoke(t, "inspiration", "products", "images", "reference-url", "p-1", "m-1", "--json")
			if code == 0 || !strings.Contains(stderr, "invalid_response") {
				t.Fatal(code, stderr)
			}
			if strings.Contains(stderr, "signature=example") {
				t.Fatal("signed URL leaked in error")
			}
			if len(calls()) != 1 {
				t.Fatal(calls())
			}
		})
	}
}

func TestScopedProductUpload(t *testing.T) {
	for _, tc := range []struct {
		suffix string
		ok     bool
	}{
		{"?organizationId=org_demo", true}, {"?organizationId=other", false}, {"?organizationId=", false},
		{"?organizationId=org_demo&next=x", false}, {"?organizationId=org_demo#wrong", false}, {"?", false},
	} {
		t.Run(tc.suffix, func(t *testing.T) {
			ideaSetup(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Organization-Id") != "org_demo" {
					t.Error("wrong workspace")
				}
				fmt.Fprintf(w, `{"id":"m-1","imageUrl":"/api/products/p-1/images/m-1%s"}`, tc.suffix)
			})
			file := filepath.Join(t.TempDir(), "cup.jpg")
			if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			code, _, _, _ := createInvoke(t, "inspiration", "products", "images", "upload", "p-1", file, "--organization", "org_demo", "--json")
			if (code == 0) != tc.ok {
				t.Fatalf("unexpected exit %d", code)
			}
		})
	}
}

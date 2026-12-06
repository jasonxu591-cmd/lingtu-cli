package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/zalando/go-keyring"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Optional acceptance harness uses only HTTP. Each service is independently
// started with its own isolated test database by the external local runner.
func TestBrowserAuthorizationAcrossRealServices(t *testing.T) {
	product, center, cookie := os.Getenv("LINGTU_E2E_PRODUCT"), os.Getenv("LINGTU_E2E_CENTER"), os.Getenv("LINGTU_E2E_COOKIE")
	if product == "" || center == "" || cookie == "" {
		t.Skip("requires isolated HTTP acceptance services")
	}
	keyring.MockInit()
	t.Setenv("LINGTU_CONFIG_DIR", t.TempDir())
	t.Setenv("LINGTU_TESTING_CREATE_API_KEY", "")
	if err := config.Save(config.Config{Schema: 1, Environments: map[string]map[string]config.System{"testing": {"create": {Origin: product}}}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	var out bytes.Buffer
	done := make(chan int, 1)
	go func() {
		defer writer.Close()
		done <- Run(ctx, []string{"auth", "login", "--env", "testing", "--system", "create", "--no-browser", "--json"}, strings.NewReader(""), &out, writer, "acceptance")
	}()
	scanner := bufio.NewScanner(reader)
	code := ""
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "https://") {
			u, err := url.Parse(line)
			if err == nil {
				code = u.Query().Get("code")
				break
			}
		}
	}
	if code == "" {
		t.Fatal("no verification URL")
	}
	request, _ := http.NewRequest("POST", center+"/api/account/cli-authorizations/"+code, strings.NewReader(`{"action":"approve"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://cli-center.test")
	request.Header.Set("Cookie", cookie)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal("approval", response.StatusCode)
	}
	go io.Copy(io.Discard, reader)
	if result := <-done; result != 0 {
		t.Fatal("login failed", result)
	}
	var result map[string]any
	if json.Unmarshal(out.Bytes(), &result) != nil || result["data"].(map[string]any)["verified"] != true {
		t.Fatal("identity was not verified")
	}
	if strings.Contains(out.String(), "ltak_") {
		t.Fatal("credential exposed in output")
	}
	request, _ = http.NewRequest("GET", center+"/api/account/cli-devices", nil)
	request.Header.Set("Cookie", cookie)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var devices struct {
		Devices []struct {
			KeyID string `json:"keyId"`
		} `json:"devices"`
	}
	json.NewDecoder(response.Body).Decode(&devices)
	response.Body.Close()
	if len(devices.Devices) != 1 {
		t.Fatal("missing registered device")
	}
	request, _ = http.NewRequest("POST", center+"/api/account/api-keys/"+devices.Devices[0].KeyID+"/revoke", strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://cli-center.test")
	request.Header.Set("Cookie", cookie)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal("revoke failed")
	}
	var stdout, stderr bytes.Buffer
	if Run(ctx, []string{"auth", "status", "--env", "testing", "--system", "create", "--verify", "--json"}, strings.NewReader(""), &stdout, &stderr, "acceptance") != 3 {
		t.Fatal("revoked credential still accepted")
	}
}

package lingtuai

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"net/http"
	"testing"
)

func TestFetchPhotosOrderAndNoReplay(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
		fail bool
	}{
		{`{"imageList":[{"url":"https://cdn.example/2.jpg"},{"url":"https://cdn.example/1.jpg"}],"videoDesc":"text"}`, 2, false},
		{`{"imageList":["https://cdn.example/a.jpg"]}`, 1, false},
		{`{"coverUrl":"https://cdn.example/c.jpg"}`, 1, false},
		{`{"materialType":"VIDEO","imageList":[{"url":"https://cdn.example/c.jpg"}]}`, 0, true},
		{`{"downloadAddr":"https://cdn.example/v.mp4","coverUrl":"https://cdn.example/c.jpg"}`, 0, true},
		{`{"imageList":[{"url":"http://unsafe.example/a"}]}`, 0, true},
		{`{}`, 0, true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			count := 0
			c := api(t, func(w http.ResponseWriter, r *http.Request) {
				count++
				if r.Method != "POST" || r.URL.Path != "/v1/material/fetch" || r.Header.Get("x-api-key") != "ai-test-key" {
					t.Error("request boundary")
				}
				var b map[string]string
				json.NewDecoder(r.Body).Decode(&b)
				if b["videoUrl"] != "https://www.xiaohongshu.com/explore/test" {
					t.Error(b)
				}
				fmt.Fprintf(w, `{"code":0,"data":%s}`, tc.body)
			})
			got, err := c.FetchPhotos(context.Background(), "https://www.xiaohongshu.com/explore/test")
			if (err != nil) != tc.fail || len(got.Images) != tc.want || count != 1 {
				t.Fatal(got, err, count)
			}
			if tc.want == 2 && got.Images[0] != "https://cdn.example/2.jpg" {
				t.Fatal(got)
			}
		})
	}
	c := api(t, func(w http.ResponseWriter, r *http.Request) { t.Error("invalid URL reached API") })
	for _, s := range []string{"https://xiaohongshu.com.evil.test/a", "http://xhslink.com/a", "https://user@xhslink.com/a"} {
		if _, err := c.FetchPhotos(context.Background(), s); err == nil {
			t.Fatal(s)
		}
	}
}

func TestExtImageSizeDefaultsAndValidation(t *testing.T) {
	g := tasks.Generation{Model: "gpt-image-2.5-ext-flare", Prompt: "page", Count: 1}
	Defaults("content-image", &g)
	if g.Params["size"] != "1920x1080" {
		t.Fatal(g)
	}
	if err := Validate("content-image", g); err != nil {
		t.Fatal(err)
	}
	g.Params["size"] = "invalid"
	if Validate("content-image", g) == nil {
		t.Fatal("invalid size accepted")
	}
}

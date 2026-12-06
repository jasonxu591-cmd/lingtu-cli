package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMultipartUsesSharedCredentialRedirectAndErrorProtection(t *testing.T) {
	var uploads, redirected int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected++; t.Error("credential redirect followed") }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads++
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Error("credential missing")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
			return
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Fatal(err)
		}
		part, err := reader.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(part)
		if string(content) != "test image" || part.FormName() != "file" || part.FileName() != "product.png" {
			t.Fatal("bad multipart")
		}
		if r.URL.Path == "/failure" {
			w.WriteHeader(500)
			fmt.Fprint(w, `{"error":"test-secret"}`)
			return
		}
		fmt.Fprint(w, `{"id":"image-1"}`)
	}))
	defer server.Close()
	c := NewClient(server.URL, "test-secret", "Authorization", "create", "test")
	var out map[string]any
	if err := c.MultipartFile(context.Background(), "/upload", "/private/product.png", []byte("test image"), &out); err != nil {
		t.Fatal(err)
	}
	if out["id"] != "image-1" {
		t.Fatal(out)
	}
	if err := c.MultipartFile(context.Background(), "/redirect", "product.png", []byte("test image"), &out); err == nil {
		t.Fatal("redirect accepted")
	}
	err := c.MultipartFile(context.Background(), "/failure", "product.png", []byte("test image"), &out)
	if Classify(err).Type != "outcome_unknown" || strings.Contains(err.Error(), "test-secret") {
		t.Fatal(err)
	}
	if uploads != 3 || redirected != 0 {
		t.Fatal("request replay/redirect", uploads, redirected)
	}
}

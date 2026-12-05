package server

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"start/internal/config"
)

func TestBookmarkletHTTPSFormAndCookieRoundTrip(t *testing.T) {
	ctx, err := NewHTTPServer(config.Config{SQLitePath: filepath.Join(t.TempDir(), "start.db")}, "test-build")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ctx.Service.Close() })
	server := httptest.NewTLSServer(ctx.Server.Handler)
	t.Cleanup(server.Close)
	client := server.Client()
	client.Jar, err = cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := server.URL + "/api/reading-list/bookmarklet-input"
	response, err := client.Get(endpoint + "?url=https%3A%2F%2Fexample.com%2Farticle")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("form response = %d, err = %v", response.StatusCode, err)
	}
	match := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindSubmatch(body)
	if len(match) != 2 {
		t.Fatal("form is missing a CSRF token")
	}
	items, err := ctx.Service.ListReadingListItems(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatal("GET must not insert an item")
	}
	form := url.Values{"url": {"https://example.com/article"}, "csrf_token": {string(match[1])}}
	for _, expected := range []int{http.StatusOK, http.StatusForbidden} {
		req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", server.URL)
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != expected {
			t.Fatalf("save status = %d, want %d, err = %v: %s", response.StatusCode, expected, err, body)
		}
	}
	items, err = ctx.Service.ListReadingListItems(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("save count = %d, err = %v; cookie clearing should block browser resubmission", len(items), err)
	}
}

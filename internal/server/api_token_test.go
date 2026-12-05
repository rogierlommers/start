package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"start/internal/config"

	"github.com/gin-gonic/gin"
)

func TestExternalAPIQueryTokensAreNotLogged(t *testing.T) {
	var logs bytes.Buffer
	previous := gin.DefaultWriter
	gin.DefaultWriter = &logs
	t.Cleanup(func() { gin.DefaultWriter = previous })
	ctx, err := NewHTTPServer(config.Config{
		SQLitePath:       filepath.Join(t.TempDir(), "start.db"),
		APIToken:         "test-query-token",
		EnableAccessLogs: true,
	}, "test-build")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ctx.Service.Close() })
	for _, test := range []struct {
		path   string
		status int
	}{
		{"/api/external/reading-list/rss?token=test-query-token", http.StatusOK},
		{"/api/external/reading-list/rss?token=wrong-query-token", http.StatusUnauthorized},
		{"/api/external/reading-list/bookmarklet-input?token=test-query-token", http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		ctx.Server.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, test.path, nil))
		if rec.Code != test.status {
			t.Fatalf("status = %d, want %d", rec.Code, test.status)
		}
	}
	if !strings.Contains(logs.String(), "/api/external/reading-list/rss") {
		t.Fatal("access log should still contain the request path")
	}
	for _, unwanted := range []string{"test-query-token", "wrong-query-token", "token="} {
		if strings.Contains(logs.String(), unwanted) {
			t.Fatal("access log leaked a query token")
		}
	}
}

func TestExternalMailUsesBearerAuthenticationInServer(t *testing.T) {
	ctx, err := NewHTTPServer(config.Config{
		SQLitePath:         filepath.Join(t.TempDir(), "start.db"),
		APIToken:           "test-mail-token",
		MailerEmailPrivate: "private@example.com",
	}, "test-build")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ctx.Service.Close)
	for _, tc := range []struct {
		header, query string
		status        int
	}{
		{"", "", http.StatusUnauthorized},
		{"", "?token=test-mail-token", http.StatusUnauthorized},
		{"Bearer incorrect", "", http.StatusUnauthorized},
		{"Bearer test-mail-token", "", http.StatusServiceUnavailable},
	} {
		body := "--test-boundary\r\nContent-Disposition: form-data; name=\"body\"\r\n\r\nApp notification\r\n--test-boundary--\r\n"
		req := httptest.NewRequest(http.MethodPost, "/api/external/mail/send"+tc.query, strings.NewReader(body))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=test-boundary")
		if tc.header != "" {
			req.Header.Set("Authorization", tc.header)
		}
		rec := httptest.NewRecorder()
		ctx.Server.Handler.ServeHTTP(rec, req)
		if rec.Code != tc.status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("external mail status = %d, want %d; body = %q", rec.Code, tc.status, rec.Body.String())
		}
		if tc.status == http.StatusServiceUnavailable && !strings.Contains(rec.Body.String(), "mailer is not configured") {
			t.Fatalf("authorized request did not reach the mail service: %q", rec.Body.String())
		}
	}
}

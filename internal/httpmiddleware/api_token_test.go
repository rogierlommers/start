package httpmiddleware

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestQueryTokenIsStrippedBeforeDownstreamRecovery(t *testing.T) {
	// Debug recovery includes a request dump, unlike release-mode recovery.
	gin.SetMode(gin.DebugMode)
	t.Cleanup(func() { gin.SetMode(gin.TestMode) })
	const token = "test-recovery-token"
	var logs bytes.Buffer
	router := gin.New()
	router.Use(gin.RecoveryWithWriter(&logs))
	router.GET("/", RequireAPIToken(token, true), func(c *gin.Context) {
		if c.Query("url") != "https://example.com/article" {
			t.Fatal("authentication must preserve other query parameters")
		}
		if c.Query("token") != "" || strings.Contains(c.Request.RequestURI, token) {
			t.Fatal("query token reached downstream code")
		}
		panic("test panic")
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/?token="+token+"&url=https%3A%2F%2Fexample.com%2Farticle", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("recovery status = %d, want 500", rec.Code)
	}
	if strings.Contains(logs.String(), token) || strings.Contains(logs.String(), "token=") {
		t.Fatal("recovery log leaked query token")
	}
	if !strings.Contains(logs.String(), "GET /?url=") {
		t.Fatal("test must exercise the recovery request dump")
	}
}

func TestRequireAPIToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const token = "test-api-token"
	for _, test := range []struct {
		name       string
		configured string
		allowQuery bool
		query      string
		headers    []string
		status     int
	}{
		{name: "disabled", status: http.StatusServiceUnavailable},
		{name: "disabled even with credentials", headers: []string{"Bearer " + token}, status: http.StatusServiceUnavailable},
		{name: "whitespace config disabled", configured: "  ", status: http.StatusServiceUnavailable},
		{name: "missing", configured: token, status: http.StatusUnauthorized},
		{name: "valid bearer", configured: token, headers: []string{"Bearer " + token}, status: http.StatusNoContent},
		{name: "case insensitive scheme", configured: token, headers: []string{"bearer " + token}, status: http.StatusNoContent},
		{name: "wrong bearer", configured: token, headers: []string{"Bearer wrong"}, status: http.StatusUnauthorized},
		{name: "token case sensitive", configured: token, headers: []string{"Bearer TEST-API-TOKEN"}, status: http.StatusUnauthorized},
		{name: "basic rejected", configured: token, headers: []string{"Basic " + token}, status: http.StatusUnauthorized},
		{name: "bare token rejected", configured: token, headers: []string{token}, status: http.StatusUnauthorized},
		{name: "empty bearer", configured: token, headers: []string{"Bearer"}, status: http.StatusUnauthorized},
		{name: "extra header fields", configured: token, headers: []string{"Bearer " + token + " extra"}, status: http.StatusUnauthorized},
		{name: "duplicate headers", configured: token, headers: []string{"Bearer " + token, "Bearer " + token}, status: http.StatusUnauthorized},
		{name: "query allowed", configured: token, allowQuery: true, query: "token=" + token, status: http.StatusNoContent},
		{name: "query forbidden", configured: token, query: "token=" + token, status: http.StatusUnauthorized},
		{name: "wrong query", configured: token, allowQuery: true, query: "token=wrong", status: http.StatusUnauthorized},
		{name: "empty query", configured: token, allowQuery: true, query: "token=", status: http.StatusUnauthorized},
		{name: "duplicate query", configured: token, allowQuery: true, query: "token=" + token + "&token=" + token, status: http.StatusUnauthorized},
		{name: "malformed query", configured: token, allowQuery: true, query: "token=" + token + "&bad=%zz", status: http.StatusUnauthorized},
		{name: "valid header wins", configured: token, allowQuery: true, headers: []string{"Bearer " + token}, query: "token=wrong", status: http.StatusNoContent},
		{name: "invalid header does not fall back", configured: token, allowQuery: true, headers: []string{"Bearer wrong"}, query: "token=" + token, status: http.StatusUnauthorized},
		{name: "empty header does not fall back", configured: token, allowQuery: true, headers: []string{""}, query: "token=" + token, status: http.StatusUnauthorized},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := gin.New()
			called := false
			router.GET("/", RequireAPIToken(test.configured, test.allowQuery), func(c *gin.Context) {
				called = true
				c.Status(http.StatusNoContent)
			})
			req := httptest.NewRequest(http.MethodGet, "/?"+test.query, nil)
			for _, value := range test.headers {
				req.Header.Add("Authorization", value)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != test.status {
				t.Fatalf("status = %d, want %d", rec.Code, test.status)
			}
			if called != (test.status == http.StatusNoContent) {
				t.Fatal("authentication did not correctly gate the handler")
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("response must not be cached")
			}
			if test.status == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") != `Bearer realm="start-external-api"` {
				t.Fatal("missing bearer challenge")
			}
			if strings.Contains(rec.Body.String(), token) {
				t.Fatal("token leaked into response")
			}
		})
	}
}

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

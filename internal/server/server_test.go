package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"start/internal/config"

	"github.com/gin-gonic/gin"
)

func TestNewHTTPServerServesRoutesWithoutAppAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// The API spec is served relative to the application working directory.
	t.Chdir(filepath.Join("..", ".."))
	dir := t.TempDir()
	ctx, err := NewHTTPServer(config.Config{
		HostPort:               "127.0.0.1:0",
		ReadHeaderTimeout:      2 * time.Second,
		SQLitePath:             filepath.Join(dir, "start.db"),
		APIToken:               "test-api-token",
		StorageUploadDir:       filepath.Join(dir, "uploads"),
		StorageMaxUploadMB:     1,
		StorageCleanupDays:     0,
		ReadingListCleanupDays: 0,
	}, "build-123")
	if err != nil {
		t.Fatalf("NewHTTPServer() error = %v", err)
	}
	t.Cleanup(func() { ctx.Service.Close() })

	if ctx.Server.Addr != "127.0.0.1:0" {
		t.Fatalf("Server.Addr = %q, want %q", ctx.Server.Addr, "127.0.0.1:0")
	}
	if ctx.Server.ReadHeaderTimeout != 2*time.Second {
		t.Fatalf("ReadHeaderTimeout = %v, want %v", ctx.Server.ReadHeaderTimeout, 2*time.Second)
	}

	for _, test := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/", http.StatusOK},
		{http.MethodGet, "/docs/index.html", http.StatusOK},
		{http.MethodGet, "/openapi.yaml", http.StatusOK},
		{http.MethodGet, "/api/health", http.StatusOK},
		{http.MethodGet, "/api/bookmarks", http.StatusOK},
		{http.MethodGet, "/api/storage/files", http.StatusOK},
		{http.MethodGet, "/api/reading-list/items", http.StatusOK},
		{http.MethodGet, "/api/reading-list/rss", http.StatusOK},
		{http.MethodGet, "/api/incident-manager", http.StatusServiceUnavailable},
		{http.MethodGet, "/api/banking/balance", http.StatusOK},
		{http.MethodGet, "/api/banking/transactions", http.StatusOK},
		{http.MethodGet, "/login", http.StatusNotFound},
		{http.MethodPost, "/login", http.StatusNotFound},
		{http.MethodPost, "/logout", http.StatusNotFound},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			for _, accept := range []string{"application/json", "text/html"} {
				req := httptest.NewRequest(test.method, test.path, nil)
				req.Header.Set("Accept", accept)
				rec := httptest.NewRecorder()
				ctx.Server.Handler.ServeHTTP(rec, req)
				if rec.Code != test.status {
					t.Fatalf("status = %d, want %d: %s", rec.Code, test.status, rec.Body.String())
				}
				for _, header := range []string{"WWW-Authenticate", "Set-Cookie", "Location"} {
					if got := rec.Header().Get(header); got != "" {
						t.Fatalf("unexpected %s = %q", header, got)
					}
				}
				if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
					t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
				}
			}
		})
	}

	for _, path := range []string{"/api/external/bookmarks", "/api/external/bookmarks/alfred", "/api/external/reading-list/rss"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		ctx.Server.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s without token status = %d", path, rec.Code)
		}
		req.Header.Set("Authorization", "Bearer test-api-token")
		rec = httptest.NewRecorder()
		ctx.Server.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s with token status = %d", path, rec.Code)
		}
	}

	// Mutating requests also reach their handlers without a session or auth header.
	req := httptest.NewRequest(http.MethodPost, "/api/categories", strings.NewReader(`{"name":"Personal"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ctx.Server.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/categories status = %d: %s", rec.Code, rec.Body.String())
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/storage/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec = httptest.NewRecorder()
	ctx.Server.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d: %s", rec.Code, rec.Body.String())
	}
	var uploaded struct {
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}
	if uploaded.Filename == "" {
		t.Fatal("upload response missing filename")
	}
	rec = httptest.NewRecorder()
	ctx.Server.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/storage/files/"+uploaded.Filename, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "hello" {
		t.Fatalf("plain download = (%d, %q), want (200, hello)", rec.Code, rec.Body.String())
	}
}

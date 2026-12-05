package httpapi

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"start/internal/config"
	"start/internal/mailer"
	"start/internal/repository"
	"start/internal/service"

	"github.com/gin-gonic/gin"
)

func TestExternalAPIReusesHandlersAndRestrictsScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := config.Config{APIToken: "test-api-token"}
	svc := service.New(repository.NewMemoryStore(), mailer.DisabledSender{}, cfg)
	t.Cleanup(svc.Close)
	router := gin.New()
	Register(router, svc, cfg)
	RegisterPublic(router, svc, cfg)
	RegisterExternal(router, svc, cfg)

	category, err := svc.CreateCategory(context.Background(), service.CreateCategoryInput{Name: "Personal"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateBookmark(context.Background(), service.CreateBookmarkInput{
		URL: "https://example.com", Title: "Example", CategoryID: category.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/external/reading-list/items", `{"url":"https://example.com/post","title":"POST item"}`},
		{http.MethodGet, "/api/external/reading-list/rss", ""},
		{http.MethodGet, "/api/external/bookmarks", ""},
		{http.MethodGet, "/api/external/bookmarks/alfred", ""},
	} {
		rec := performJSONRequest(router, test.method, test.path, test.body)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d", test.method, test.path, rec.Code)
		}
	}
	items, err := svc.ListReadingListItems(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatal("unauthenticated add requests must not create rows")
	}

	request := func(method, path, body string, bearer bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer {
			req.Header.Set("Authorization", "Bearer "+cfg.APIToken)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("external response missing no-store")
		}
		if strings.Contains(rec.Body.String(), cfg.APIToken) {
			t.Fatal("external response contains token")
		}
		return rec
	}
	rec := request(http.MethodPost, "/api/external/reading-list/items", `{"url":"https://example.com/post","title":"POST item"}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("authorized add status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = request(http.MethodPost, "/api/external/reading-list/items", `{"url":"file:///private"}`, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid URL status = %d", rec.Code)
	}
	items, err = svc.ListReadingListItems(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("saved item count = %d, error = %v", len(items), err)
	}
	for _, query := range []bool{false, true} {
		path := "/api/external/reading-list/rss"
		if query {
			path += "?token=" + cfg.APIToken
		}
		rec = request(http.MethodGet, path, "", !query)
		var rss rssDocument
		if rec.Code != http.StatusOK || xml.Unmarshal(rec.Body.Bytes(), &rss) != nil || len(rss.Channel.Items) != 1 {
			t.Fatalf("RSS status = %d: %s", rec.Code, rec.Body.String())
		}
		if rss.Channel.Link != "http://example.com/api/external/reading-list/rss" {
			t.Fatalf("RSS channel link = %q", rss.Channel.Link)
		}
		if strings.Contains(rec.Body.String(), "client_ip") || strings.Contains(rec.Body.String(), "referer") {
			t.Fatal("RSS must not expose request provenance")
		}
	}
	for _, path := range []string{"/api/bookmarks", "/api/bookmarks/alfred"} {
		external := request(http.MethodGet, strings.Replace(path, "/api/", "/api/external/", 1), "", true)
		internal := performJSONRequest(router, http.MethodGet, path, "")
		if external.Code != http.StatusOK || external.Body.String() != internal.Body.String() || !strings.Contains(external.Body.String(), "Example") {
			t.Fatalf("external bookmarks differ from dashboard: %s", external.Body.String())
		}
	}
	// No other read/write operations are exposed in the token-authenticated namespace.
	for _, test := range []struct{ method, path string }{
		{http.MethodGet, "/api/external/reading-list/bookmarklet-input?url=https%3A%2F%2Fexample.com&token=" + cfg.APIToken},
		{http.MethodPost, "/api/external/reading-list/bookmarklet-input"},
		{http.MethodPost, "/api/external/bookmarks"},
		{http.MethodDelete, "/api/external/bookmarks/1"},
		{http.MethodGet, "/api/external/reading-list/items"},
		{http.MethodGet, "/api/external/banking/balance"},
		{http.MethodGet, "/api/external/mail/send"},
		{http.MethodPost, "/api/external/mail/send"},
		{http.MethodPut, "/api/external/mail/send"},
		{http.MethodGet, "/api/external/storage/files"},
	} {
		req := httptest.NewRequest(test.method, test.path, nil)
		req.Header.Set("Authorization", "Bearer "+cfg.APIToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("out-of-scope %s %s status = %d", test.method, test.path, rec.Code)
		}
	}
}

func TestExternalAPIDisabledWithoutToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	// No service is needed: every external handler must be stopped by middleware.
	RegisterExternal(router, nil, config.Config{})
	for _, test := range []struct{ method, path string }{
		{http.MethodPost, "/api/external/reading-list/items"},
		{http.MethodGet, "/api/external/reading-list/rss"},
		{http.MethodGet, "/api/external/bookmarks"},
		{http.MethodGet, "/api/external/bookmarks/alfred"},
	} {
		rec := performJSONRequest(router, test.method, test.path, "")
		if rec.Code != http.StatusServiceUnavailable || !json.Valid(rec.Body.Bytes()) {
			t.Fatalf("disabled %s %s status = %d", test.method, test.path, rec.Code)
		}
	}
}

func TestExternalMailIsNotAvailableWithAnyCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterExternal(router, nil, config.Config{APIToken: "test-api-token"})
	for _, test := range []struct{ header, query string }{
		{},
		{header: "Bearer test-api-token"},
		{query: "token=test-api-token"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/external/mail/send?"+test.query, nil)
		if test.header != "" {
			req.Header.Set("Authorization", test.header)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("removed mail route status = %d, want 404", rec.Code)
		}
	}
}

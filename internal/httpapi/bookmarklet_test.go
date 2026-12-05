package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

const bookmarkletTestOrigin = "https://start.example"

func openBookmarkletForm(t *testing.T, router *gin.Engine) *http.Cookie {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, bookmarkletTestOrigin+"/api/reading-list/bookmarklet-input?url=https%3A%2F%2Fexample.com%2Farticle&title=Article", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("open form status = %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != bookmarkletCSRFCookie {
		t.Fatal("form must set its CSRF cookie")
	}
	cookie := cookies[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" || cookie.MaxAge != 900 {
		t.Fatal("CSRF cookie must be secure, host-only, HTTP-only, Strict, and short-lived")
	}
	for _, want := range []string{
		`method="post"`, `action="/api/reading-list/bookmarklet-input"`,
		`name="csrf_token" value="` + cookie.Value + `"`,
		`<label for="url">`, `<label for="title">`, `<button type="submit">Save</button>`,
		`Nothing has been saved yet.`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("form missing %q", want)
		}
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("form must not be cached and must support same-origin Origin on submission")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "form-action 'self'") {
		t.Fatal("form must restrict its submission target")
	}
	if strings.Contains(rec.Body.String(), "API_TOKEN") || strings.Contains(rec.Body.String(), "/api/external/") || strings.Contains(rec.Body.String(), "<script") {
		t.Fatal("form must not embed API credentials or auto-submit scripts")
	}
	return cookie
}

func bookmarkletSaveRequest(cookie *http.Cookie) *http.Request {
	form := url.Values{"url": {"https://example.com/article"}, "title": {"Article"}, "csrf_token": {cookie.Value}}
	req := httptest.NewRequest(http.MethodPost, bookmarkletTestOrigin+"/api/reading-list/bookmarklet-input", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", bookmarkletTestOrigin)
	req.AddCookie(cookie)
	return req
}

func readingListCount(t *testing.T, router *gin.Engine) int {
	t.Helper()
	rec := performJSONRequest(router, http.MethodGet, "/api/reading-list/items", "")
	var items []readingListItemResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &items) != nil {
		t.Fatalf("cannot read saved items: %s", rec.Body.String())
	}
	return len(items)
}

func TestBookmarkletRequiresExplicitCSRFProtectedSave(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)
	_ = openBookmarkletForm(t, router)
	cookie := openBookmarkletForm(t, router)
	if count := readingListCount(t, router); count != 0 {
		t.Fatalf("opening/revisiting the form saved %d rows", count)
	}
	req := bookmarkletSaveRequest(cookie)
	req.RemoteAddr = "203.0.113.99:1234"
	req.Header.Set("User-Agent", "BookmarkletTest/1.0")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Saved to your reading list") || !strings.Contains(rec.Body.String(), "Open saved page") {
		t.Fatalf("save status = %d: %s", rec.Code, rec.Body.String())
	}
	if count := readingListCount(t, router); count != 1 {
		t.Fatalf("save created %d rows, want 1", count)
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("confirmation must not be cached or leak referrers")
	}
	for _, sensitive := range []string{cookie.Value, "203.0.113.99", "BookmarkletTest", "csrf_token"} {
		if strings.Contains(rec.Body.String(), sensitive) {
			t.Fatal("confirmation leaked CSRF token or provenance")
		}
	}
	cleared := rec.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge != -1 {
		t.Fatal("successful save must clear the form cookie")
	}
}

func TestBookmarkletRejectsForgedSaveRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)
	cookie := openBookmarkletForm(t, router)
	for _, test := range []struct {
		name   string
		mutate func(*http.Request)
	}{
		{"missing origin", func(r *http.Request) { r.Header.Del("Origin") }},
		{"null origin", func(r *http.Request) { r.Header.Set("Origin", "null") }},
		{"cross origin", func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }},
		{"sibling origin", func(r *http.Request) { r.Header.Set("Origin", "https://other.start.example") }},
		{"wrong port", func(r *http.Request) { r.Header.Set("Origin", "https://start.example:444") }},
		{"missing cookie", func(r *http.Request) { r.Header.Del("Cookie") }},
		{"duplicate cookie", func(r *http.Request) { r.AddCookie(cookie) }},
		{"mismatched cookie", func(r *http.Request) { r.Header.Set("Cookie", bookmarkletCSRFCookie+"=different") }},
		{"missing token", func(r *http.Request) { r.Body = http.NoBody }},
		{"wrong token", func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader("csrf_token=wrong&url=https%3A%2F%2Fexample.com"))
		}},
		{"duplicate token", func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader(url.Values{"csrf_token": {cookie.Value, cookie.Value}}.Encode()))
		}},
		{"token in query only", func(r *http.Request) { r.Body = http.NoBody; r.URL.RawQuery = "csrf_token=" + cookie.Value }},
		{"JSON content type", func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }},
		{"oversized body", func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader("title=" + strings.Repeat("x", 17*1024)))
		}},
		{"API bearer is not CSRF", func(r *http.Request) { r.Header.Del("Cookie"); r.Header.Set("Authorization", "Bearer test-api-token") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := bookmarkletSaveRequest(cookie)
			test.mutate(req)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("forged save status = %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
	if count := readingListCount(t, router); count != 0 {
		t.Fatalf("forged requests saved %d rows", count)
	}
}

func TestBookmarkletFormEscapesInputAndRejectsInvalidURLs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)
	for _, rawURL := range []string{"", "javascript:alert(1)", "file:///private", "/relative"} {
		rec := performJSONRequest(router, http.MethodGet, "/api/reading-list/bookmarklet-input?url="+url.QueryEscape(rawURL), "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("URL %q status = %d", rawURL, rec.Code)
		}
	}
	title := `<script>alert(1)</script>" autofocus onfocus="alert(2)`
	rec := performJSONRequest(router, http.MethodGet, "/api/reading-list/bookmarklet-input?url=https%3A%2F%2Fexample.com&title="+url.QueryEscape(title), "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "<script>") || strings.Contains(rec.Body.String(), `" autofocus onfocus="`) {
		t.Fatal("form did not safely escape title")
	}
	if !strings.Contains(rec.Body.String(), "&lt;script&gt;") {
		t.Fatal("escaped title missing from form")
	}
	cookie := openBookmarkletForm(t, router)
	req := bookmarkletSaveRequest(cookie)
	req.Body = io.NopCloser(strings.NewReader(url.Values{"url": {"javascript:alert(1)"}, "csrf_token": {cookie.Value}}.Encode()))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || readingListCount(t, router) != 0 {
		t.Fatal("save must retain server-side URL validation")
	}
}

func TestReadingListJSONEndpointRejectsSimpleCrossSiteForms(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		req := httptest.NewRequest(http.MethodPost, "/api/reading-list/items", strings.NewReader(`{"url":"https://example.com"}`))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("Content-Type %q status = %d", contentType, rec.Code)
		}
	}
	if readingListCount(t, router) != 0 {
		t.Fatal("simple cross-site requests must not create rows")
	}
}

func TestBookmarkletSaveThroughHTTPSIngress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)
	// TLS terminates at the ingress; preserve the public Host and forwarded scheme.
	req := httptest.NewRequest(http.MethodGet, "http://start.example/api/reading-list/bookmarklet-input?url=https%3A%2F%2Fexample.com", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 1 {
		t.Fatal("cannot open form through ingress")
	}
	req = bookmarkletSaveRequest(rec.Result().Cookies()[0])
	req.TLS = nil
	req.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || readingListCount(t, router) != 1 {
		t.Fatalf("proxied save status = %d: %s", rec.Code, rec.Body.String())
	}
}

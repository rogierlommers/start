package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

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
		{http.MethodPost, "/api/external/mail/send", ""},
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
		{http.MethodPost, "/api/external/mail/send"},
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

func TestExternalMailAuthenticationStopsHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterExternal(router, nil, config.Config{APIToken: "test-api-token"})
	// A nil service makes an accidental call into the handler fail immediately.
	for _, test := range []struct{ header, query string }{
		{},
		{header: "Bearer wrong-token"},
		{header: "Basic test-api-token"},
		{query: "token=test-api-token"},
		{header: "Bearer wrong-token", query: "token=test-api-token"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/external/mail/send?"+test.query, nil)
		if test.header != "" {
			req.Header.Set("Authorization", test.header)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("mail authentication status = %d, want 401 with challenge", rec.Code)
		}
	}
}

func externalMailRequest(t *testing.T, router *gin.Engine, fields map[string]string, files []string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, content := range files {
		part, err := writer.CreateFormFile("attachments", "note.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/external/mail/send", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer test-api-token")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "test-api-token") {
		t.Fatal("external mail response must not cache or expose the token")
	}
	return rec
}

func TestExternalMailQueuesRecipientsAndAttachments(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sender := capturingMailSender{messages: make(chan mailer.Message, 1)}
	cfg := config.Config{APIToken: "test-api-token", MailerEmailPrivate: "private@example.com", MailerEmailWork: "work@example.com"}
	svc := service.New(repository.NewMemoryStore(), sender, cfg)
	svc.StartMailWorker()
	t.Cleanup(svc.Close)
	external := gin.New()
	RegisterExternal(external, svc, cfg)
	for _, tc := range []struct {
		name   string
		fields map[string]string
		to     string
	}{
		{"private default", map[string]string{"body": "w keep the prefix"}, cfg.MailerEmailPrivate},
		{"work", map[string]string{"body": "w keep the prefix", "recipient": "work"}, cfg.MailerEmailWork},
		{"explicit address", map[string]string{"body": "w keep the prefix", "to": "app@example.com", "subject": "App notification"}, "app@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := externalMailRequest(t, external, tc.fields, []string{"first", "second"})
			if rec.Code != http.StatusAccepted {
				t.Fatalf("status = %d body = %q", rec.Code, rec.Body.String())
			}
			select {
			case message := <-sender.messages:
				wantSubject := tc.fields["subject"]
				if wantSubject == "" {
					wantSubject = "w keep the prefix"
				}
				if message.To != tc.to || message.Body != "w keep the prefix" || message.Subject != wantSubject {
					t.Fatalf("unexpected message: %#v", message)
				}
				if len(message.Attachments) != 2 || string(message.Attachments[0].Data) != "first" || string(message.Attachments[1].Data) != "second" {
					t.Fatalf("unexpected attachments: %#v", message.Attachments)
				}
			case <-time.After(time.Second):
				t.Fatal("mail was not received")
			}
		})
	}
	rec := externalMailRequest(t, external, map[string]string{"body": "Text-only notification", "recipient": "private"}, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("text-only status = %d, want 202", rec.Code)
	}
	select {
	case message := <-sender.messages:
		if message.Body != "Text-only notification" || len(message.Attachments) != 0 {
			t.Fatalf("unexpected text-only mail: %#v", message)
		}
	case <-time.After(time.Second):
		t.Fatal("text-only mail was not received")
	}
}

func TestExternalMailValidationAndLimits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	uploadTemp := t.TempDir()
	t.Setenv("TMPDIR", uploadTemp)
	cfg := config.Config{APIToken: "test-api-token", MailerEmailPrivate: "private@example.com"}
	svc := service.New(repository.NewMemoryStore(), noopMailSender{}, cfg)
	t.Cleanup(svc.Close)
	router := gin.New()
	RegisterExternal(router, svc, cfg)
	for _, tc := range []struct {
		name   string
		fields map[string]string
		files  []string
		status int
	}{
		{"missing body", nil, nil, http.StatusBadRequest},
		{"blank body", map[string]string{"body": "  "}, nil, http.StatusBadRequest},
		{"invalid address", map[string]string{"body": "note", "to": "invalid"}, nil, http.StatusBadRequest},
		{"invalid destination", map[string]string{"body": "note", "recipient": "other"}, nil, http.StatusBadRequest},
		{"conflicting destinations", map[string]string{"body": "note", "recipient": "private", "to": "other@example.com"}, nil, http.StatusBadRequest},
		{"unconfigured work", map[string]string{"body": "note", "recipient": "work"}, nil, http.StatusServiceUnavailable},
		{"large attachment", map[string]string{"body": "note"}, []string{strings.Repeat("x", 10*1024*1024+1)}, http.StatusBadRequest},
		{"large request", map[string]string{"body": "note"}, []string{strings.Repeat("x", 9*1024*1024), strings.Repeat("x", 9*1024*1024), strings.Repeat("x", 9*1024*1024), strings.Repeat("x", 9*1024*1024)}, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := externalMailRequest(t, router, tc.fields, tc.files)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body = %q", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
	for _, tc := range []struct {
		contentType, body string
		status            int
	}{
		{"application/json", `{"body":"note"}`, http.StatusUnsupportedMediaType},
		{"application/x-www-form-urlencoded", "body=note", http.StatusUnsupportedMediaType},
		{"multipart/form-data; boundary=broken", "not a multipart body", http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/external/mail/send", strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer test-api-token")
		req.Header.Set("Content-Type", tc.contentType)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("%s status = %d, want %d", tc.contentType, rec.Code, tc.status)
		}
	}
	if entries, err := os.ReadDir(uploadTemp); err != nil || len(entries) != 0 {
		t.Fatalf("temporary multipart uploads were not removed: %v, error = %v", entries, err)
	}
	// No invalid request above should have occupied a queue slot.
	for i := 0; i < 100; i++ {
		if _, err := svc.SendMail(context.Background(), service.SendMailInput{To: cfg.MailerEmailPrivate, Subject: "Queue test", Body: "note"}); err != nil {
			t.Fatalf("queue slot %d unavailable after invalid requests: %v", i, err)
		}
	}
	rec := externalMailRequest(t, router, map[string]string{"body": "note"}, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("full queue status = %d, want 503", rec.Code)
	}

	disabled := service.New(repository.NewMemoryStore(), mailer.DisabledSender{}, cfg)
	t.Cleanup(disabled.Close)
	disabledRouter := gin.New()
	RegisterExternal(disabledRouter, disabled, cfg)
	rec = externalMailRequest(t, disabledRouter, map[string]string{"body": "note"}, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled mailer status = %d, want 503", rec.Code)
	}
}

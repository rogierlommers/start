package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"start/internal/config"
	"start/internal/mailer"
	"start/internal/repository"
	"start/internal/service"

	"github.com/gin-gonic/gin"
)

func TestIncidentManagerOverviewHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	calendar := "BEGIN:VCALENDAR\n" +
		"BEGIN:VEVENT\n" +
		"DTSTART;VALUE=DATE:20200101\n" +
		"DTEND;VALUE=DATE:20200102\n" +
		"RRULE:FREQ=DAILY\n" +
		"SUMMARY:Alice Example\n" +
		"DESCRIPTION:Primary incident manager\n" +
		"END:VEVENT\n" +
		"END:VCALENDAR\n"
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(calendar))
	}))
	defer feed.Close()

	cfg := config.Config{IncidentManagerICALURL: feed.URL}
	svc := service.New(repository.NewMemoryStore(), mailer.DisabledSender{}, cfg)
	router := gin.New()
	Register(router, svc, cfg)
	t.Cleanup(svc.Close)

	rec := performJSONRequest(router, http.MethodGet, "/api/incident-manager", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	for _, want := range []string{`"timezone":"Europe/Amsterdam"`, `"summary":"Alice Example"`, `"all_day":true`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("response body missing %q: %s", want, rec.Body.String())
		}
	}
}

func TestIncidentManagerOverviewHandlerDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)
	rec := performJSONRequest(router, http.MethodGet, "/api/incident-manager", "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "not configured") {
		t.Fatalf("disabled response = status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestBankBalanceHandlerDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)
	rec := performJSONRequest(router, http.MethodGet, "/api/banking/balance", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"disabled"`) {
		t.Fatalf("disabled banking response = status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestBankBalancesResponseContainsAccountsOnly(t *testing.T) {
	encoded, err := json.Marshal(bankBalancesResponse{
		Status:   "connected",
		Accounts: []bankBalanceResponse{{AccountName: "Household", Amount: "12.34", Currency: "EUR"}},
	})
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	var response map[string]any
	if err := json.Unmarshal(encoded, &response); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if _, exists := response["account_name"]; exists {
		t.Fatalf("legacy top-level account_name remains in %s", encoded)
	}
	if _, exists := response["amount"]; exists {
		t.Fatalf("legacy top-level amount remains in %s", encoded)
	}
	accounts, ok := response["accounts"].([]any)
	if !ok || len(accounts) != 1 {
		t.Fatalf("accounts = %#v, want one account", response["accounts"])
	}
}

func TestBankTransactionsHandlerValidationAndDisabledState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	rec := performJSONRequest(router, http.MethodGet, "/api/banking/transactions?limit=0", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "between 1 and 50") {
		t.Fatalf("invalid transaction limit response = status %d body %q", rec.Code, rec.Body.String())
	}
	rec = performJSONRequest(router, http.MethodGet, "/api/banking/transactions?limit=5", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"disabled"`) || !strings.Contains(rec.Body.String(), `"accounts":[]`) {
		t.Fatalf("disabled transactions response = status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestBankAccountAliasHandlerValidationAndDisabledState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	rec := performJSONRequest(router, http.MethodPatch, "/api/banking/accounts/key/alias", `{`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid alias request status = %d body %q", rec.Code, rec.Body.String())
	}
	rec = performJSONRequest(router, http.MethodPatch, "/api/banking/accounts/key/alias", `{"alias":"Household"}`)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "not configured") {
		t.Fatalf("disabled alias response = status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestDeriveSubjectTrimsAndTruncates(t *testing.T) {
	if got := deriveSubject("  \n first line \nsecond"); got != "first line" {
		t.Fatalf("deriveSubject() = %q, want %q", got, "first line")
	}

	long := strings.Repeat("a", generatedSubjectMaxLen+5)
	if got := deriveSubject(long); got != strings.Repeat("a", generatedSubjectMaxLen) {
		t.Fatalf("deriveSubject(long) len = %d, want %d", len(got), generatedSubjectMaxLen)
	}
}

func TestCategoryAndBookmarkHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	rec := performJSONRequest(router, http.MethodPost, "/api/categories", `{"name":"General"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create category status = %d, want %d", rec.Code, http.StatusCreated)
	}

	rec = performJSONRequest(router, http.MethodPost, "/api/categories", `{"name":"General"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate category status = %d, want %d", rec.Code, http.StatusConflict)
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/categories", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list categories status = %d, want %d", rec.Code, http.StatusOK)
	}

	rec = performJSONRequest(router, http.MethodPost, "/api/bookmarks", `{"url":"https://example.com","title":"Example","tag":"work","category_id":1}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create bookmark status = %d, want %d body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"tag":"work"`) {
		t.Fatalf("create bookmark body = %q, want tag", rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodPost, "/api/bookmarks", `{"url":"https://example.com","title":"Duplicate","category_id":1}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate bookmark status = %d, want %d", rec.Code, http.StatusConflict)
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/bookmarks", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "https://example.com") {
		t.Fatalf("list bookmarks response = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodPatch, "/api/bookmarks/1", `{"url":"https://example.org","title":"Updated","tag":"reference","category_id":1}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Updated") || !strings.Contains(rec.Body.String(), `"tag":"reference"`) {
		t.Fatalf("update bookmark response = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodPatch, "/api/bookmarks/1/hidden", `{"hidden":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hidden":true`) {
		t.Fatalf("toggle hidden response = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/bookmarks", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "example.org") {
		t.Fatalf("hidden bookmark should be excluded, status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/bookmarks?include_hidden=true", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "example.org") || !strings.Contains(rec.Body.String(), `"tag":"reference"`) {
		t.Fatalf("include_hidden response = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/bookmarks/alfred?include_hidden=true", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"arg":"https://example.org"`) || !strings.Contains(rec.Body.String(), `"title":"reference - Updated"`) {
		t.Fatalf("alfred response = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodPatch, "/api/bookmarks/reorder", `{"ids":[1]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reorder status = %d, want %d", rec.Code, http.StatusOK)
	}

	rec = performJSONRequest(router, http.MethodDelete, "/api/bookmarks/1", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestBookmarkHandlersValidationErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	rec := performJSONRequest(router, http.MethodPost, "/api/categories", `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid category status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	rec = performJSONRequest(router, http.MethodPost, "/api/bookmarks", `{"url":"notaurl","category_id":0}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid bookmark status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	rec = performJSONRequest(router, http.MethodPatch, "/api/bookmarks/not-a-number", `{"url":"https://example.com","title":"x","category_id":1}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid id status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	rec = performJSONRequest(router, http.MethodPatch, "/api/bookmarks/reorder", `{"ids":[]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid reorder status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	rec = performJSONRequest(router, http.MethodPatch, "/api/bookmarks/99/hidden", `{"hidden":true}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing bookmark toggle status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}

	rec = performJSONRequest(router, http.MethodDelete, "/api/bookmarks/not-a-number", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete invalid id status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	rec = performJSONRequest(router, http.MethodDelete, "/api/bookmarks/999", "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete missing bookmark status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

func TestBookmarkCSVHandlersDoNotModifyBookmarks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	if rec := performJSONRequest(router, http.MethodPost, "/api/categories", `{"name":"General"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create category status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if rec := performJSONRequest(router, http.MethodPost, "/api/bookmarks", `{"url":"https://example.com","title":"Example","category_id":1}`); rec.Code != http.StatusCreated {
		t.Fatalf("create bookmark status = %d, want %d", rec.Code, http.StatusCreated)
	}

	rec := performJSONRequest(router, http.MethodGet, "/api/bookmark-csv", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"content":""`) {
		t.Fatalf("initial bookmark CSV = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodPut, "/api/bookmark-csv", `{"content":"\"tag1 tag2\",\"https://www.google.com\""}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `https://www.google.com`) {
		t.Fatalf("save bookmark CSV = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/bookmark-csv", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `https://www.google.com`) {
		t.Fatalf("saved bookmark CSV = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/bookmarks", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "https://example.com") || strings.Contains(rec.Body.String(), "https://www.google.com") {
		t.Fatalf("bookmarks changed after saving CSV = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/bookmarks/alfred", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"arg":"https://www.google.com"`) || !strings.Contains(rec.Body.String(), `"title":"tag1 tag2"`) {
		t.Fatalf("alfred response missing bookmark CSV item = status %d body %q", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"title":"tag1 tag2 - https://www.google.com"`) {
		t.Fatalf("Alfred bookmark CSV title unexpectedly includes the URL: %q", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"id":0`) {
		t.Fatalf("Alfred bookmark CSV item unexpectedly has an ID: %q", rec.Body.String())
	}
}

func TestAlfredBookmarkCSVItemsIgnoresCommentsAndEmptyLines(t *testing.T) {
	items := alfredBookmarkCSVItems("# personal links\n\n\"tag\",\"https://one.example\"\n\n\"other\",\"https://two.example\"")
	if len(items) != 2 {
		t.Fatalf("alfredBookmarkCSVItems() len = %d, want 2", len(items))
	}
	if items[0].Arg != "https://one.example" || items[0].Title != "tag" {
		t.Fatalf("alfredBookmarkCSVItems() = %+v", items[0])
	}
	if items[1].Arg != "https://two.example" || items[1].Title != "other" {
		t.Fatalf("alfredBookmarkCSVItems() = %+v", items[1])
	}
}

func TestReadingListHandlersAndRSS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	rec := performJSONRequest(router, http.MethodPost, "/api/reading-list/items", `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid reading list item status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	rec = performJSONRequest(router, http.MethodPost, "/api/reading-list/items", `{"url":"https://example.com/article","title":"Article"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add reading list item status = %d, want %d", rec.Code, http.StatusCreated)
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/reading-list/items", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Article") {
		t.Fatalf("list reading items response = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/reading-list/rss", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<rss") || !strings.Contains(rec.Body.String(), "start reading list") {
		t.Fatalf("rss response = status %d body %q", rec.Code, rec.Body.String())
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/reading-list/bookmarklet-input", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing bookmarklet url status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/reading-list/bookmarklet-input?url='https://example.net'&return_to=https://reader.example.net/back", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("bookmarklet confirmation status = %d, want %d body=%q", rec.Code, http.StatusOK, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "" {
		t.Fatalf("bookmarklet confirmation location = %q, want no redirect", got)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Fatalf("bookmarklet confirmation content type = %q, want text/html", got)
	}
	for _, want := range []string{"Save to your reading list", "https://example.net", `method="post"`, `name="csrf_token"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("bookmarklet confirmation body = %q, want %q", rec.Body.String(), want)
		}
	}
}

func TestReadingListRequestDiagnosticsStayOutOfPublicRSS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	req := httptest.NewRequest(http.MethodPost, "/api/reading-list/items", strings.NewReader(`{"url":"https://example.com/"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "192.0.2.10:54321"
	req.Header.Set("User-Agent", "ReadingListTest/1.0")
	req.Header.Set("Referer", "https://example.com/article?token=private#section")
	req.Header.Set("X-Forwarded-For", "203.0.113.99, 192.0.2.10")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add-item status = %d, want 201", rec.Code)
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/reading-list/items", "")
	var items []struct {
		ClientIP  string `json:"client_ip"`
		UserAgent string `json:"user_agent"`
		Referer   string `json:"referer"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil || len(items) != 1 {
		t.Fatalf("list response = %q, err = %v", rec.Body.String(), err)
	}
	if items[0].ClientIP != "203.0.113.99" || items[0].UserAgent != "ReadingListTest/1.0" || items[0].Referer != "https://example.com" {
		t.Fatalf("list diagnostics = %+v", items[0])
	}

	rec = performJSONRequest(router, http.MethodGet, "/api/reading-list/rss", "")
	for _, sensitive := range []string{"203.0.113.99", "ReadingListTest", "example.com/article"} {
		if strings.Contains(rec.Body.String(), sensitive) {
			t.Fatalf("public RSS leaked %q", sensitive)
		}
	}
}

func TestReadingListClientIPFallsBackWhenForwardedForIsInvalid(t *testing.T) {
	for _, forwarded := range []string{"", "not-an-ip", "not-an-ip, 203.0.113.99"} {
		req := httptest.NewRequest(http.MethodGet, "/api/reading-list/bookmarklet-input", nil)
		req.RemoteAddr = "[2001:db8::1]:54321"
		req.Header.Set("X-Forwarded-For", forwarded)
		ip, _, _ := readingListRequestDiagnostics(req)
		if ip != "2001:db8::1" {
			t.Fatalf("X-Forwarded-For %q: client IP = %q, want connection IP", forwarded, ip)
		}
	}
}

func TestReadingListClientIPAcceptsForwardedIPv6(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/reading-list/bookmarklet-input", nil)
	req.RemoteAddr = "192.0.2.10:54321"
	req.Header.Set("X-Forwarded-For", " 2001:db8::2 , 192.0.2.10")
	ip, _, _ := readingListRequestDiagnostics(req)
	if ip != "2001:db8::2" {
		t.Fatalf("client IP = %q, want forwarded IPv6", ip)
	}
}

func TestReadingListPOSTCapturesRequestDiagnostics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)
	req := httptest.NewRequest(http.MethodPost, "/api/reading-list/items", strings.NewReader(`{"url":"https://example.com/"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "[2001:db8::1]:54321"
	req.Header.Set("User-Agent", "ReadingListAPI/1.0")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ClientIP  string `json:"client_ip"`
		UserAgent string `json:"user_agent"`
		Referer   string `json:"referer"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ClientIP != "2001:db8::1" || created.UserAgent != "ReadingListAPI/1.0" || created.Referer != "" {
		t.Fatalf("POST diagnostics = %+v", created)
	}
}

func TestOpenAPISpecRoute(t *testing.T) {
	t.Chdir("../..")
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil)

	handlers{}.openapiSpec(c)

	if rec.Code != http.StatusOK {
		t.Fatalf("openapi status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "swagger:") {
		t.Fatalf("openapi response does not contain a Swagger document: %q", rec.Body.String())
	}
}

func TestRemovedBimcollabRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sender := capturingMailSender{messages: make(chan mailer.Message, 4)}
	router, _ := newAPITestRouterWithSender(t, sender)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut} {
		rec := performJSONRequest(router, method, "/api/bimcollab-callback", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s removed callback status = %d, want 404", method, rec.Code)
		}
	}
	// A normal mail request acts as a queue barrier: no callback reports may precede it.
	rec := performMultipartRequest(t, router, http.MethodPost, "/api/mail/send", map[string]string{
		"body": "Notify still works", "recipient": "private",
	}, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("Notify status = %d, want 202", rec.Code)
	}
	select {
	case message := <-sender.messages:
		if message.Body != "Notify still works" || message.To != "private@example.com" {
			t.Fatalf("unexpected email after removed callback requests: %#v", message)
		}
	case <-time.After(time.Second):
		t.Fatal("Notify mail was not received")
	}
}

func TestSendMailHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	disabledRouter, _ := newAPITestRouter(t)

	rec := performMultipartRequest(t, disabledRouter, http.MethodPost, "/api/mail/send", map[string]string{
		"body":    "hello",
		"subject": "subject",
		"to":      "person@example.com",
	}, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled mailer status = %d, want %d body=%q", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}

	enabledRouter, _ := newAPITestRouterWithSender(t, noopMailSender{})
	rec = performMultipartRequest(t, enabledRouter, http.MethodPost, "/api/mail/send", map[string]string{
		"body":      "finish quarterly report",
		"recipient": "work",
	}, map[string]string{"attachments": "note.txt:hello world"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("accepted mail status = %d, want %d body=%q", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "mail sent: 73 B") {
		t.Fatalf("accepted mail body = %q", rec.Body.String())
	}
}

type capturingMailSender struct {
	messages chan mailer.Message
}

func (s capturingMailSender) Send(_ context.Context, message mailer.Message) error {
	s.messages <- message
	return nil
}

func TestSendMailRecipientSelection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, recipient, body, subject, to string
	}{
		{"private preserves prefix", "private", "w keep this text", "w keep this text", "private@example.com"},
		{"work without prefix", "work", "finish report\nToday", "finish report", "work@example.com"},
		{"work preserves prefix", "work", "W message", "W message", "work@example.com"},
		{"explicit subject", "work", "message", "Custom subject", "work@example.com"},
		{"default private with explicit subject", "", "message", "Custom subject", "private@example.com"},
		{"default private", "", "message", "message", "private@example.com"},
		{"default private preserves lowercase prefix", "", "w message", "w message", "private@example.com"},
		{"default private preserves uppercase prefix", "", "W message", "W message", "private@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sender := capturingMailSender{messages: make(chan mailer.Message, 1)}
			router, _ := newAPITestRouterWithSender(t, sender)
			fields := map[string]string{"body": tc.body, "recipient": tc.recipient}
			if strings.Contains(tc.name, "explicit subject") {
				fields["subject"] = tc.subject
			}
			rec := performMultipartRequest(t, router, http.MethodPost, "/api/mail/send", fields, map[string]string{"attachments": "note.txt:file content"})
			if rec.Code != http.StatusAccepted {
				t.Fatalf("status = %d body = %q", rec.Code, rec.Body.String())
			}
			select {
			case message := <-sender.messages:
				if message.To != tc.to || message.Body != tc.body || message.Subject != tc.subject {
					t.Fatalf("unexpected message: %#v", message)
				}
				if len(message.Attachments) != 1 || message.Attachments[0].Filename != "note.txt" || string(message.Attachments[0].Data) != "file content" {
					t.Fatalf("unexpected attachments: %#v", message.Attachments)
				}
			case <-time.After(time.Second):
				t.Fatal("queued mail was not received")
			}
		})
	}
}

func TestSendMailRecipientValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouterWithSender(t, noopMailSender{})
	for _, fields := range []map[string]string{
		{"body": "message", "recipient": "other"},
		{"body": "message", "recipient": "work", "to": "other@example.com"},
		{"body": "   ", "recipient": "private"},
	} {
		rec := performMultipartRequest(t, router, http.MethodPost, "/api/mail/send", fields, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("fields = %v status = %d body = %q", fields, rec.Code, rec.Body.String())
		}
	}
	cfg := config.Config{MailerEmailPrivate: "private@example.com"}
	svc := service.New(repository.NewMemoryStore(), noopMailSender{}, cfg)
	t.Cleanup(svc.Close)
	unconfigured := gin.New()
	Register(unconfigured, svc, cfg)
	rec := performMultipartRequest(t, unconfigured, http.MethodPost, "/api/mail/send", map[string]string{"body": "message", "recipient": "work"}, nil)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "destination is not configured") {
		t.Fatalf("missing work destination: status = %d body = %q", rec.Code, rec.Body.String())
	}
}

func TestSendMailAttachmentSizeLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouterWithSender(t, noopMailSender{})
	for _, size := range []int{10 * 1024 * 1024, 10*1024*1024 + 1} {
		rec := performMultipartRequest(t, router, http.MethodPost, "/api/mail/send", map[string]string{"body": "message", "recipient": "private"}, map[string]string{"attachments": "large.txt:" + strings.Repeat("a", size)})
		want := http.StatusAccepted
		if size > 10*1024*1024 {
			want = http.StatusBadRequest
		}
		if rec.Code != want {
			t.Fatalf("size = %d status = %d, want %d", size, rec.Code, want)
		}
	}
}

func TestStorageHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	// missing file field
	rec := performMultipartRequest(t, router, http.MethodPost, "/api/storage/upload", nil, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing file status = %d, want %d body=%q", rec.Code, http.StatusBadRequest, rec.Body.String())
	}

	rec = performMultipartRequest(t, router, http.MethodPost, "/api/storage/upload", nil, map[string]string{"file": "one.txt:hello"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("single upload status = %d, want %d body=%q", rec.Code, http.StatusCreated, rec.Body.String())
	}

	// duplicate
	rec = performMultipartRequest(t, router, http.MethodPost, "/api/storage/uploads", nil, map[string]string{
		"files": "one.txt:again",
	})
	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("duplicate multi upload status = %d, want %d body=%q", rec.Code, http.StatusMultiStatus, rec.Body.String())
	}

	rec = performMultipartRequest(t, router, http.MethodPost, "/api/storage/uploads", nil, map[string]string{
		"files": "two.txt:world",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("second multi upload status = %d, want %d", rec.Code, http.StatusCreated)
	}

	// too many files
	rec = performMultipartFilesRequest(t, router, http.MethodPost, "/api/storage/uploads", maxUploadFilesPerRequest+1)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("too many files status = %d, want %d body=%q", rec.Code, http.StatusBadRequest, rec.Body.String())
	}

	// list
	rec = performJSONRequest(router, http.MethodGet, "/api/storage/files", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "one.txt") || !strings.Contains(rec.Body.String(), "two.txt") {
		t.Fatalf("list storage files response = status %d body %q", rec.Code, rec.Body.String())
	}

	// download regular file (attachment)
	rec = performJSONRequest(router, http.MethodGet, "/api/storage/files/one.txt", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("download storage file status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "attachment") || !strings.Contains(got, "one.txt") {
		t.Fatalf("Content-Disposition = %q, want attachment header", got)
	}

	// download missing file
	rec = performJSONRequest(router, http.MethodGet, "/api/storage/files/nope.txt", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing file status = %d, want %d", rec.Code, http.StatusNotFound)
	}

	// download file with path traversal
	rec = performJSONRequest(router, http.MethodGet, "/api/storage/files/%2F%2F..%2Fetc%2Fpasswd", "")
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
		t.Fatalf("path traversal status = %d, want bad request or not found", rec.Code)
	}
}

func TestStorageHandlerImageInline(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newAPITestRouter(t)

	// Upload a PNG file (the data will be tiny, content-type from extension).
	rec := performMultipartRequest(t, router, http.MethodPost, "/api/storage/upload", nil, map[string]string{"file": "photo.png:PNG"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload png status = %d, want %d body=%q", rec.Code, http.StatusCreated, rec.Body.String())
	}

	// Downloading an image should serve it inline via c.File (no Content-Disposition attachment).
	rec = performJSONRequest(router, http.MethodGet, "/api/storage/files/photo.png", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("download png status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Disposition"); strings.Contains(got, "attachment") {
		t.Fatalf("Content-Disposition = %q, image should be served inline", got)
	}
}

type noopMailSender struct{}

func (noopMailSender) Send(_ context.Context, _ mailer.Message) error {
	return nil
}

func newAPITestRouter(t *testing.T) (*gin.Engine, config.Config) {
	t.Helper()
	return newAPITestRouterWithSender(t, mailer.DisabledSender{})
}

func newAPITestRouterWithSender(t *testing.T, sender mailer.Sender) (*gin.Engine, config.Config) {
	t.Helper()

	cfg := config.Config{
		StorageUploadDir:   t.TempDir(),
		StorageMaxUploadMB: 5,
		MailerEmailPrivate: "private@example.com",
		MailerEmailWork:    "work@example.com",
	}

	svc := service.New(repository.NewMemoryStore(), sender, cfg)
	svc.StartMailWorker()
	router := gin.New()
	Register(router, svc, cfg)
	RegisterPublic(router, svc, cfg)

	t.Cleanup(func() {
		svc.Close()
	})

	return router, cfg
}

func performJSONRequest(router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	var reqBody *strings.Reader
	if body == "" {
		reqBody = strings.NewReader("")
	} else {
		reqBody = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reqBody)
	if method != http.MethodGet && method != http.MethodDelete {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// performMultipartFilesRequest sends n distinct files under the "files" field to test limits.
func performMultipartFilesRequest(t *testing.T, router *gin.Engine, method, path string, n int) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for i := 0; i < n; i++ {
		part, err := writer.CreateFormFile("files", fmt.Sprintf("file%d.txt", i))
		if err != nil {
			t.Fatalf("CreateFormFile(%d) error = %v", i, err)
		}
		if _, err := part.Write([]byte("data")); err != nil {
			t.Fatalf("Write(%d) error = %v", i, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer.Close() error = %v", err)
	}
	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func performMultipartRequest(t *testing.T, router *gin.Engine, method, path string, fields map[string]string, files map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatalf("WriteField(%q) error = %v", key, err)
		}
	}
	for field, spec := range files {
		parts := strings.SplitN(spec, ":", 2)
		filename := parts[0]
		content := ""
		if len(parts) == 2 {
			content = parts[1]
		}
		part, err := writer.CreateFormFile(field, filename)
		if err != nil {
			t.Fatalf("CreateFormFile(%q) error = %v", field, err)
		}
		if _, err := part.Write([]byte(content)); err != nil {
			t.Fatalf("Write file content error = %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("multipart writer close error = %v", err)
	}

	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

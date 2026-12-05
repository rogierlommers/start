package httpweb

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLegalPagesIncludeConfiguredContact(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterPublicWithContact(router, "privacy@example.com")

	for _, test := range []struct {
		path   string
		marker string
		other  string
	}{
		{path: "/privacy", marker: "Privacy notice", other: `/terms`},
		{path: "/terms", marker: "Terms of use", other: `/privacy`},
	} {
		req := httptest.NewRequest(http.MethodGet, test.path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want %d", test.path, rec.Code, http.StatusOK)
		}
		body := rec.Body.String()
		for _, want := range []string{test.marker, "privacy@example.com", test.other} {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s body missing %q", test.path, want)
			}
		}
		if strings.Contains(body, "/login") || strings.Contains(body, "secure session cookies") {
			t.Fatalf("GET %s still references application authentication", test.path)
		}
		if !strings.Contains(body, `<a href="/">Dashboard</a>`) {
			t.Fatalf("GET %s missing dashboard link", test.path)
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=300" {
			t.Fatalf("GET %s Cache-Control = %q", test.path, got)
		}
	}
}

func TestAppHomeBookmarkLinksStayInSameTab(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	Register(router, "2026-05-04T00:00:00Z")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	body := rec.Body.String()
	if !strings.Contains(body, `<a href="${escAttr(bm.url)}"`) {
		t.Fatalf("home page missing bookmark link template: %q", body)
	}
	if strings.Contains(body, `<a href="${escAttr(bm.url)}" target="_blank"`) {
		t.Fatalf("home page bookmark links still open in a new tab: %q", body)
	}
}

func TestAppHomeIncludesBookmarkCSVImport(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	Register(router, "2026-05-04T00:00:00Z")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	body := rec.Body.String()
	for _, want := range []string{
		`id="bookmark-csv-form"`,
		`id="bookmark-csv"`,
		`wrap="off"`,
		`placeholder="&quot;tag1 tag2 tag3&quot;,&quot;http://www.google.com&quot;"`,
		`Changes here do not affect bookmarks above.`,
		`async function loadBookmarkCSV()`,
		`await apiFetch('/api/bookmark-csv', {`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("home page missing bookmark CSV import marker %q", want)
		}
	}
}

func TestAppHomeUsesPlainStorageLinksWithoutAuthenticationUI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	Register(router, "build-123")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, unwanted := range []string{"/login", "/logout", "secret-key", "storageSecretKey", "res.status === 401"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("home page still contains authentication marker %q", unwanted)
		}
	}
	for _, want := range []string{`const fileUrl = ` + "`/api/storage/files/${encodeURIComponent(f.filename)}`", `href="${fileUrl}"`, `src="${fileUrl}"`, "build-123"} {
		if !strings.Contains(body, want) {
			t.Fatalf("home page missing %q", want)
		}
	}
}

func TestAppHomeIncludesBankBalanceCard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	Register(router, "2026-10-10T00:00:00Z")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	for _, want := range []string{
		`data-tab="banking"`,
		`id="tab-banking"`,
		`id="bank-balance-card"`,
		`id="bank-balances-list"`,
		`href="/api/banking/connect"`,
		`function renderBankAccount`,
		`async function renameBankAccount`,
		`function renderBankTransaction`,
		`async function loadBankBalance`,
		`async function loadBankTransactions`,
		`function updateBankingHeadingAge`,
		`old data)`,
		`setInterval(updateBankingHeadingAge, 30 * 1000)`,
		`/api/banking/balance`,
		`/api/banking/transactions?limit=5`,
		`/api/banking/accounts/${encodeURIComponent(account.account_key)}/alias`,
		`tabName === 'banking'`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("home page missing banking marker %q", want)
		}
	}
}

func TestAppHomeIncludesReadOnlyIncidentManagerOverview(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	Register(router, "2026-05-04T00:00:00Z")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	body := rec.Body.String()
	for _, want := range []string{
		`data-tab="incident-manager"`,
		`id="tab-incident-manager"`,
		`id="incident-manager-status"`,
		`async function loadIncidentManagerOverview()`,
		`await apiFetch('/api/incident-manager')`,
		`${escHtml(summary)}`,
		`No incident-manager duties found for the upcoming 14 days.`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("home page missing incident-manager marker %q", want)
		}
	}
	if strings.Contains(body, `id="incident-manager-duties" contenteditable`) {
		t.Fatal("incident-manager overview must be read-only")
	}
}

package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"html/template"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"start/internal/service"

	"github.com/gin-gonic/gin"
)

const bookmarkletCSRFCookie = "__Host-start_reading_list_csrf"

var readingListSaveForm = template.Must(template.New("reading-list-save").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Save to your reading list</title>
  <style>
    :root { color-scheme: light dark; font-family: ui-sans-serif, system-ui, sans-serif; }
    body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: #f4f1eb; color: #25231f; }
    main { box-sizing: border-box; width: min(92vw, 600px); padding: clamp(2rem, 8vw, 4rem); background: #fffdf9; border: 1px solid #ded8cf; border-radius: 24px; }
    h1 { font-size: clamp(1.8rem, 5vw, 2.6rem); letter-spacing: -.04em; }
    p { color: #6b655c; line-height: 1.6; }
    label { display: block; margin: 1.25rem 0 .4rem; font-weight: 600; }
    input { box-sizing: border-box; width: 100%; padding: .75rem; border: 1px solid #ded8cf; border-radius: 8px; font: inherit; }
    button { margin: 1.5rem 1rem 0 0; padding: .8rem 1.1rem; border: 0; border-radius: 10px; background: #2868a5; color: white; font: inherit; font-weight: 700; cursor: pointer; }
    a { color: #2868a5; }
    @media (prefers-color-scheme: dark) {
      body { background: #1f211f; color: #f5f1e9; }
      main { background: #292b28; border-color: #454740; }
      p { color: #b8b3a9; }
      input { background: #20221f; color: #f5f1e9; border-color: #454740; }
      a { color: #93c5fd; }
    }
  </style>
</head>
<body>
  <main>
    <h1>Save to your reading list</h1>
    <p>Review the address, then select Save. Nothing has been saved yet.</p>
    <form action="/api/reading-list/bookmarklet-input" method="post">
      <input type="hidden" name="csrf_token" value="{{ .CSRFToken }}">
      <label for="url">Address</label>
      <input id="url" name="url" type="url" value="{{ .URL }}" required>
      <label for="title">Title (optional)</label>
      <input id="title" name="title" type="text" value="{{ .Title }}">
      <button type="submit">Save</button>
      <a href="/">Cancel</a>
    </form>
  </main>
</body>
</html>`))

type readingListSaveFormData struct {
	URL       string
	Title     string
	CSRFToken string
}

// readingListBookmarkletForm godoc
// @Summary Review a bookmarklet URL before saving (VoidAuth ingress required)
// @Tags reading-list
// @Produce html
// @Param url query string true "URL to review; GET never saves it"
// @Param title query string false "Optional title"
// @Success 200 {string} string "Save form with a CSRF token"
// @Failure 400 {object} apiErrorResponse
// @Failure 500 {object} apiErrorResponse
// @Router /api/reading-list/bookmarklet-input [get]
func (h handlers) readingListBookmarkletForm(c *gin.Context) {
	bookmarkletHeaders(c)
	// A no-referrer policy can cause browsers to send Origin: null on form POSTs.
	// Same-origin preserves Origin for validation without leaking URLs to other sites.
	c.Header("Referrer-Policy", "same-origin")
	rawURL := strings.Trim(strings.TrimSpace(c.Query("url")), "'\"")
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		c.JSON(http.StatusBadRequest, apiErrorResponse{Error: "url must be a valid http or https URL"})
		return
	}

	// The host-prefixed cookie cannot be planted by a sibling domain. It is only
	// a CSRF nonce, not a login session or API credential; VoidAuth remains upstream.
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		c.JSON(http.StatusInternalServerError, apiErrorResponse{Error: "failed to prepare save form"})
		return
	}
	token := base64.RawURLEncoding.EncodeToString(nonce)
	var body bytes.Buffer
	if err := readingListSaveForm.Execute(&body, readingListSaveFormData{
		URL: rawURL, Title: c.Query("title"), CSRFToken: token,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, apiErrorResponse{Error: "failed to render save form"})
		return
	}
	setBookmarkletCSRFCookie(c, token, 15*60)
	c.Data(http.StatusOK, "text/html; charset=utf-8", body.Bytes())
}

// saveReadingListItemFromBookmarklet godoc
// @Summary Save a reviewed bookmarklet URL (VoidAuth ingress and CSRF checks required)
// @Tags reading-list
// @Accept x-www-form-urlencoded
// @Produce html
// @Param url formData string true "URL to save"
// @Param title formData string false "Optional title"
// @Param csrf_token formData string true "Token from the save form; matching secure cookie and same-origin Origin header required"
// @Success 200 {string} string "Saved-item confirmation page"
// @Failure 400 {object} apiErrorResponse
// @Failure 403 {object} apiErrorResponse
// @Failure 500 {object} apiErrorResponse
// @Router /api/reading-list/bookmarklet-input [post]
func (h handlers) saveReadingListItemFromBookmarklet(c *gin.Context) {
	bookmarkletHeaders(c)
	if !validBookmarkletCSRF(c) {
		c.JSON(http.StatusForbidden, apiErrorResponse{Error: "invalid or expired save form; open the bookmarklet again"})
		return
	}
	clientIP, userAgent, referer := readingListRequestDiagnostics(c.Request)
	item, err := h.svc.AddReadingListItem(c.Request.Context(), service.AddReadingListItemInput{
		URL: c.PostForm("url"), Title: c.PostForm("title"),
		ClientIP: clientIP, UserAgent: userAgent, Referer: referer,
	})
	if err != nil {
		if errors.Is(err, service.ErrInvalidReadingListInput) {
			c.JSON(http.StatusBadRequest, apiErrorResponse{Error: err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, apiErrorResponse{Error: "failed to add reading list item"})
		return
	}
	setBookmarkletCSRFCookie(c, "", -1)
	parsed, _ := url.Parse(item.URL)
	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = parsed.Host
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = readingListSavedPage.Execute(c.Writer, readingListSavedPageData{
		Title: title, Host: parsed.Host, URL: item.URL,
		SavedAt: item.CreatedAt.Format("2 January 2006, 15:04 MST"),
	})
}

func validBookmarkletCSRF(c *gin.Context) bool {
	if c.GetHeader("Origin") != requestBaseURL(c) {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024)
	if err := c.Request.ParseForm(); err != nil || len(c.Request.PostForm["csrf_token"]) != 1 {
		return false
	}
	var cookieToken string
	count := 0
	for _, cookie := range c.Request.Cookies() {
		if cookie.Name == bookmarkletCSRFCookie {
			cookieToken = cookie.Value
			count++
		}
	}
	nonce, err := base64.RawURLEncoding.DecodeString(cookieToken)
	return count == 1 && err == nil && len(nonce) == 32 &&
		hmac.Equal([]byte(cookieToken), []byte(c.Request.PostForm.Get("csrf_token")))
}

func setBookmarkletCSRFCookie(c *gin.Context, token string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: bookmarkletCSRFCookie, Value: token, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

func bookmarkletHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
}

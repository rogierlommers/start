package httpapi

import (
	"errors"
	"mime"
	"net/http"

	"start/internal/config"
	"start/internal/httpmiddleware"
	"start/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterExternal exposes only the operations needed by token-authenticated clients.
// Keep all other API routes behind the VoidAuth-protected ingress.
func RegisterExternal(router gin.IRouter, svc *service.Service, cfg config.Config) {
	h := handlers{svc: svc, cfg: cfg}
	external := router.Group("/api/external")
	bearer := httpmiddleware.RequireAPIToken(cfg.APIToken, false)
	queryOrBearer := httpmiddleware.RequireAPIToken(cfg.APIToken, true)
	external.POST("/reading-list/items", bearer, h.addExternalReadingListItem)
	external.POST("/mail/send", bearer, h.sendExternalMail)
	external.GET("/reading-list/rss", queryOrBearer, h.getExternalReadingListRSS)
	external.GET("/bookmarks", bearer, h.listExternalBookmarks)
	external.GET("/bookmarks/alfred", bearer, h.listExternalBookmarksAlfred)
}

const maxExternalMailBytes = 32 * 1024 * 1024

// sendExternalMail godoc
// @Summary Queue email using an API token
// @Description Uses the same mail payload as Notify. Bearer authentication only. Total multipart request limit is 32 MiB; each attachment is limited to 10 MiB.
// @Tags external
// @Accept mpfd
// @Produce plain
// @Security ExternalBearerAuth
// @Param body formData string true "Email body"
// @Param subject formData string false "Email subject (generated from body when omitted)"
// @Param to formData string false "Explicit recipient email address"
// @Param recipient formData string false "Configured destination (defaults to private when to is omitted); cannot be combined with to" Enums(private, work)
// @Param attachments formData file false "File attachments (repeat for multiple files)"
// @Success 202 "Mail accepted for sending"
// @Failure 400 "Invalid mail payload"
// @Failure 401 {object} apiErrorResponse
// @Failure 413 "Request exceeds 32 MiB"
// @Failure 415 "Multipart form required"
// @Failure 503 "External API or mail service unavailable"
// @Router /api/external/mail/send [post]
func (h handlers) sendExternalMail(c *gin.Context) {
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		c.String(http.StatusUnsupportedMediaType, "mail requires multipart/form-data")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxExternalMailBytes)
	if err := c.Request.ParseMultipartForm(10 * 1024 * 1024); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			c.String(http.StatusRequestEntityTooLarge, "mail request exceeds 32 MiB")
		} else {
			c.String(http.StatusBadRequest, "invalid multipart mail request")
		}
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	h.sendMail(c)
}

// addExternalReadingListItem godoc
// @Summary Add reading-list item using an API token
// @Tags external
// @Accept json
// @Produce json
// @Security ExternalBearerAuth
// @Param request body addReadingListItemRequest true "Reading-list payload"
// @Success 201 {object} readingListItemResponse
// @Failure 400 {object} apiErrorResponse
// @Failure 401 {object} apiErrorResponse
// @Failure 415 {object} apiErrorResponse
// @Failure 500 {object} apiErrorResponse
// @Failure 503 {object} apiErrorResponse
// @Router /api/external/reading-list/items [post]
func (h handlers) addExternalReadingListItem(c *gin.Context) {
	h.addReadingListItem(c)
}

// getExternalReadingListRSS godoc
// @Summary Reading-list RSS feed using an API token
// @Tags external
// @Produce application/rss+xml
// @Security ExternalBearerAuth
// @Security ExternalQueryToken
// @Success 200 {string} string "RSS feed XML"
// @Failure 401 {object} apiErrorResponse
// @Failure 500 {object} apiErrorResponse
// @Failure 503 {object} apiErrorResponse
// @Router /api/external/reading-list/rss [get]
func (h handlers) getExternalReadingListRSS(c *gin.Context) {
	h.getReadingListRSS(c)
}

// listExternalBookmarks godoc
// @Summary List bookmarks using an API token
// @Tags external
// @Produce json
// @Security ExternalBearerAuth
// @Param include_hidden query bool false "Include hidden bookmarks"
// @Success 200 {array} bookmarkResponse
// @Failure 401 {object} apiErrorResponse
// @Failure 500 {object} apiErrorResponse
// @Failure 503 {object} apiErrorResponse
// @Router /api/external/bookmarks [get]
func (h handlers) listExternalBookmarks(c *gin.Context) {
	h.listBookmarks(c)
}

// listExternalBookmarksAlfred godoc
// @Summary List bookmarks in Alfred format using an API token
// @Tags external
// @Produce json
// @Security ExternalBearerAuth
// @Param include_hidden query bool false "Include hidden bookmarks"
// @Success 200 {object} alfredBookmarksResponse
// @Failure 401 {object} apiErrorResponse
// @Failure 500 {object} apiErrorResponse
// @Failure 503 {object} apiErrorResponse
// @Router /api/external/bookmarks/alfred [get]
func (h handlers) listExternalBookmarksAlfred(c *gin.Context) {
	h.listBookmarksAlfred(c)
}

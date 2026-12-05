package httpapi

import (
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
	external.GET("/reading-list/rss", queryOrBearer, h.getExternalReadingListRSS)
	external.GET("/bookmarks", bearer, h.listExternalBookmarks)
	external.GET("/bookmarks/alfred", bearer, h.listExternalBookmarksAlfred)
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

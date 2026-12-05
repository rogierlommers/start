package httpweb

import (
	"bytes"
	_ "embed"
	"html/template"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed web/index.html
var indexHTML string

//go:embed web/privacy.html
var privacyHTML string

//go:embed web/terms.html
var termsHTML string

var homePageTemplate = template.Must(template.New("index").Parse(indexHTML))
var privacyPageTemplate = template.Must(template.New("privacy").Parse(privacyHTML))
var termsPageTemplate = template.Must(template.New("terms").Parse(termsHTML))

type handlers struct {
	appBuildTime string
	contactEmail string
}

type homePageData struct {
	AppBuildTime string
}

// RegisterPublic registers legal HTML routes.
func RegisterPublic(router gin.IRouter) {
	RegisterPublicWithContact(router, "")
}

// RegisterPublicWithContact registers legal HTML routes and contact details.
func RegisterPublicWithContact(router gin.IRouter, contactEmail string) {
	h := handlers{contactEmail: strings.TrimSpace(contactEmail)}

	router.GET("/privacy", h.privacyPage)
	router.GET("/terms", h.termsPage)
}

type legalPageData struct {
	ContactEmail string
}

func (h handlers) privacyPage(c *gin.Context) {
	h.renderLegalPage(c, privacyPageTemplate)
}

func (h handlers) termsPage(c *gin.Context) {
	h.renderLegalPage(c, termsPageTemplate)
}

func (h handlers) renderLegalPage(c *gin.Context, pageTemplate *template.Template) {
	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, legalPageData{ContactEmail: h.contactEmail}); err != nil {
		c.String(http.StatusInternalServerError, "failed to render legal page")
		return
	}
	c.Header("Cache-Control", "public, max-age=300")
	c.Data(http.StatusOK, "text/html; charset=utf-8", buf.Bytes())
}

// Register registers the dashboard HTML route.
func Register(router gin.IRouter, appBuildTime string) {
	h := handlers{appBuildTime: appBuildTime}

	router.GET("/", h.appHome)
}

func (h handlers) appHome(c *gin.Context) {
	var buf bytes.Buffer
	if err := homePageTemplate.Execute(&buf, homePageData{AppBuildTime: h.appBuildTime}); err != nil {
		c.String(http.StatusInternalServerError, "failed to render home page")
		return
	}

	c.Data(http.StatusOK, "text/html; charset=utf-8", buf.Bytes())
}

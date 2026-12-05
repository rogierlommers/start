package httpmiddleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// RequireAPIToken protects external routes; an empty configured token fails closed.
// Query tokens are only enabled for RSS readers that cannot send headers.
func RequireAPIToken(token string, allowQuery bool) gin.HandlerFunc {
	token = strings.TrimSpace(token)
	expected := sha256.Sum256([]byte(token))
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if token == "" {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "external API is not configured"})
			return
		}

		provided := requestAPIToken(c.Request, allowQuery)
		actual := sha256.Sum256([]byte(provided))
		if provided == "" || subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
			c.Header("WWW-Authenticate", `Bearer realm="start-external-api"`)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or missing API token"})
			return
		}
		// Strip URL credentials before downstream code or recovery can dump the request.
		if allowQuery {
			query := c.Request.URL.Query()
			if query.Has("token") {
				query.Del("token")
				c.Request.URL.RawQuery = query.Encode()
				c.Request.RequestURI = c.Request.URL.RequestURI()
			}
		}
		c.Next()
	}
}

func requestAPIToken(r *http.Request, allowQuery bool) string {
	// A supplied Authorization header takes precedence; malformed headers must not
	// silently fall back to a query token, and duplicate credentials are rejected.
	if headers, present := r.Header["Authorization"]; present {
		if len(headers) != 1 {
			return ""
		}
		parts := strings.Fields(headers[0])
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			return ""
		}
		return parts[1]
	}
	if !allowQuery {
		return ""
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["token"]) != 1 {
		return ""
	}
	return query.Get("token")
}

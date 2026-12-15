// Package httpin is the inbound HTTP adapter (Gin).
package httpin

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/lfcifuentes/habla/examples/hexagonal/internal/app"
	"github.com/lfcifuentes/habla/examples/hexagonal/internal/domain"
	"github.com/lfcifuentes/habla/httpapi"
	ginapi "github.com/lfcifuentes/habla/httpapi/gin"
)

const agencyKey = "current_agency_id"

// DevAuth stands in for your authentication (in Laravel: Passport + current_agency_id).
// It accepts "Authorization: Bearer dev-admin" and reads the agency from X-Agency-ID.
// Replace it with real JWT or session validation.
func DevAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer dev-admin" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		c.Set(agencyKey, c.GetHeader("X-Agency-ID")) // "" = global translations
		c.Next()
	}
}

// TenantFromGin reads the tenant from the authenticated identity, never from the body or the query string.
func TenantFromGin(c *gin.Context) (string, error) {
	v, ok := c.Get(agencyKey)
	if !ok {
		return "", httpapi.ErrUnauthorized
	}
	return v.(string), nil
}

func NewRouter(welcome *app.Welcome, i18nSvc *httpapi.Service) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())

	// Public product API: runs the use case with the tenant in the context.
	r.GET("/welcome", func(c *gin.Context) {
		ctx := domain.WithTenant(c.Request.Context(), c.GetHeader("X-Agency-ID"))
		unread, _ := strconv.Atoi(c.DefaultQuery("unread", "0"))
		lang := c.DefaultQuery("lang", "es")
		c.JSON(http.StatusOK, gin.H{"message": welcome.Message(ctx, lang, c.DefaultQuery("name", "Luis"), unread)})
	})

	// Protected translation admin API.
	ginapi.Register(r.Group("/admin/i18n", DevAuth()), i18nSvc, TenantFromGin)
	return r
}

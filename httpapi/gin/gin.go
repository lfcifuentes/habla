// Package ginapi mounts httpapi.Service on Gin.
package ginapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/httpapi"
)

// TenantFunc resolves the tenant from the Gin context (JWT, session,
// current agency...). nil means no multi-tenancy.
type TenantFunc func(c *gin.Context) (string, error)

// Register registers the routes on rg (a *gin.Engine or a *gin.RouterGroup,
// for example r.Group("/api/i18n", authMiddleware)). The routes are the
// same as httpapi.NewHandler.
func Register(rg gin.IRouter, svc *httpapi.Service, tenant TenantFunc) {
	h := &handler{svc: svc, tenant: tenant}
	rg.GET("/messages", h.wrap(h.list))
	rg.PUT("/messages", h.wrap(h.putMany))
	rg.GET("/locales", h.wrap(h.locales))
	rg.GET("/locales/:locale/messages/*key", h.wrap(h.get))
	rg.PUT("/locales/:locale/messages/*key", h.wrap(h.put))
	rg.DELETE("/locales/:locale/messages/*key", h.wrap(h.del))
	rg.GET("/files/:file", h.wrap(h.file))
	rg.POST("/export", h.wrap(h.export))
	rg.POST("/reload", h.wrap(h.reload))
	rg.GET("/status", h.wrap(h.status))
}

type handler struct {
	svc    *httpapi.Service
	tenant TenantFunc
}

func (h *handler) wrap(fn func(c *gin.Context, tenant string) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		tenant := ""
		var err error
		if h.tenant != nil {
			tenant, err = h.tenant(c)
		}
		if err == nil {
			err = fn(c, tenant)
		}
		if err != nil {
			c.AbortWithStatusJSON(httpapi.Status(err), gin.H{"error": httpapi.PublicMessage(err)})
		}
	}
}

func key(c *gin.Context) string { return strings.TrimPrefix(c.Param("key"), "/") }

func (h *handler) list(c *gin.Context, tenant string) error {
	lim, _ := strconv.Atoi(c.Query("limit"))
	off, _ := strconv.Atoi(c.Query("offset"))
	msgs, err := h.svc.List(c.Request.Context(), tenant, httpapi.ListQuery{
		Locale: c.Query("locale"), Prefix: c.Query("prefix"), Q: c.Query("q"), Limit: lim, Offset: off,
	})
	if err != nil {
		return err
	}
	if msgs == nil {
		msgs = []habla.Message{}
	}
	c.JSON(http.StatusOK, gin.H{"data": msgs})
	return nil
}

func (h *handler) putMany(c *gin.Context, tenant string) error {
	var msgs []habla.Message
	if err := httpapi.DecodeJSON(c.Request.Body, &msgs); err != nil {
		return err
	}
	n, err := h.svc.PutMany(c.Request.Context(), tenant, msgs)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"saved": n})
	return nil
}

func (h *handler) locales(c *gin.Context, tenant string) error {
	l, err := h.svc.Locales(c.Request.Context(), tenant)
	if err != nil {
		return err
	}
	if l == nil {
		l = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"data": l})
	return nil
}

func (h *handler) get(c *gin.Context, tenant string) error {
	m, err := h.svc.Get(c.Request.Context(), tenant, c.Param("locale"), key(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, m)
	return nil
}

func (h *handler) put(c *gin.Context, tenant string) error {
	var b httpapi.Body
	if err := httpapi.DecodeJSON(c.Request.Body, &b); err != nil {
		return err
	}
	m, err := h.svc.Put(c.Request.Context(), tenant, c.Param("locale"), key(c), b)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, m)
	return nil
}

func (h *handler) del(c *gin.Context, tenant string) error {
	if err := h.svc.Delete(c.Request.Context(), tenant, c.Param("locale"), key(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *handler) file(c *gin.Context, tenant string) error {
	data, ct, err := h.svc.Render(c.Request.Context(), tenant, c.Param("file"))
	if err != nil {
		return err
	}
	c.Data(http.StatusOK, ct, data)
	return nil
}

func (h *handler) export(c *gin.Context, tenant string) error {
	files, err := h.svc.Export(c.Request.Context(), tenant)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"files": files})
	return nil
}

// RegisterCatalog mounts the read-only catalog on rg.
//
//	GET /:locale?prefix=
//	GET /?locale=es   or  ?lang=es
//	GET /             with X-Locale or Accept-Language
//
// The path wins when several are present. It does not register the admin
// routes. Tenant comes from tenant, never from the query string.
func RegisterCatalog(rg gin.IRouter, svc *httpapi.Service, tenant TenantFunc, opt ...httpapi.CatalogOption) {
	handle := func(c *gin.Context) {
		who := ""
		var err error
		if tenant != nil {
			who, err = tenant(c)
		}
		if err != nil {
			c.AbortWithStatusJSON(httpapi.Status(err), gin.H{"error": httpapi.PublicMessage(err)})
			return
		}
		cat, err := httpapi.RequestCatalog(svc, c.Request, who, c.Param("locale"), opt...)
		if err != nil {
			c.AbortWithStatusJSON(httpapi.Status(err), gin.H{"error": httpapi.PublicMessage(err)})
			return
		}
		c.Header("Cache-Control", "private, max-age=60")
		c.Header("CDN-Cache-Control", "no-store")
		c.Header("Vary", "Accept-Language, X-Locale")
		if cat.Version != "" {
			etag := strconv.Quote(cat.Version)
			c.Header("ETag", etag)
			if strings.Contains(c.GetHeader("If-None-Match"), etag) {
				c.Status(http.StatusNotModified)
				return
			}
		}
		if cat.Messages == nil {
			cat.Messages = map[string]any{}
		}
		c.JSON(http.StatusOK, cat)
	}
	rg.GET("/:locale", handle)
	rg.GET("/", handle)
}

func (h *handler) status(c *gin.Context, tenant string) error {
	report, err := h.svc.Status(c.Request.Context(), tenant, c.Query("base"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, report)
	return nil
}

func (h *handler) reload(c *gin.Context, tenant string) error {
	if err := h.svc.Reload(c.Request.Context(), tenant); err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"status": "reloaded"})
	return nil
}

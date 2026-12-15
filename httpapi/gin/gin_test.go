package ginapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/lfcifuentes/habla/httpapi"
	ginapi "github.com/lfcifuentes/habla/httpapi/gin"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

func TestGinRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := memstore.New()
	svc := httpapi.NewService(httpapi.Config{Store: st})
	r := gin.New()
	auth := func(c *gin.Context) {
		if c.GetHeader("X-User") == "" {
			c.AbortWithStatusJSON(401, gin.H{"error": "unauthorized"})
		}
	}
	ginapi.Register(r.Group("/api/i18n", auth), svc, func(c *gin.Context) (string, error) {
		return c.GetHeader("X-Tenant"), nil
	})
	do := func(method, path, body, tenant string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-User", "u")
		req.Header.Set("X-Tenant", tenant)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	if code, _ := do("PUT", "/api/i18n/locales/es/messages/auth.login", `{"other":"Entrar"}`, "acme"); code != 200 {
		t.Fatalf("PUT = %d", code)
	}
	if code, body := do("GET", "/api/i18n/locales/es/messages/auth.login", "", "acme"); code != 200 || !strings.Contains(body, "Entrar") {
		t.Fatalf("GET = %d %s", code, body)
	}
	if code, _ := do("GET", "/api/i18n/locales/es/messages/auth.login", "", ""); code != http.StatusNotFound {
		t.Errorf("another tenant must not see it, got %d", code)
	}
	if code, body := do("GET", "/api/i18n/messages?q=entr", "", "acme"); code != 200 || !strings.Contains(body, "auth.login") {
		t.Errorf("list = %d %s", code, body)
	}
	if code, body := do("GET", "/api/i18n/files/es.json", "", "acme"); code != 200 || !strings.Contains(body, "Entrar") {
		t.Errorf("file = %d %s", code, body)
	}
	if code, _ := do("POST", "/api/i18n/reload", "", "acme"); code != http.StatusNotImplemented {
		t.Errorf("unconfigured reload should be 501, got %d", code)
	}
	if code, _ := do("PUT", "/api/i18n/locales/xx_bad!/messages/k", `{"other":"x"}`, "acme"); code != 400 {
		t.Errorf("bad locale = %d", code)
	}
	if code, _ := do("DELETE", "/api/i18n/locales/es/messages/auth.login", "", "acme"); code != 204 {
		t.Errorf("delete = %d", code)
	}
	req := httptest.NewRequest("GET", "/api/i18n/messages", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Errorf("auth middleware must guard the group, got %d", w.Code)
	}
}

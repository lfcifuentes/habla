package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/httpapi"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

func TestCatalogOverlayAndETag(t *testing.T) {
	ctx := context.Background()
	st := memstore.New()
	_ = st.Upsert(ctx,
		habla.Message{Locale: "es", Key: "auth.login", Other: "Entrar"},
		habla.Message{Locale: "es", Key: "auth.logout", Other: "Salir"},
		habla.Message{Locale: "es", Key: "cart.items", One: "{{.Count}} ítem", Other: "{{.Count}} ítems"},
		habla.Message{Tenant: "acme", Locale: "es", Key: "auth.login", Other: "Ingresar"},
	)
	svc := httpapi.NewService(httpapi.Config{Store: st})
	h := httpapi.NewCatalogHandler(svc, func(r *http.Request) (string, error) {
		return r.Header.Get("X-Tenant"), nil
	})
	mux := http.NewServeMux()
	mux.Handle("/i18n/", http.StripPrefix("/i18n", h))
	mux.Handle("/i18n", http.StripPrefix("/i18n", h))

	req := httptest.NewRequest(http.MethodGet, "/i18n/es?prefix=auth.", nil)
	req.Header.Set("X-Tenant", "acme")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Locale   string         `json:"locale"`
		Messages map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Locale != "es" || body.Messages["auth.login"] != "Ingresar" || body.Messages["auth.logout"] != "Salir" {
		t.Fatalf("catalog %+v", body)
	}
	if _, ok := body.Messages["cart.items"]; ok {
		t.Fatal("prefix leaked cart.items")
	}
	etag := rec.Header().Get("ETag")
	if etag == "" || rec.Header().Get("Cache-Control") == "" {
		t.Fatalf("headers etag=%q cache=%q", etag, rec.Header().Get("Cache-Control"))
	}

	req = httptest.NewRequest(http.MethodGet, "/i18n/es?prefix=auth.", nil)
	req.Header.Set("X-Tenant", "acme")
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("etag status %d", rec.Code)
	}

	for _, req := range []*http.Request{
		func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "/i18n?lang=es", nil)
			return r
		}(),
		func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "/i18n", nil)
			r.Header.Set("X-Locale", "es")
			return r
		}(),
		func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "/i18n", nil)
			r.Header.Set("Accept-Language", "es-CO,es;q=0.9,en;q=0.8")
			return r
		}(),
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s %s -> %d %s", req.Method, req.URL, rec.Code, rec.Body.String())
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/i18n/es?tenant=stranger&prefix=auth.", nil)
	req.Header.Set("X-Tenant", "acme")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Ingresar") {
		t.Fatalf("tenant query was honored: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("CDN-Cache-Control") != "no-store" {
		t.Fatalf("cdn cache %q", rec.Header().Get("CDN-Cache-Control"))
	}

	locked := httpapi.NewCatalogHandler(svc, func(r *http.Request) (string, error) {
		return "", nil
	}, httpapi.CatalogPrefix("auth."), httpapi.CatalogMaxMessages(1))
	mux.Handle("/locked/", http.StripPrefix("/locked", locked))
	req = httptest.NewRequest(http.MethodGet, "/locked/es?prefix=cart.", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("cap status %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/i18n/es", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post %d", rec.Code)
	}
}

func TestCatalogExclude(t *testing.T) {
	ctx := context.Background()
	st := memstore.New()
	_ = st.Upsert(ctx,
		habla.Message{Locale: "es", Key: "login.title", Other: "Entrar"},
		habla.Message{Locale: "es", Key: "api.not_found", Other: "No encontrado"},
		habla.Message{Locale: "es", Key: "apiculture.bees", Other: "Abejas"},
	)
	svc := httpapi.NewService(httpapi.Config{Store: st})
	h := httpapi.NewCatalogHandler(svc, httpapi.NoTenant, httpapi.CatalogExclude("api."))
	mux := http.NewServeMux()
	mux.Handle("/i18n/", http.StripPrefix("/i18n", h))

	req := httptest.NewRequest(http.MethodGet, "/i18n/es", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	var body struct {
		Messages map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Messages["login.title"] != "Entrar" || body.Messages["apiculture.bees"] != "Abejas" {
		t.Fatalf("%s", rec.Body.String())
	}
	if _, ok := body.Messages["api.not_found"]; ok {
		t.Fatalf("excluded key leaked: %s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/i18n/es?prefix=api.", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	body.Messages = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != 0 {
		t.Fatalf("prefix cannot bring excluded keys back: %s", rec.Body.String())
	}
}

func TestCatalogNested(t *testing.T) {
	ctx := context.Background()
	st := memstore.New()
	_ = st.Upsert(ctx,
		habla.Message{Locale: "es", Key: "products.widget.name", Other: "Widget"},
		habla.Message{Locale: "es", Key: "products.widget.description", Other: "A small gadget"},
		habla.Message{Locale: "es", Key: "products.widget.features.0", Other: "Reports"},
		habla.Message{Locale: "es", Key: "products.widget.features.1", Other: "Exports"},
	)
	svc := httpapi.NewService(httpapi.Config{Store: st})
	h := httpapi.NewCatalogHandler(svc, httpapi.NoTenant)
	mux := http.NewServeMux()
	mux.Handle("/i18n/", http.StripPrefix("/i18n", h))

	req := httptest.NewRequest(http.MethodGet, "/i18n/es?nested=1", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	var body struct {
		Messages map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	group, _ := body.Messages["products"].(map[string]any)
	widget, _ := group["widget"].(map[string]any)
	features, _ := widget["features"].([]any)
	if widget["name"] != "Widget" || widget["description"] != "A small gadget" || len(features) != 2 || features[0] != "Reports" || features[1] != "Exports" {
		t.Fatalf("%s", rec.Body.String())
	}
}

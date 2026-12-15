package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/language"

	"github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/httpapi"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

type env struct {
	srv   *httptest.Server
	store *memstore.Store
	pool  *habla.Pool
	dir   string
}

// the tenant comes from a header that stands in for your auth middleware
func tenantFromAuth(r *http.Request) (string, error) {
	switch r.Header.Get("X-Test-User") {
	case "":
		return "", httpapi.ErrUnauthorized
	case "acme-admin":
		return "acme", nil
	default:
		return "", nil
	}
}

func setup(t *testing.T) *env {
	t.Helper()
	st := memstore.New()
	pool := habla.NewPool(habla.Options{Store: st, DefaultLanguage: language.Spanish})
	dir := t.TempDir()
	svc := httpapi.NewService(httpapi.Config{
		Store:      st,
		Reload:     pool.Reload,
		Exporter:   &habla.Exporter{Store: st, Dir: dir},
		AutoReload: true,
	})
	mux := http.NewServeMux()
	mux.Handle("/api/i18n/", http.StripPrefix("/api/i18n", httpapi.NewHandler(svc, tenantFromAuth)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &env{srv: srv, store: st, pool: pool, dir: dir}
}

func (e *env) do(t *testing.T, user, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+"/api/i18n"+path, strings.NewReader(body))
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return res.StatusCode, sb.String()
}

func TestCRUDExportReload(t *testing.T) {
	e := setup(t)
	if code, _ := e.do(t, "", "GET", "/messages", ""); code != 401 {
		t.Errorf("no auth => 401, got %d", code)
	}
	code, body := e.do(t, "admin", "PUT", "/locales/es/messages/cart.items",
		`{"description":"ítems","one":"{{.Count}} ítem","other":"{{.Count}} ítems"}`)
	if code != 200 {
		t.Fatalf("PUT = %d %s", code, body)
	}
	code, body = e.do(t, "admin", "GET", "/locales/es/messages/cart.items", "")
	if code != 200 || !strings.Contains(body, "{{.Count}} ítem") {
		t.Fatalf("GET = %d %s", code, body)
	}
	code, body = e.do(t, "admin", "GET", "/messages?locale=es&prefix=cart.&limit=10", "")
	var list struct{ Data []habla.Message }
	_ = json.Unmarshal([]byte(body), &list)
	if code != 200 || len(list.Data) != 1 {
		t.Fatalf("list = %d %s", code, body)
	}
	// the PUT with AutoReload already brought the bundle up to date
	m, _ := e.pool.For(context.Background(), "")
	if got := m.Localizer("es").MustLocalize(localizeCfg("cart.items", 1)); got != "1 ítem" {
		t.Errorf("hot reload = %q", got)
	}
	// file preview, without writing
	code, body = e.do(t, "admin", "GET", "/files/es.json", "")
	if code != 200 || !strings.Contains(body, "cart.items") {
		t.Errorf("file preview = %d %s", code, body)
	}
	// export a disco
	code, body = e.do(t, "admin", "POST", "/export", "")
	if code != 200 {
		t.Fatalf("export = %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "es.json")); err != nil {
		t.Errorf("exported file missing: %v", err)
	}
	if code, _ := e.do(t, "admin", "POST", "/reload", ""); code != 200 {
		t.Errorf("reload = %d", code)
	}
	if code, _ := e.do(t, "admin", "DELETE", "/locales/es/messages/cart.items", ""); code != 204 {
		t.Errorf("delete = %d", code)
	}
	if code, _ := e.do(t, "admin", "GET", "/locales/es/messages/cart.items", ""); code != 404 {
		t.Errorf("after delete GET = %d", code)
	}
}

func TestValidationErrors(t *testing.T) {
	e := setup(t)
	cases := []struct{ name, method, path, body string }{
		{"bad locale", "PUT", "/locales/not_a_locale!/messages/k", `{"other":"x"}`},
		{"missing other", "PUT", "/locales/es/messages/k", `{"one":"x"}`},
		{"unknown field", "PUT", "/locales/es/messages/k", `{"other":"x","tenant":"acme"}`},
		{"broken template", "PUT", "/locales/es/messages/k", `{"other":"{{.Name"}`},
		{"bad json", "PUT", "/locales/es/messages/k", "{"},
		{"empty bulk", "PUT", "/messages", "[]"},
	}
	for _, c := range cases {
		if code, body := e.do(t, "admin", c.method, c.path, c.body); code != 400 {
			t.Errorf("%s: got %d %s", c.name, code, body)
		}
	}
	if code, _ := e.do(t, "admin", "GET", "/files/es.xml", ""); code != 400 {
		t.Errorf("unsupported format should be 400, got %d", code)
	}
}

func TestTenantComesFromAuthNeverFromTheBody(t *testing.T) {
	e := setup(t)
	// An acme admin tries to write the global tenant and another tenant from the batch.
	body := `[{"tenant":"","locale":"es","key":"k","other":"pwned global"},{"tenant":"rival","locale":"es","key":"k","other":"pwned rival"}]`
	if code, resp := e.do(t, "acme-admin", "PUT", "/messages", body); code != 200 {
		t.Fatalf("bulk = %d %s", code, resp)
	}
	all, _ := e.store.List(context.Background(), habla.Filter{Tenant: "acme"})
	if len(all) != 1 {
		t.Errorf("both messages must land in acme (last wins), got %d", len(all))
	}
	for _, tn := range []string{"", "rival"} {
		if l, _ := e.store.List(context.Background(), habla.Filter{Tenant: tn}); len(l) != 0 {
			t.Errorf("tenant %q must be untouched", tn)
		}
	}
	// and a global admin does not see acme's messages
	if _, b := e.do(t, "admin", "GET", "/messages", ""); strings.Contains(b, "pwned") {
		t.Errorf("tenant leak: %s", b)
	}
}

func TestInternalErrorsAreNotLeaked(t *testing.T) {
	if got := httpapi.PublicMessage(os.ErrPermission); got != "internal error" {
		t.Errorf("got %q", got)
	}
}

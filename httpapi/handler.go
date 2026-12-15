package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/lfcifuentes/habla"
)

// TenantFunc resolves the request's tenant (from your auth). On error the
// response is 401 (with ErrUnauthorized) or the status that corresponds
// to that error.
type TenantFunc func(r *http.Request) (string, error)

// NoTenant is the TenantFunc for apps without multi-tenancy.
func NoTenant(*http.Request) (string, error) { return "", nil }

// NewHandler mounts the API on net/http (Go 1.22+ patterns). Mount it with
// a prefix: mux.Handle("/api/i18n/", http.StripPrefix("/api/i18n", h)).
//
//	GET    /messages?locale=&prefix=&q=&limit=&offset=
//	PUT    /messages                        (batch: [{"locale","key","other",...}])
//	GET    /locales
//	GET    /locales/{locale}/messages/{key...}
//	PUT    /locales/{locale}/messages/{key...}
//	DELETE /locales/{locale}/messages/{key...}
//	GET    /files/{locale}.{ext}            (file contents, without writing)
//	POST   /export                          (DB -> files)
//	POST   /reload                          (reload the in-memory bundle)
//	GET    /status?base=                    (missing keys and template variables)
func NewHandler(svc *Service, tenant TenantFunc) http.Handler {
	if tenant == nil {
		tenant = NoTenant
	}
	h := &handler{svc: svc, tenant: tenant}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /messages", h.wrap(h.list))
	mux.HandleFunc("PUT /messages", h.wrap(h.putMany))
	mux.HandleFunc("GET /locales", h.wrap(h.locales))
	mux.HandleFunc("GET /locales/{locale}/messages/{key...}", h.wrap(h.get))
	mux.HandleFunc("PUT /locales/{locale}/messages/{key...}", h.wrap(h.put))
	mux.HandleFunc("DELETE /locales/{locale}/messages/{key...}", h.wrap(h.del))
	mux.HandleFunc("GET /files/{file}", h.wrap(h.file))
	mux.HandleFunc("POST /export", h.wrap(h.export))
	mux.HandleFunc("POST /reload", h.wrap(h.reload))
	mux.HandleFunc("GET /status", h.wrap(h.status))
	return mux
}

type handler struct {
	svc    *Service
	tenant TenantFunc
}

type reqFunc func(w http.ResponseWriter, r *http.Request, tenant string) (status int, body any, err error)

func (h *handler) wrap(fn reqFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenant, err := h.tenant(r)
		var status int
		var body any
		if err == nil {
			status, body, err = fn(w, r, tenant)
		}
		if err != nil {
			writeJSON(w, Status(err), map[string]string{"error": PublicMessage(err)})
			return
		}
		if body == nil {
			w.WriteHeader(status)
			return
		}
		if raw, ok := body.(rawBody); ok {
			w.Header().Set("Content-Type", raw.contentType)
			w.WriteHeader(status)
			_, _ = w.Write(raw.data)
			return
		}
		writeJSON(w, status, body)
	}
}

type rawBody struct {
	data        []byte
	contentType string
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (h *handler) list(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	q := r.URL.Query()
	lim, _ := strconv.Atoi(q.Get("limit"))
	off, _ := strconv.Atoi(q.Get("offset"))
	msgs, err := h.svc.List(r.Context(), tenant, ListQuery{
		Locale: q.Get("locale"), Prefix: q.Get("prefix"), Q: q.Get("q"), Limit: lim, Offset: off,
	})
	if err != nil {
		return 0, nil, err
	}
	if msgs == nil {
		msgs = []habla.Message{}
	}
	return http.StatusOK, map[string]any{"data": msgs}, nil
}

func (h *handler) putMany(w http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	var msgs []habla.Message
	if err := DecodeJSON(r.Body, &msgs); err != nil {
		return 0, nil, err
	}
	n, err := h.svc.PutMany(r.Context(), tenant, msgs)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, map[string]int{"saved": n}, nil
}

func (h *handler) locales(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	l, err := h.svc.Locales(r.Context(), tenant)
	if err != nil {
		return 0, nil, err
	}
	if l == nil {
		l = []string{}
	}
	return http.StatusOK, map[string]any{"data": l}, nil
}

func (h *handler) get(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	m, err := h.svc.Get(r.Context(), tenant, r.PathValue("locale"), r.PathValue("key"))
	return http.StatusOK, m, err
}

func (h *handler) put(w http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	var b Body
	if err := DecodeJSON(r.Body, &b); err != nil {
		return 0, nil, err
	}
	m, err := h.svc.Put(r.Context(), tenant, r.PathValue("locale"), r.PathValue("key"), b)
	return http.StatusOK, m, err
}

func (h *handler) del(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	err := h.svc.Delete(r.Context(), tenant, r.PathValue("locale"), r.PathValue("key"))
	return http.StatusNoContent, nil, err
}

func (h *handler) file(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	data, ct, err := h.svc.Render(r.Context(), tenant, r.PathValue("file"))
	return http.StatusOK, rawBody{data, ct}, err
}

func (h *handler) export(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	files, err := h.svc.Export(r.Context(), tenant)
	return http.StatusOK, map[string]any{"files": files}, err
}

func (h *handler) status(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	report, err := h.svc.Status(r.Context(), tenant, r.URL.Query().Get("base"))
	return http.StatusOK, report, err
}

func (h *handler) reload(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	err := h.svc.Reload(r.Context(), tenant)
	return http.StatusOK, map[string]string{"status": "reloaded"}, err
}

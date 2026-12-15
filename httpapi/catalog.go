package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/lfcifuentes/habla"
	"golang.org/x/text/language"
)

// LocaleFromRequest reads the locale from the first place that has one:
// the path segment (pathLocale, usually the {locale} route), then the query
// (locale, then lang), then the X-Locale header, then the first tag of
// Accept-Language. An empty result means the request did not say.
func LocaleFromRequest(r *http.Request, pathLocale string) string {
	if v := strings.Trim(pathLocale, "/"); v != "" {
		return v
	}
	if v := strings.Trim(r.PathValue("locale"), "/"); v != "" {
		return v
	}
	if p := strings.Trim(r.URL.Path, "/"); p != "" && !strings.Contains(p, "/") {
		return p
	}
	q := r.URL.Query()
	if v := q.Get("locale"); v != "" {
		return v
	}
	if v := q.Get("lang"); v != "" {
		return v
	}
	if v := r.Header.Get("X-Locale"); v != "" {
		return v
	}
	tags, _, err := language.ParseAcceptLanguage(r.Header.Get("Accept-Language"))
	if err != nil || len(tags) == 0 {
		return ""
	}
	return tags[0].String()
}

// Catalog is the read-only view of one locale: global messages, with the
// caller's tenant overrides on top. Description and hash stay out; those are
// for translators, not for the client.
type Catalog struct {
	Locale   string         `json:"locale"`
	Messages map[string]any `json:"messages"`
	Version  string         `json:"-"`
}

// CatalogOption configures the public catalog handler.
type CatalogOption func(*catalogOpts)

type catalogOpts struct {
	prefix     string
	lockPrefix bool
	exclude    []string
	max        int
	nested     bool
}

// CatalogPrefix fixes the key prefix on the server. The client's ?prefix=
// is ignored, so a public route cannot be widened to the whole catalog.
func CatalogPrefix(prefix string) CatalogOption {
	return func(o *catalogOpts) {
		o.prefix = prefix
		o.lockPrefix = true
	}
}

// CatalogExclude drops keys that start with any of these prefixes. The
// client's query cannot turn the exclusion off. "api." matches api.not_found
// and not apiculture. The cap counts only the messages that remain.
func CatalogExclude(prefixes ...string) CatalogOption {
	return func(o *catalogOpts) {
		for _, p := range prefixes {
			if p != "" {
				o.exclude = append(o.exclude, p)
			}
		}
	}
}

// CatalogMaxMessages caps how many messages a public response may contain.
// The handler default is 2000. A negative value removes the cap.
func CatalogMaxMessages(n int) CatalogOption {
	return func(o *catalogOpts) { o.max = n }
}

// CatalogNested makes the public catalog rebuild dotted keys into nested objects
// (products.widget.name becomes products → widget → name).
// The client's ?nested=1 does the same for one request. ?nested= does not
// override this option back to a flat map.
func CatalogNested() CatalogOption {
	return func(o *catalogOpts) { o.nested = true }
}

func (o catalogOpts) limit() int {
	if o.max == 0 {
		return 2000
	}
	if o.max < 0 {
		return 0
	}
	return o.max
}

// Catalog builds that view. locale is required. prefix limits keys
// (KeyPrefix: "auth." matches auth.login and not authentication).
// The tenant argument is the caller's identity. It is never read from the
// query string. An empty tenant returns only the global catalog.
// max caps the merged result; 0 means no cap. The public handlers pass their own cap.
func (s *Service) Catalog(ctx context.Context, tenant, locale, prefix string) (Catalog, error) {
	return s.catalog(ctx, tenant, locale, prefix, nil, 0)
}

func (s *Service) catalog(ctx context.Context, tenant, locale, prefix string, exclude []string, max int) (Catalog, error) {
	if strings.TrimSpace(locale) == "" {
		return Catalog{}, fmt.Errorf("%w: locale is required", habla.ErrInvalid)
	}
	loc, err := habla.CanonicalLocale(locale)
	if err != nil {
		return Catalog{}, err
	}
	if err := habla.ValidateTenant(tenant); err != nil {
		return Catalog{}, err
	}
	scopes := []string{""}
	if tenant != "" {
		scopes = append(scopes, tenant)
	}
	listLimit := 0
	if max > 0 && len(exclude) == 0 {
		listLimit = max + 1
	}
	merged := map[string]habla.Message{}
	for _, scope := range scopes {
		msgs, err := s.cfg.Store.List(ctx, habla.Filter{
			Tenant: scope, Locale: loc, KeyPrefix: prefix, Limit: listLimit,
		})
		if err != nil {
			return Catalog{}, err
		}
		for _, m := range msgs {
			if excludedKey(m.Key, exclude) {
				continue
			}
			merged[m.Key] = m
		}
		if max > 0 && len(merged) > max {
			return Catalog{}, fmt.Errorf("%w: catalog exceeds %d messages", habla.ErrInvalid, max)
		}
	}
	out := make(map[string]any, len(merged))
	for k, m := range merged {
		out[k] = publicValue(m)
	}
	return Catalog{Locale: loc, Messages: out, Version: catalogVersion(ctx, s.cfg.Store, tenant)}, nil
}

// RequestCatalog is the public handler's read: tenant is the caller's identity,
// pathLocale is the route segment. A ?tenant= parameter is ignored. Options
// are the same ones passed to NewCatalogHandler.
func RequestCatalog(svc *Service, r *http.Request, tenant, pathLocale string, opt ...CatalogOption) (Catalog, error) {
	var opts catalogOpts
	for _, o := range opt {
		o(&opts)
	}
	return catalogFromRequest(svc, r, tenant, LocaleFromRequest(r, pathLocale), opts)
}

func catalogFromRequest(svc *Service, r *http.Request, tenant, locale string, opt catalogOpts) (Catalog, error) {
	prefix := r.URL.Query().Get("prefix")
	if opt.lockPrefix {
		prefix = opt.prefix
	}
	if len(prefix) > 255 {
		return Catalog{}, fmt.Errorf("%w: prefix is too long", habla.ErrInvalid)
	}
	cat, err := svc.catalog(r.Context(), tenant, locale, prefix, opt.exclude, opt.limit())
	if err != nil {
		return cat, err
	}
	if opt.nested || nestedQuery(r) {
		cat.Messages, err = nestMessages(cat.Messages)
		if err != nil {
			return Catalog{}, err
		}
		if cat.Version != "" {
			cat.Version += "|nested"
		}
	}
	return cat, nil
}

func excludedKey(key string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

func nestedQuery(r *http.Request) bool {
	switch r.URL.Query().Get("nested") {
	case "1", "true":
		return true
	default:
		return false
	}
}

// nestMessages rebuilds a flat dotted catalog into the tree the locale file had.
// A key that is both a message and a parent of another key is rejected.
func nestMessages(flat map[string]any) (map[string]any, error) {
	root := map[string]any{}
	keys := make([]string, 0, len(flat))
	for k := range flat {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		parts := strings.Split(key, ".")
		for _, p := range parts {
			if p == "" {
				return nil, fmt.Errorf("%w: empty path segment in %q", habla.ErrInvalid, key)
			}
		}
		if err := nestInsert(root, parts, flat[key], key); err != nil {
			return nil, err
		}
	}
	collapseLists(root)
	return root, nil
}

// collapseLists turns a group whose keys are exactly 0..n-1 back into a JSON
// array. Import stores a list of strings as those indexed keys.
func collapseLists(node map[string]any) {
	for k, v := range node {
		child, ok := v.(map[string]any)
		if !ok {
			continue
		}
		collapseLists(child)
		if list, ok := asList(child); ok {
			node[k] = list
		}
	}
}

func asList(m map[string]any) ([]any, bool) {
	if len(m) == 0 {
		return nil, false
	}
	out := make([]any, len(m))
	for k, v := range m {
		n, err := strconv.Atoi(k)
		if err != nil || n < 0 || strconv.Itoa(n) != k || n >= len(m) {
			return nil, false
		}
		out[n] = v
	}
	return out, true
}

func nestInsert(node map[string]any, parts []string, val any, full string) error {
	head := parts[0]
	if len(parts) == 1 {
		if _, exists := node[head]; exists {
			return fmt.Errorf("%w: %q is both a message and a group", habla.ErrInvalid, full)
		}
		node[head] = val
		return nil
	}
	next, exists := node[head]
	if !exists {
		child := map[string]any{}
		node[head] = child
		return nestInsert(child, parts[1:], val, full)
	}
	child, ok := next.(map[string]any)
	if !ok {
		return fmt.Errorf("%w: %q is both a message and a group", habla.ErrInvalid, full)
	}
	return nestInsert(child, parts[1:], val, full)
}

func setCatalogCache(h http.Header) {
	h.Set("Cache-Control", "private, max-age=60")
	h.Set("CDN-Cache-Control", "no-store")
	h.Set("Vary", "Accept-Language, X-Locale")
}

func publicValue(m habla.Message) any {
	forms := map[string]string{}
	add := func(name, text string) {
		if text != "" {
			forms[name] = text
		}
	}
	add("zero", m.Zero)
	add("one", m.One)
	add("two", m.Two)
	add("few", m.Few)
	add("many", m.Many)
	add("other", m.Other)
	if len(forms) == 1 && forms["other"] != "" {
		return forms["other"]
	}
	return forms
}

func catalogVersion(ctx context.Context, store habla.Store, tenant string) string {
	v, ok := store.(habla.Versioner)
	if !ok {
		return ""
	}
	global, err := v.Version(ctx, "")
	if err != nil {
		return ""
	}
	if tenant == "" {
		return global
	}
	own, err := v.Version(ctx, tenant)
	if err != nil {
		return ""
	}
	return global + "|" + own
}

// NewCatalogHandler mounts a read-only catalog. It does not register the
// admin routes.
//
//	GET /{locale}?prefix=
//	GET /?locale=es   or  ?lang=es
//	GET /             with X-Locale or Accept-Language
//
// The path wins when several are present. Mount it in public:
// mux.Handle("/i18n/", http.StripPrefix("/i18n", h)).
// Tenant still comes from tenantFn (your middleware), never from the request
// parameters. A ?tenant= query is ignored. By default the response is capped
// at 2000 messages; CatalogPrefix locks the prefix so the client cannot widen it.
// Responses carry ETag when the store implements Versioner,
// Cache-Control: private, and CDN-Cache-Control: no-store.
func NewCatalogHandler(svc *Service, tenant TenantFunc, opt ...CatalogOption) http.Handler {
	if tenant == nil {
		tenant = NoTenant
	}
	var opts catalogOpts
	for _, o := range opt {
		o(&opts)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		who, err := tenant(r)
		if err != nil {
			writeJSON(w, Status(err), map[string]string{"error": PublicMessage(err)})
			return
		}
		locale := LocaleFromRequest(r, r.PathValue("locale"))
		cat, err := catalogFromRequest(svc, r, who, locale, opts)
		if err != nil {
			writeJSON(w, Status(err), map[string]string{"error": PublicMessage(err)})
			return
		}
		setCatalogCache(w.Header())
		if cat.Version != "" {
			etag := strconv.Quote(cat.Version)
			w.Header().Set("ETag", etag)
			if strings.Contains(r.Header.Get("If-None-Match"), etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		if cat.Messages == nil {
			cat.Messages = map[string]any{}
		}
		writeJSON(w, http.StatusOK, cat)
	})
}

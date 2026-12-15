// Package httpapi exposes translation administration over HTTP.
//
// Service holds the logic with no framework dependency (it is the application
// layer); NewHandler mounts it on net/http and httpapi/gin mounts it on Gin.
// This package does NOT authenticate: put your middleware in front and return
// the tenant from TenantFunc based on the already authenticated identity, never
// from a parameter the client can forge.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	texttemplate "text/template"

	"github.com/lfcifuentes/habla"
)

var (
	// ErrUnauthorized: return it from TenantFunc to respond 401.
	ErrUnauthorized = errors.New("httpapi: unauthorized")
	// ErrUnavailable: the operation is not configured (501).
	ErrUnavailable = errors.New("httpapi: operation not configured")
)

// Status maps an error to an HTTP status code.
func Status(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, habla.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, habla.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(err, ErrUnavailable):
		return http.StatusNotImplemented
	default:
		return http.StatusInternalServerError
	}
}

// PublicMessage is the text returned to the client: validation errors are
// shown; internal ones (SQL, disk) are not.
func PublicMessage(err error) string {
	if Status(err) == http.StatusInternalServerError {
		return "internal error"
	}
	return err.Error()
}

// Config configures the Service.
type Config struct {
	Store habla.Store
	// Reload reloads the tenant's bundle (for example pool.Reload). Optional.
	Reload func(ctx context.Context, tenant string) error
	// Exporter writes the files. Optional.
	Exporter *habla.Exporter
	// AutoReload reloads after every Put/Delete; AutoExport also exports.
	AutoReload bool
	AutoExport bool
	// Codecs for GET /files/{locale}.{ext}; JSON only by default.
	Codecs []habla.Codec
	// TemplateFuncs are the functions you pass in LocalizeConfig.Funcs, so
	// template validation does not reject {{ myFunc . }}.
	TemplateFuncs texttemplate.FuncMap
	// SkipTemplateCheck disables template validation on save.
	SkipTemplateCheck bool
	// MaxBulk limita PutMany (por defecto 1000).
	MaxBulk int
}

// Service is the API's operations.
type Service struct{ cfg Config }

// NewService creates the Service.
func NewService(cfg Config) *Service {
	if cfg.MaxBulk <= 0 {
		cfg.MaxBulk = 1000
	}
	if len(cfg.Codecs) == 0 {
		cfg.Codecs = []habla.Codec{habla.JSON}
	}
	return &Service{cfg: cfg}
}

// Body is the body of PUT /locales/{locale}/messages/{key}.
type Body struct {
	Description string `json:"description"`
	Hash        string `json:"hash"`
	Zero        string `json:"zero"`
	One         string `json:"one"`
	Two         string `json:"two"`
	Few         string `json:"few"`
	Many        string `json:"many"`
	Other       string `json:"other"`
}

// ListQuery is the filters for GET /messages.
type ListQuery struct {
	Locale, Prefix, Q string
	Limit, Offset     int
}

func (s *Service) check(m habla.Message) error {
	if s.cfg.SkipTemplateCheck {
		return nil
	}
	return m.CheckTemplates(s.cfg.TemplateFuncs)
}

func (s *Service) List(ctx context.Context, tenant string, q ListQuery) ([]habla.Message, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	return s.cfg.Store.List(ctx, habla.Filter{
		Tenant: tenant, Locale: q.Locale, KeyPrefix: q.Prefix, Search: q.Q, Limit: q.Limit, Offset: q.Offset,
	})
}

func (s *Service) Get(ctx context.Context, tenant, locale, key string) (habla.Message, error) {
	return s.cfg.Store.Get(ctx, habla.Ref{Tenant: tenant, Locale: locale, Key: key})
}

func (s *Service) Put(ctx context.Context, tenant, locale, key string, b Body) (habla.Message, error) {
	m := habla.Message{
		Tenant: tenant, Locale: locale, Key: key, Description: b.Description, Hash: b.Hash,
		Zero: b.Zero, One: b.One, Two: b.Two, Few: b.Few, Many: b.Many, Other: b.Other,
	}
	if err := m.Normalize(); err != nil {
		return m, err
	}
	if err := s.check(m); err != nil {
		return m, err
	}
	if err := s.cfg.Store.Upsert(ctx, m); err != nil {
		return m, err
	}
	if err := s.after(ctx, tenant); err != nil {
		return m, err
	}
	return s.cfg.Store.Get(ctx, m.Ref())
}

// PutMany saves up to MaxBulk messages at once. Each message's tenant is
// FORCED to the caller's: whatever the client puts in "tenant" is ignored.
func (s *Service) PutMany(ctx context.Context, tenant string, msgs []habla.Message) (int, error) {
	if len(msgs) == 0 {
		return 0, fmt.Errorf("%w: empty list", habla.ErrInvalid)
	}
	if len(msgs) > s.cfg.MaxBulk {
		return 0, fmt.Errorf("%w: at most %d messages per request", habla.ErrInvalid, s.cfg.MaxBulk)
	}
	for i := range msgs {
		msgs[i].Tenant = tenant
		if err := msgs[i].Normalize(); err != nil {
			return 0, err
		}
		if err := s.check(msgs[i]); err != nil {
			return 0, err
		}
	}
	if err := s.cfg.Store.Upsert(ctx, msgs...); err != nil {
		return 0, err
	}
	return len(msgs), s.after(ctx, tenant)
}

func (s *Service) Delete(ctx context.Context, tenant, locale, key string) error {
	if err := s.cfg.Store.Delete(ctx, habla.Ref{Tenant: tenant, Locale: locale, Key: key}); err != nil {
		return err
	}
	return s.after(ctx, tenant)
}

func (s *Service) Locales(ctx context.Context, tenant string) ([]string, error) {
	return s.cfg.Store.Locales(ctx, tenant)
}

// Status compares the tenant's locales with a base locale.
func (s *Service) Status(ctx context.Context, tenant, base string) (habla.Report, error) {
	return habla.Status(ctx, s.cfg.Store, tenant, base)
}

// Reload reloads the tenant's in-memory bundle.
func (s *Service) Reload(ctx context.Context, tenant string) error {
	if s.cfg.Reload == nil {
		return ErrUnavailable
	}
	return s.cfg.Reload(ctx, tenant)
}

// Export writes the tenant's files to disk.
func (s *Service) Export(ctx context.Context, tenant string) ([]habla.ExportedFile, error) {
	if s.cfg.Exporter == nil {
		return nil, ErrUnavailable
	}
	return s.cfg.Exporter.Export(ctx, tenant)
}

// Render returns a locale file's contents without writing it:
// file is "es-CO.json" (or .yaml/.toml if you configured that codec).
func (s *Service) Render(ctx context.Context, tenant, file string) (data []byte, contentType string, err error) {
	dot := strings.LastIndex(file, ".")
	if dot <= 0 {
		return nil, "", fmt.Errorf("%w: expected <locale>.<ext>", habla.ErrInvalid)
	}
	locale, ext := file[:dot], file[dot+1:]
	var codec habla.Codec
	for _, c := range s.cfg.Codecs {
		if c.Extension() == ext {
			codec = c
		}
	}
	if codec == nil {
		return nil, "", fmt.Errorf("%w: unsupported format %q", habla.ErrInvalid, ext)
	}
	msgs, err := s.cfg.Store.List(ctx, habla.Filter{Tenant: tenant, Locale: locale})
	if err != nil {
		return nil, "", err
	}
	if len(msgs) == 0 {
		return nil, "", habla.ErrNotFound
	}
	data, err = habla.Render(msgs, codec)
	ct := "text/plain; charset=utf-8"
	if ext == "json" {
		ct = "application/json; charset=utf-8"
	}
	return data, ct, err
}

func (s *Service) after(ctx context.Context, tenant string) error {
	if s.cfg.AutoExport && s.cfg.Exporter != nil {
		if _, err := s.cfg.Exporter.Export(ctx, tenant); err != nil {
			return err
		}
	}
	if s.cfg.AutoReload && s.cfg.Reload != nil {
		return s.cfg.Reload(ctx, tenant)
	}
	return nil
}

// DecodeJSON reads at most 1 MiB and rejects unknown fields.
func DecodeJSON(r io.Reader, v any) error {
	dec := json.NewDecoder(io.LimitReader(r, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%w: bad JSON body: %v", habla.ErrInvalid, err)
	}
	return nil
}

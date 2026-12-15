// Package i18nadapter implements domain.Translator with habla.
package i18nadapter

import (
	"context"
	"log/slog"

	"github.com/nicksnyder/go-i18n/v2/i18n"

	"github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/examples/hexagonal/internal/domain"
)

type Translator struct {
	pool *habla.Pool
	log  *slog.Logger
}

var _ domain.Translator = (*Translator)(nil)

func New(pool *habla.Pool, log *slog.Logger) *Translator {
	return &Translator{pool: pool, log: log}
}

func (t *Translator) localize(ctx context.Context, lang, key string, count *int, data map[string]any) string {
	m, err := t.pool.For(ctx, domain.TenantFrom(ctx))
	if err != nil {
		t.log.Error("i18n manager", "err", err)
		return key
	}
	lc := &i18n.LocalizeConfig{MessageID: key, TemplateData: data}
	if count != nil {
		lc.PluralCount = *count
		if data == nil {
			lc.TemplateData = map[string]any{"Count": *count}
		}
	}
	out, err := m.Localize([]string{lang}, lc)
	if err != nil {
		// MessageNotFoundErr is expected while translations are missing: return the key.
		t.log.Warn("missing translation", "lang", lang, "key", key, "err", err)
		if out == "" {
			return key
		}
	}
	return out
}

func (t *Translator) T(ctx context.Context, lang, key string, data map[string]any) string {
	return t.localize(ctx, lang, key, nil, data)
}

func (t *Translator) Plural(ctx context.Context, lang, key string, count int, data map[string]any) string {
	return t.localize(ctx, lang, key, &count, data)
}

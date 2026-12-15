// Package app holds use cases. It only knows the domain.Translator port.
package app

import (
	"context"

	"github.com/lfcifuentes/habla/examples/hexagonal/internal/domain"
)

type Welcome struct{ tr domain.Translator }

func NewWelcome(tr domain.Translator) *Welcome { return &Welcome{tr: tr} }

// Message builds the greeting and the unread notice in the user's language.
func (u *Welcome) Message(ctx context.Context, lang, name string, unread int) string {
	hi := u.tr.T(ctx, lang, "welcome.title", map[string]any{"Name": name})
	pending := u.tr.Plural(ctx, lang, "inbox.unread", unread, nil)
	return hi + " " + pending
}

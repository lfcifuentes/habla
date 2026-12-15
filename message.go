package habla

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	texttemplate "text/template"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

var (
	// ErrNotFound is returned by Get and Delete when the translation does not exist.
	ErrNotFound = errors.New("habla: message not found")
	// ErrInvalid wraps any input validation error.
	ErrInvalid = errors.New("habla: invalid input")
)

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Ref identifies a translation: (tenant, locale, key).
// Tenant "" is the global space (the only one when you do not use multi-tenancy).
type Ref struct {
	Tenant string `json:"tenant,omitempty"`
	Locale string `json:"locale"`
	Key    string `json:"key"`
}

// Message is a persistable translation. It is the "with tenant and locale"
// equivalent of go-i18n's *i18n.Message: the same CLDR plural forms.
type Message struct {
	Tenant      string    `json:"tenant,omitempty"`
	Locale      string    `json:"locale"`
	Key         string    `json:"key"`
	Description string    `json:"description,omitempty"`
	Hash        string    `json:"hash,omitempty"`
	Zero        string    `json:"zero,omitempty"`
	One         string    `json:"one,omitempty"`
	Two         string    `json:"two,omitempty"`
	Few         string    `json:"few,omitempty"`
	Many        string    `json:"many,omitempty"`
	Other       string    `json:"other"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Ref returns the message's composite key.
func (m Message) Ref() Ref { return Ref{m.Tenant, m.Locale, m.Key} }

// I18n converts the message to the go-i18n type (the ID is the Key).
func (m Message) I18n() *i18n.Message {
	return &i18n.Message{
		ID: m.Key, Description: m.Description, Hash: m.Hash,
		Zero: m.Zero, One: m.One, Two: m.Two, Few: m.Few, Many: m.Many, Other: m.Other,
	}
}

// FromI18n converts an *i18n.Message (for example, one read from a file).
func FromI18n(tenant, locale string, im *i18n.Message) Message {
	return Message{
		Tenant: tenant, Locale: locale, Key: im.ID,
		Description: im.Description, Hash: im.Hash,
		Zero: im.Zero, One: im.One, Two: im.Two, Few: im.Few, Many: im.Many, Other: im.Other,
	}
}

type form struct{ name, text string }

func (m Message) forms() []form {
	return []form{{"zero", m.Zero}, {"one", m.One}, {"two", m.Two}, {"few", m.Few}, {"many", m.Many}, {"other", m.Other}}
}

var (
	tenantRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	maxKeyBytes  = 255
	maxLocaleLen = 35
)

// ValidateTenant accepts "" (global) or a slug safe to use as a directory
// name: letters, digits, "_" and "-", at most 64. It never contains "/" or "..".
func ValidateTenant(t string) error {
	if t == "" || tenantRe.MatchString(t) {
		return nil
	}
	return invalidf("tenant %q must match %s", t, tenantRe)
}

// CanonicalLocale validates a BCP 47 tag and returns it in canonical form
// ("es_co" -> "es-CO").
func CanonicalLocale(s string) (string, error) {
	if s == "" || len(s) > maxLocaleLen {
		return "", invalidf("invalid locale %q", s)
	}
	tag, err := language.Parse(strings.ReplaceAll(s, "_", "-"))
	if err != nil || tag == language.Und {
		return "", invalidf("invalid locale %q", s)
	}
	return tag.String(), nil
}

// ValidateKey requires 1..255 UTF-8 bytes with no control characters and no
// leading or trailing spaces.
func ValidateKey(k string) error {
	if k == "" || len(k) > maxKeyBytes || !utf8.ValidString(k) || strings.TrimSpace(k) != k {
		return invalidf("invalid key %q", k)
	}
	for _, r := range k {
		if unicode.IsControl(r) {
			return invalidf("key contains control characters")
		}
	}
	return nil
}

// Normalize validates and canonicalizes the reference.
func (r Ref) Normalize() (Ref, error) {
	if err := ValidateTenant(r.Tenant); err != nil {
		return r, err
	}
	loc, err := CanonicalLocale(r.Locale)
	if err != nil {
		return r, err
	}
	if err := ValidateKey(r.Key); err != nil {
		return r, err
	}
	r.Locale = loc
	return r, nil
}

// Normalize validates and canonicalizes the message. It requires the "other"
// form, which go-i18n uses as the fallback for any quantity.
func (m *Message) Normalize() error {
	ref, err := m.Ref().Normalize()
	if err != nil {
		return err
	}
	m.Tenant, m.Locale, m.Key = ref.Tenant, ref.Locale, ref.Key
	if m.Other == "" {
		return invalidf("message %q: the \"other\" form is required", m.Key)
	}
	if len(m.Hash) > 64 {
		return invalidf("hash too long")
	}
	return nil
}

// CheckTemplates checks that every form is a valid text/template.
// funcs are the ones you will pass in i18n.LocalizeConfig.Funcs (may be nil).
func (m Message) CheckTemplates(funcs texttemplate.FuncMap) error {
	for _, f := range m.forms() {
		if f.text == "" {
			continue
		}
		if _, err := texttemplate.New(m.Key).Funcs(funcs).Parse(f.text); err != nil {
			return invalidf("message %q, form %q: %v", m.Key, f.name, err)
		}
	}
	return nil
}

// Prepare normalizes every message and drops duplicates (the last one wins).
// Stores call it from Upsert so nothing invalid reaches the database.
func Prepare(msgs []Message) ([]Message, error) {
	out := make([]Message, 0, len(msgs))
	idx := make(map[Ref]int, len(msgs))
	for _, m := range msgs {
		if err := m.Normalize(); err != nil {
			return nil, err
		}
		if i, ok := idx[m.Ref()]; ok {
			out[i] = m
			continue
		}
		idx[m.Ref()] = len(out)
		out = append(out, m)
	}
	return out, nil
}

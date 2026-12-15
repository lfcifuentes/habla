package habla

import (
	"context"
	"sort"
	"strings"
)

// Filter narrows List. Tenant is always compared exactly ("" = global).
type Filter struct {
	Tenant    string
	Locale    string // "" = every locale
	KeyPrefix string // exact prefix (case-sensitive)
	Search    string // substring of key or other, ASCII case-insensitive
	Limit     int    // 0 = no limit
	Offset    int
}

// Normalize validates the filter and canonicalizes the locale.
func (f Filter) Normalize() (Filter, error) {
	if err := ValidateTenant(f.Tenant); err != nil {
		return f, err
	}
	if f.Locale != "" {
		loc, err := CanonicalLocale(f.Locale)
		if err != nil {
			return f, err
		}
		f.Locale = loc
	}
	if f.Limit < 0 || f.Offset < 0 {
		return f, invalidf("limit and offset must be >= 0")
	}
	return f, nil
}

// Match reports whether m satisfies the filter (Limit and Offset are ignored).
func (f Filter) Match(m Message) bool {
	if m.Tenant != f.Tenant || (f.Locale != "" && m.Locale != f.Locale) {
		return false
	}
	if f.KeyPrefix != "" && !strings.HasPrefix(m.Key, f.KeyPrefix) {
		return false
	}
	if f.Search != "" {
		q := strings.ToLower(f.Search)
		if !strings.Contains(strings.ToLower(m.Key), q) && !strings.Contains(strings.ToLower(m.Other), q) {
			return false
		}
	}
	return true
}

// Store is the persistence port. Adapters live in subpackages
// (store/gorm, store/sql, store/file, store/memory).
//
// Contract (checked by store/storetest):
//   - Upsert is atomic for the whole batch and validates with Prepare.
//   - List orders by (tenant, locale, key).
//   - Get and Delete return ErrNotFound when the key does not exist.
//   - Every input is canonicalized the same way (locale "es_co" == "es-CO").
type Store interface {
	List(ctx context.Context, f Filter) ([]Message, error)
	Get(ctx context.Context, ref Ref) (Message, error)
	Upsert(ctx context.Context, msgs ...Message) error
	Delete(ctx context.Context, ref Ref) error
	Locales(ctx context.Context, tenant string) ([]string, error)
	Tenants(ctx context.Context) ([]string, error)
}

// Versioner is optional: it returns a string that changes when a tenant's
// messages change. Manager.Watch uses it to avoid reloading for nothing.
type Versioner interface {
	Version(ctx context.Context, tenant string) (string, error)
}

// SortMessages orders by (tenant, locale, key).
func SortMessages(msgs []Message) {
	sort.Slice(msgs, func(i, j int) bool {
		a, b := msgs[i], msgs[j]
		if a.Tenant != b.Tenant {
			return a.Tenant < b.Tenant
		}
		if a.Locale != b.Locale {
			return a.Locale < b.Locale
		}
		return a.Key < b.Key
	})
}

// Page applies limit/offset to an already sorted list.
func Page(msgs []Message, limit, offset int) []Message {
	if offset >= len(msgs) {
		return nil
	}
	msgs = msgs[offset:]
	if limit > 0 && limit < len(msgs) {
		msgs = msgs[:limit]
	}
	return msgs
}

// EscapeLike escapes %, _ and \ for use in LIKE ... ESCAPE '\'.
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

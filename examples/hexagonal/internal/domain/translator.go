// Package domain defines the ports. It does not import go-i18n, GORM, or Gin.
package domain

import "context"

// Translator is the translation port used by the domain and the use cases.
type Translator interface {
	// T translates key into lang. A missing key is returned as-is (it never fails).
	T(ctx context.Context, lang, key string, data map[string]any) string
	// Plural picks the plural form (one/other/...) from count.
	Plural(ctx context.Context, lang, key string, count int, data map[string]any) string
}

type tenantKey struct{}

// WithTenant stores the request's agency/tenant in the context.
func WithTenant(ctx context.Context, tenant string) context.Context {
	return context.WithValue(ctx, tenantKey{}, tenant)
}

// TenantFrom returns the tenant from the context ("" when absent).
func TenantFrom(ctx context.Context) string {
	t, _ := ctx.Value(tenantKey{}).(string)
	return t
}

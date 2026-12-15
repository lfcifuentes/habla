// Package habla is a companion library for github.com/nicksnyder/go-i18n/v2
// that keeps translations in a database, lets you manage them through an API,
// and exports them as the locale files go-i18n already understands.
//
// It is not a fork: it depends on go-i18n and only uses its public API
// (i18n.Bundle.AddMessages, i18n.ParseMessageFileBytes, i18n.Message).
//
// Flow:
//
//	database (Store) ──► Manager ──► *i18n.Bundle   (hot reload, goroutine-safe)
//	database (Store) ──► Exporter ──► locales/{lang}.json|yaml|toml (atomic writes)
//	locales/*.json   ──► ImportDir ──► database (Store)
//
// Adapters: store/gorm, store/sql, store/file, store/memory. HTTP: httpapi
// (net/http) and httpapi/gin. Extra formats: codec/yaml, codec/toml.
package habla

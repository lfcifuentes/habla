// Package storetest is a contract test suite for habla.Store
// implementations. If you write a new adapter, pass your constructor to Run.
package storetest

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

// Run executes the contract tests. newStore must return an empty Store,
// isolated on every call.
func Run(t *testing.T, newStore func(t *testing.T) habla.Store) {
	ctx := context.Background()
	msg := func(tenant, locale, key, other string) habla.Message {
		return habla.Message{Tenant: tenant, Locale: locale, Key: key, Other: other}
	}
	keysOf := func(ms []habla.Message) []string {
		out := []string{}
		for _, m := range ms {
			out = append(out, m.Tenant+"/"+m.Locale+"/"+m.Key)
		}
		return out
	}

	t.Run("upsert-get-roundtrip-plurals", func(t *testing.T) {
		s := newStore(t)
		in := habla.Message{
			Locale: "es-CO", Key: "cart.items", Description: "ítems en el carrito", Hash: "abc123",
			Zero: "Sin ítems", One: "{{.Count}} ítem", Two: "Dos ítems", Few: "pocos", Many: "muchos", Other: "{{.Count}} ítems",
		}
		if err := s.Upsert(ctx, in); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, habla.Ref{Locale: "es-CO", Key: "cart.items"})
		if err != nil {
			t.Fatal(err)
		}
		if got.UpdatedAt.IsZero() {
			t.Error("UpdatedAt should be set")
		}
		got.UpdatedAt = in.UpdatedAt
		if !reflect.DeepEqual(got, in) {
			t.Errorf("roundtrip mismatch:\n got %+v\nwant %+v", got, in)
		}
	})

	t.Run("upsert-updates-existing", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es", "hi", "Hola"))
		if err := s.Upsert(ctx, msg("", "es", "hi", "Buenas")); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(ctx, habla.Ref{Locale: "es", Key: "hi"})
		if got.Other != "Buenas" {
			t.Errorf("Other = %q", got.Other)
		}
		all, _ := s.List(ctx, habla.Filter{})
		if len(all) != 1 {
			t.Errorf("want 1 row, got %d", len(all))
		}
	})

	t.Run("batch-with-duplicates-last-wins", func(t *testing.T) {
		s := newStore(t)
		if err := s.Upsert(ctx, msg("", "es", "k", "uno"), msg("", "es", "k", "dos")); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(ctx, habla.Ref{Locale: "es", Key: "k"})
		if got.Other != "dos" {
			t.Errorf("Other = %q", got.Other)
		}
	})

	t.Run("invalid-input-is-rejected-atomically", func(t *testing.T) {
		s := newStore(t)
		err := s.Upsert(ctx, msg("", "es", "ok", "bien"), msg("", "not a locale!", "bad", "mal"))
		if !errors.Is(err, habla.ErrInvalid) {
			t.Fatalf("want ErrInvalid, got %v", err)
		}
		if all, _ := s.List(ctx, habla.Filter{}); len(all) != 0 {
			t.Errorf("nothing should be saved, got %v", keysOf(all))
		}
		if err := s.Upsert(ctx, msg("../etc", "es", "k", "x")); !errors.Is(err, habla.ErrInvalid) {
			t.Errorf("path-like tenant must be invalid, got %v", err)
		}
		if err := s.Upsert(ctx, habla.Message{Locale: "es", Key: "k"}); !errors.Is(err, habla.ErrInvalid) {
			t.Errorf("missing other must be invalid, got %v", err)
		}
	})

	t.Run("locale-is-canonicalized", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es_co", "k", "x"))
		if _, err := s.Get(ctx, habla.Ref{Locale: "es-CO", Key: "k"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Get(ctx, habla.Ref{Locale: "ES-co", Key: "k"}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("not-found", func(t *testing.T) {
		s := newStore(t)
		if _, err := s.Get(ctx, habla.Ref{Locale: "es", Key: "nope"}); !errors.Is(err, habla.ErrNotFound) {
			t.Errorf("Get: %v", err)
		}
		if err := s.Delete(ctx, habla.Ref{Locale: "es", Key: "nope"}); !errors.Is(err, habla.ErrNotFound) {
			t.Errorf("Delete: %v", err)
		}
	})

	t.Run("delete", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es", "a", "A"), msg("", "es", "b", "B"))
		if err := s.Delete(ctx, habla.Ref{Locale: "es", Key: "a"}); err != nil {
			t.Fatal(err)
		}
		all, _ := s.List(ctx, habla.Filter{})
		if got := keysOf(all); !reflect.DeepEqual(got, []string{"/es/b"}) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("list-filters-order-paging", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx,
			msg("", "es", "auth.login", "Iniciar sesión"),
			msg("", "es", "auth.logout", "Cerrar sesión"),
			msg("", "es", "cart.title", "Carrito"),
			msg("", "en", "auth.login", "Log in"),
			msg("acme", "es", "auth.login", "Entrar (Acme)"),
		)
		check := func(name string, f habla.Filter, want []string) {
			t.Helper()
			got, err := s.List(ctx, f)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !reflect.DeepEqual(keysOf(got), want) {
				t.Errorf("%s: got %v want %v", name, keysOf(got), want)
			}
		}
		check("tenant exact", habla.Filter{}, []string{"/en/auth.login", "/es/auth.login", "/es/auth.logout", "/es/cart.title"})
		check("other tenant", habla.Filter{Tenant: "acme"}, []string{"acme/es/auth.login"})
		check("locale", habla.Filter{Locale: "en"}, []string{"/en/auth.login"})
		check("prefix", habla.Filter{Locale: "es", KeyPrefix: "auth."}, []string{"/es/auth.login", "/es/auth.logout"})
		check("prefix is case-sensitive", habla.Filter{Locale: "es", KeyPrefix: "AUTH."}, []string{})
		check("search key", habla.Filter{Locale: "es", Search: "CART"}, []string{"/es/cart.title"})
		check("search text", habla.Filter{Locale: "es", Search: "cerrar"}, []string{"/es/auth.logout"})
		check("search escapes wildcards", habla.Filter{Search: "%"}, []string{})
		check("limit", habla.Filter{Locale: "es", Limit: 2}, []string{"/es/auth.login", "/es/auth.logout"})
		check("offset", habla.Filter{Locale: "es", Limit: 2, Offset: 2}, []string{"/es/cart.title"})
		check("offset without limit", habla.Filter{Locale: "es", Offset: 1}, []string{"/es/auth.logout", "/es/cart.title"})
	})

	t.Run("tenants-and-locales", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es", "a", "A"), msg("", "en", "a", "A"), msg("acme", "pt-BR", "a", "A"))
		if got, _ := s.Locales(ctx, ""); !reflect.DeepEqual(got, []string{"en", "es"}) {
			t.Errorf("locales(\"\") = %v", got)
		}
		if got, _ := s.Locales(ctx, "acme"); !reflect.DeepEqual(got, []string{"pt-BR"}) {
			t.Errorf("locales(acme) = %v", got)
		}
		if got, _ := s.Tenants(ctx); !reflect.DeepEqual(got, []string{"", "acme"}) {
			t.Errorf("tenants = %q", got)
		}
	})

	t.Run("tenant-isolation", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es", "k", "global"), msg("acme", "es", "k", "acme"))
		g, _ := s.Get(ctx, habla.Ref{Locale: "es", Key: "k"})
		a, _ := s.Get(ctx, habla.Ref{Tenant: "acme", Locale: "es", Key: "k"})
		if g.Other != "global" || a.Other != "acme" {
			t.Errorf("g=%q a=%q", g.Other, a.Other)
		}
	})

	t.Run("version-changes", func(t *testing.T) {
		s := newStore(t)
		v, ok := s.(habla.Versioner)
		if !ok {
			t.Skip("store does not implement Versioner")
		}
		v0, err := v.Version(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		_ = s.Upsert(ctx, msg("", "es", "k", "uno"))
		v1, _ := v.Version(ctx, "")
		if v1 == v0 {
			t.Error("version should change after insert")
		}
		_ = s.Delete(ctx, habla.Ref{Locale: "es", Key: "k"})
		v2, _ := v.Version(ctx, "")
		if v2 == v1 {
			t.Error("version should change after delete")
		}
	})

	t.Run("unicode-and-html-survive", func(t *testing.T) {
		s := newStore(t)
		txt := "¡Hola, {{.Name}}! <b>ñandú</b> 日本語 \"comillas\" 'simples' \\ barra"
		_ = s.Upsert(ctx, msg("", "es", "k", txt))
		got, _ := s.Get(ctx, habla.Ref{Locale: "es", Key: "k"})
		if got.Other != txt {
			t.Errorf("got %q", got.Other)
		}
	})
}

// SampleMessages are messages that exercise the hard cases of the go-i18n
// file format: plurals, description/hash, keys with dots, and keys that
// match reserved fields ("other", "one").
func SampleMessages() []habla.Message {
	return []habla.Message{
		{Locale: "es-CO", Key: "hello", Other: "Hola, {{.Name}}"},
		{Locale: "es-CO", Key: "cart.items", Description: "ítems en el carrito", Hash: "h1",
			One: "{{.Count}} ítem", Other: "{{.Count}} ítems"},
		{Locale: "es-CO", Key: "a.b.c", Other: "clave con puntos"},
		{Locale: "es-CO", Key: "other", Other: "clave reservada"},
		{Locale: "es-CO", Key: "one", Other: "otra reservada"},
		{Locale: "es-CO", Key: "html", Other: "<b>negrita</b> & \"comillas\""},
	}
}

// CodecRoundTrip checks that Render -> ImportBytes returns the same
// messages for the given codec (using go-i18n's real parser).
func CodecRoundTrip(t *testing.T, c habla.Codec) {
	t.Helper()
	ctx := context.Background()
	in := SampleMessages()
	data, err := habla.Render(in, c)
	if err != nil {
		t.Fatal(err)
	}
	st := memstore.New()
	res, err := habla.ImportBytes(ctx, st, "", "es-CO."+c.Extension(), data, habla.ImportOptions{Codecs: []habla.Codec{c}})
	if err != nil {
		t.Fatalf("import: %v\n%s", err, data)
	}
	if res.Created != len(in) {
		t.Errorf("created %d, want %d\n%s", res.Created, len(in), data)
	}
	out, _ := st.List(ctx, habla.Filter{})
	for i := range out {
		out[i].UpdatedAt = in[0].UpdatedAt
	}
	habla.SortMessages(in)
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round trip mismatch\n in: %+v\nout: %+v\nfile:\n%s", in, out, data)
	}
}

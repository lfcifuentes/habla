package habla_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"

	"github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestJSONCodecRoundTripWithRealGoI18nParser(t *testing.T) {
	storetest.CodecRoundTrip(t, habla.JSON)
}

func TestExportWritesFilesThatGoI18nLoads(t *testing.T) {
	st := memstore.New()
	seed(t, st, storetest.SampleMessages()...)
	seed(t, st, habla.Message{Locale: "en", Key: "hello", Other: "Hello, {{.Name}}"})
	dir := t.TempDir()
	ex := &habla.Exporter{Store: st, Dir: dir}
	files, err := ex.Export(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %+v", files)
	}
	b := i18n.NewBundle(language.Spanish)
	for _, f := range files {
		if _, err := b.LoadMessageFile(f.Path); err != nil {
			t.Fatalf("go-i18n cannot load %s: %v", f.Path, err)
		}
	}
	loc := i18n.NewLocalizer(b, "es-CO")
	got, err := loc.Localize(&i18n.LocalizeConfig{MessageID: "cart.items", PluralCount: 1, TemplateData: map[string]any{"Count": 1}})
	if err != nil || got != "1 ítem" {
		t.Errorf("plural from file = %q, %v", got, err)
	}
	got, _ = i18n.NewLocalizer(b, "en").Localize(&i18n.LocalizeConfig{MessageID: "hello", TemplateData: map[string]string{"Name": "Luis"}})
	if got != "Hello, Luis" {
		t.Errorf("en = %q", got)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "es-CO.json"))
	if strings.Contains(string(raw), "\\u003c") {
		t.Errorf("HTML must not be escaped in the file:\n%s", raw)
	}
}

func TestExportImportRoundTripThroughFiles(t *testing.T) {
	src := memstore.New()
	seed(t, src, storetest.SampleMessages()...)
	dir := t.TempDir()
	if _, err := (&habla.Exporter{Store: src, Dir: dir}).Export(ctx, ""); err != nil {
		t.Fatal(err)
	}
	dst := memstore.New()
	res, err := habla.ImportDir(ctx, dst, dir, "", habla.ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 1 || res.Created != len(storetest.SampleMessages()) {
		t.Errorf("result = %+v", res)
	}
	a, _ := src.List(ctx, habla.Filter{})
	b, _ := dst.List(ctx, habla.Filter{})
	for i := range a {
		a[i].UpdatedAt = time.Time{}
	}
	for i := range b {
		b[i].UpdatedAt = time.Time{}
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("mismatch\n%+v\n%+v", a, b)
	}
}

func TestExportDoesNotRewriteUnchangedFiles(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "a", Other: "A"})
	dir := t.TempDir()
	ex := &habla.Exporter{Store: st, Dir: dir}
	f1, _ := ex.Export(ctx, "")
	if !f1[0].Changed {
		t.Error("first export must write")
	}
	f2, _ := ex.Export(ctx, "")
	if f2[0].Changed {
		t.Error("second export must be a no-op")
	}
	seed(t, st, habla.Message{Locale: "es", Key: "a", Other: "B"})
	f3, _ := ex.Export(ctx, "")
	if !f3[0].Changed {
		t.Error("changed data must be rewritten")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("no temp files should be left behind: %v", entries)
	}
}

func TestImportLocaleGroupFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "en"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "acme"), 0o755); err != nil {
		t.Fatal(err)
	}
	api := []byte(`{"not_found": "Missing", "features": ["Reports", "Exports"]}`)
	val := []byte(`{"required": "Required"}`)
	if err := os.WriteFile(filepath.Join(dir, "en", "api.json"), api, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "en", "validations.json"), val, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "es.json"), []byte(`{"hello": "Hola"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "acme", "es.json"), []byte(`{"hello": "Hola acme"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st := memstore.New()
	res, err := habla.ImportDir(ctx, st, dir, "", habla.ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 3 { // en/api, en/validations, es.json; acme is a tenant folder
		t.Fatalf("files = %+v", res)
	}
	got, err := st.Get(ctx, habla.Ref{Locale: "en", Key: "api.not_found"})
	if err != nil || got.Other != "Missing" {
		t.Fatalf("api: %+v %v", got, err)
	}
	feat, err := st.Get(ctx, habla.Ref{Locale: "en", Key: "api.features.0"})
	if err != nil || feat.Other != "Reports" {
		t.Fatalf("list: %+v %v", feat, err)
	}
	req, err := st.Get(ctx, habla.Ref{Locale: "en", Key: "validations.required"})
	if err != nil || req.Other != "Required" {
		t.Fatalf("validations: %+v %v", req, err)
	}
	if _, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "hello"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get(ctx, habla.Ref{Tenant: "acme", Locale: "es", Key: "hello"}); err == nil {
		t.Fatal("tenant folder must not be imported as a locale group")
	}

	out := t.TempDir()
	if _, err := (&habla.Exporter{Store: st, Dir: out, GroupFiles: true}).Export(ctx, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, "en", "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"not_found"`) || strings.Contains(string(raw), `"api.not_found"`) {
		t.Fatalf("group file = %s", raw)
	}
	dst := memstore.New()
	if _, err := habla.ImportDir(ctx, dst, out, "", habla.ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	again, err := dst.Get(ctx, habla.Ref{Locale: "en", Key: "api.not_found"})
	if err != nil || again.Other != "Missing" {
		t.Fatalf("round trip: %+v %v", again, err)
	}
}

func TestExportTenantDirAndPrune(t *testing.T) {
	st := memstore.New()
	seed(t, st,
		habla.Message{Locale: "es", Key: "a", Other: "A"},
		habla.Message{Tenant: "acme", Locale: "es", Key: "a", Other: "A acme"},
		habla.Message{Tenant: "acme", Locale: "en", Key: "a", Other: "A acme en"},
	)
	dir := t.TempDir()
	ex := &habla.Exporter{Store: st, Dir: dir, Prune: true}
	if _, err := ex.ExportAll(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"es.json", "acme/es.json", "acme/en.json"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "acme", "notes.json"), []byte("{}"), 0o644) // not a locale: leave it alone
	if err := st.Delete(ctx, habla.Ref{Tenant: "acme", Locale: "en", Key: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ex.Export(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "acme", "en.json")); !os.IsNotExist(err) {
		t.Error("stale locale file should be pruned")
	}
	if _, err := os.Stat(filepath.Join(dir, "acme", "notes.json")); err != nil {
		t.Error("non-locale files must not be pruned")
	}
}

func TestImportFlattensNestedKeysAndHonorsOverwrite(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "auth.login", Other: "Editado en la base"})
	nested := []byte(`{"auth": {"login": "Iniciar sesión", "logout": "Salir"}}`)

	res, err := habla.ImportBytes(ctx, st, "", "es.json", nested, habla.ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 1 || res.Skipped != 1 {
		t.Errorf("no-overwrite result = %+v", res)
	}
	if m, _ := st.Get(ctx, habla.Ref{Locale: "es", Key: "auth.login"}); m.Other != "Editado en la base" {
		t.Errorf("must keep the DB edit, got %q", m.Other)
	}
	res, _ = habla.ImportBytes(ctx, st, "", "es.json", nested, habla.ImportOptions{Overwrite: true})
	if res.Updated != 2 || res.Created != 0 { // logout was already created on the first import
		t.Errorf("overwrite result = %+v", res)
	}
	if m, _ := st.Get(ctx, habla.Ref{Locale: "es", Key: "auth.login"}); m.Other != "Iniciar sesión" {
		t.Errorf("overwrite failed, got %q", m.Other)
	}
}

func TestImportGroupWithDescriptionKey(t *testing.T) {
	st := memstore.New()
	raw := []byte(`{
	  "products": {
	    "widget": {
	      "name": "Widget",
	      "description": "A small gadget"
	    }
	  },
	  "cart.items": {
	    "description": "Items in the cart",
	    "one": "{{.Count}} item",
	    "other": "{{.Count}} items"
	  }
	}`)
	if _, err := habla.ImportBytes(ctx, st, "", "es.json", raw, habla.ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	name, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "products.widget.name"})
	if err != nil || name.Other != "Widget" {
		t.Fatalf("name: %+v %v", name, err)
	}
	desc, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "products.widget.description"})
	if err != nil || desc.Other != "A small gadget" {
		t.Fatalf("description key: %+v %v", desc, err)
	}
	items, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "cart.items"})
	if err != nil || items.Other != "{{.Count}} items" || items.One != "{{.Count}} item" || items.Description != "Items in the cart" {
		t.Fatalf("message object was flattened: %+v %v", items, err)
	}
}

func TestImportOrdinaryKeysAndNestedDescription(t *testing.T) {
	st := memstore.New()
	raw := []byte(`{
	  "products": {
	    "plain": { "name": "Widget", "title": "Gadget" },
	    "noted": {
	      "name": "Widget",
	      "description": { "short": "A small gadget" }
	    }
	  }
	}`)
	if _, err := habla.ImportBytes(ctx, st, "", "es.json", raw, habla.ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	name, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "products.plain.name"})
	if err != nil || name.Other != "Widget" || name.Description != "" {
		t.Fatalf("plain name: %+v %v", name, err)
	}
	title, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "products.plain.title"})
	if err != nil || title.Other != "Gadget" {
		t.Fatalf("plain title: %+v %v", title, err)
	}
	short, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "products.noted.description.short"})
	if err != nil || short.Other != "A small gadget" {
		t.Fatalf("nested description: %+v %v", short, err)
	}
	if _, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "products.noted.description"}); err == nil {
		t.Fatal("description object must not become a message")
	}
}

func TestImportStringList(t *testing.T) {
	st := memstore.New()
	raw := []byte(`{
	  "subscription": {
	    "plan": {
	      "name": "Grow",
	      "features": ["Reports", "Exports"]
	    }
	  }
	}`)
	if _, err := habla.ImportBytes(ctx, st, "", "es.json", raw, habla.ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	a, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "subscription.plan.features.0"})
	if err != nil || a.Other != "Reports" {
		t.Fatalf("first: %+v %v", a, err)
	}
	b, err := st.Get(ctx, habla.Ref{Locale: "es", Key: "subscription.plan.features.1"})
	if err != nil || b.Other != "Exports" {
		t.Fatalf("second: %+v %v", b, err)
	}
	if _, err := habla.ImportBytes(ctx, st, "", "es.json", []byte(`{"features":[1]}`), habla.ImportOptions{}); err == nil {
		t.Fatal("non-string list item must fail")
	}
}

func TestImportRejectsBadInput(t *testing.T) {
	st := memstore.New()
	if _, err := habla.ImportBytes(ctx, st, "../x", "es.json", []byte("{}"), habla.ImportOptions{}); err == nil {
		t.Error("bad tenant must fail")
	}
	if _, err := habla.ImportBytes(ctx, st, "", "es.json", []byte("{not json"), habla.ImportOptions{}); err == nil {
		t.Error("bad json must fail")
	}
	if _, err := habla.ImportBytes(ctx, st, "", "zz-invalid-xx.json", []byte(`{"a":"b"}`), habla.ImportOptions{}); err == nil {
		t.Error("unparseable locale must fail")
	}
}

func TestValidation(t *testing.T) {
	for _, bad := range []string{"", "a/b", "..", "a b", strings.Repeat("x", 65), ".hidden"} {
		if bad != "" && habla.ValidateTenant(bad) == nil {
			t.Errorf("tenant %q should be invalid", bad)
		}
	}
	if err := habla.ValidateKey(" lead"); err == nil {
		t.Error("key with leading space is invalid")
	}
	if l, err := habla.CanonicalLocale("es_co"); err != nil || l != "es-CO" {
		t.Errorf("CanonicalLocale = %q, %v", l, err)
	}
	m := habla.Message{Locale: "es", Key: "k", Other: "{{.Name"}
	if err := m.CheckTemplates(nil); err == nil {
		t.Error("broken template must be reported")
	}
}

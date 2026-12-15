package habla_test

import (
	"context"
	"fmt"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"

	"github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

func Example() {
	ctx := context.Background()
	store := memstore.New() // in production: gormstore.New(db) or sqlstore.New(...)
	_ = store.Upsert(ctx, habla.Message{Locale: "es", Key: "hello", Other: "Hola, {{.Name}}"})

	mgr, _ := habla.NewManager(ctx, habla.Options{Store: store, DefaultLanguage: language.Spanish})
	out, _ := mgr.Localize([]string{"es"}, &i18n.LocalizeConfig{
		MessageID:    "hello",
		TemplateData: map[string]string{"Name": "Luis"},
	})
	fmt.Println(out)

	// Someone edits the translation (API, admin UI, script...) and it hot-reloads:
	_ = store.Upsert(ctx, habla.Message{Locale: "es", Key: "hello", Other: "¡Buenas, {{.Name}}!"})
	_ = mgr.Reload(ctx)
	out, _ = mgr.Localize([]string{"es"}, &i18n.LocalizeConfig{
		MessageID:    "hello",
		TemplateData: map[string]string{"Name": "Luis"},
	})
	fmt.Println(out)

	// Output:
	// Hola, Luis
	// ¡Buenas, Luis!
}

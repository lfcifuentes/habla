package habla_test

import (
	"context"
	"testing"

	"github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

func TestStatusMissingKeysAndVars(t *testing.T) {
	ctx := context.Background()
	st := memstore.New()
	_ = st.Upsert(ctx,
		habla.Message{Locale: "es", Key: "auth.login", Other: "Entrar"},
		habla.Message{Locale: "es", Key: "welcome", Other: "Hola, {{.Name}}"},
		habla.Message{Locale: "es", Key: "cart.items", One: "{{.Count}} ítem", Other: "{{.Count}} ítems"},
		habla.Message{Locale: "en", Key: "auth.login", Other: "Sign in"},
		habla.Message{Locale: "en", Key: "welcome", Other: "Hello"},
		habla.Message{Tenant: "acme", Locale: "en", Key: "welcome", Other: "Hello, {{.Name}}"},
	)
	report, err := habla.Status(ctx, st, "acme", "es")
	if err != nil {
		t.Fatal(err)
	}
	if report.Base != "es" || len(report.Missing) != 1 || report.Missing[0].Locale != "en" {
		t.Fatalf("missing %+v", report.Missing)
	}
	if len(report.Missing[0].Keys) != 1 || report.Missing[0].Keys[0] != "cart.items" {
		t.Fatalf("keys %+v", report.Missing[0].Keys)
	}
	if len(report.Variables) != 0 {
		t.Fatalf("acme override should satisfy Name, got %+v", report.Variables)
	}

	global, err := habla.Status(ctx, st, "", "es")
	if err != nil {
		t.Fatal(err)
	}
	if len(global.Variables) != 1 || global.Variables[0].Key != "welcome" || len(global.Variables[0].Missing) != 1 || global.Variables[0].Missing[0] != "Name" {
		t.Fatalf("vars %+v", global.Variables)
	}
}

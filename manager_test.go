package habla_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"

	"github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

var ctx = context.Background()

func seed(t *testing.T, st habla.Store, msgs ...habla.Message) {
	t.Helper()
	if err := st.Upsert(ctx, msgs...); err != nil {
		t.Fatal(err)
	}
}

func tr(t *testing.T, m *habla.Manager, lang, id string, count any) string {
	t.Helper()
	got, err := m.Localize([]string{lang}, &i18n.LocalizeConfig{
		MessageID: id, PluralCount: count, TemplateData: map[string]any{"Name": "Luis", "Count": count},
	})
	if err != nil {
		t.Fatalf("localize %s/%s: %v", lang, id, err)
	}
	return got
}

func TestManagerLoadsMessagesAndPlurals(t *testing.T) {
	st := memstore.New()
	seed(t, st,
		habla.Message{Locale: "es", Key: "hello", Other: "Hola, {{.Name}}"},
		habla.Message{Locale: "es", Key: "items", One: "{{.Count}} ítem", Other: "{{.Count}} ítems"},
	)
	m, err := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	if err != nil {
		t.Fatal(err)
	}
	if got := tr(t, m, "es", "hello", nil); got != "Hola, Luis" {
		t.Errorf("hello = %q", got)
	}
	if got := tr(t, m, "es", "items", 1); got != "1 ítem" {
		t.Errorf("items(1) = %q", got)
	}
	if got := tr(t, m, "es", "items", 3); got != "3 ítems" {
		t.Errorf("items(3) = %q", got)
	}
	if info := m.Info(); info.Messages != 2 || len(info.Locales) != 1 || info.Locales[0] != "es" {
		t.Errorf("info = %+v", info)
	}
}

func TestReloadPicksUpChanges(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola"})
	m, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	old := m.Bundle()

	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Buenas"})
	if got := tr(t, m, "es", "hello", nil); got != "Hola" {
		t.Fatalf("before Reload it must still serve the old bundle, got %q", got)
	}
	if err := m.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := tr(t, m, "es", "hello", nil); got != "Buenas" {
		t.Errorf("after Reload = %q", got)
	}
	if m.Bundle() == old {
		t.Error("Reload must publish a NEW bundle, not mutate the old one")
	}
}

type flakyStore struct {
	*memstore.Store
	fail atomic.Bool
}

func (f *flakyStore) List(c context.Context, fl habla.Filter) ([]habla.Message, error) {
	if f.fail.Load() {
		return nil, errors.New("db down")
	}
	return f.Store.List(c, fl)
}

func TestFailedReloadKeepsPreviousBundle(t *testing.T) {
	st := &flakyStore{Store: memstore.New()}
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola"})
	m, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	st.fail.Store(true)
	if err := m.Reload(ctx); err == nil {
		t.Fatal("expected error")
	}
	if got := tr(t, m, "es", "hello", nil); got != "Hola" {
		t.Errorf("must keep serving old bundle, got %q", got)
	}
}

func TestTenantOverridesGlobal(t *testing.T) {
	st := memstore.New()
	seed(t, st,
		habla.Message{Locale: "es", Key: "welcome", Other: "Bienvenido"},
		habla.Message{Locale: "es", Key: "bye", Other: "Adiós"},
		habla.Message{Tenant: "acme", Locale: "es", Key: "welcome", Other: "Bienvenido a Acme"},
	)
	global, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	acme, err := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish, Tenant: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if got := tr(t, global, "es", "welcome", nil); got != "Bienvenido" {
		t.Errorf("global = %q", got)
	}
	if got := tr(t, acme, "es", "welcome", nil); got != "Bienvenido a Acme" {
		t.Errorf("acme override = %q", got)
	}
	if got := tr(t, acme, "es", "bye", nil); got != "Adiós" {
		t.Errorf("acme must inherit global keys, got %q", got)
	}
}

func TestPoolReloadGlobalRefreshesTenants(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "bye", Other: "Adiós"})
	p := habla.NewPool(habla.Options{Store: st, DefaultLanguage: language.Spanish})
	acme, err := p.For(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	seed(t, st, habla.Message{Locale: "es", Key: "bye", Other: "Chao"})
	if err := p.Reload(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if got := tr(t, acme, "es", "bye", nil); got != "Chao" {
		t.Errorf("tenant manager should see the new global text, got %q", got)
	}
}

type countingStore struct {
	*memstore.Store
	lists atomic.Int64
}

func (c *countingStore) List(cx context.Context, f habla.Filter) ([]habla.Message, error) {
	c.lists.Add(1)
	return c.Store.List(cx, f)
}

func TestWatchReloadsOnlyWhenVersionChanges(t *testing.T) {
	st := &countingStore{Store: memstore.New()}
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola"})
	m, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	base := st.lists.Load()

	c, cancel := context.WithCancel(ctx)
	defer cancel()
	go m.Watch(c, 5*time.Millisecond, func(err error) { t.Errorf("watch: %v", err) })

	time.Sleep(60 * time.Millisecond)
	if n := st.lists.Load(); n != base {
		t.Errorf("no changes => no reloads, but List was called %d extra times", n-base)
	}
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Buenas"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if tr(t, m, "es", "hello", nil) == "Buenas" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("Watch did not reload after a change")
}

func TestConcurrentReloadAndLocalize(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola"})
	m, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					if _, err := m.Localizer("es").Localize(&i18n.LocalizeConfig{MessageID: "hello"}); err != nil {
						t.Error(err)
						return
					}
				}
			}
		}()
	}
	for i := 0; i < 50; i++ {
		seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola " + string(rune('a'+i%26))})
		if err := m.Reload(ctx); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
}

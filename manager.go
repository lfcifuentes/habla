package habla

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

// Options configures a Manager or a Pool.
type Options struct {
	Store           Store
	DefaultLanguage language.Tag // fallback language of the bundle
	// Tenant applies only to Manager. The tenant's messages are layered
	// on top of the global ones (tenant ""), so a tenant only stores
	// what it overrides.
	Tenant string
}

type snapshot struct {
	bundle   *i18n.Bundle
	version  string
	loadedAt time.Time
	messages int
	locales  []string
}

// Info describes the current load of a Manager.
type Info struct {
	Tenant   string    `json:"tenant,omitempty"`
	Version  string    `json:"version,omitempty"`
	LoadedAt time.Time `json:"loaded_at"`
	Messages int       `json:"messages"`
	Locales  []string  `json:"locales"`
}

// Manager builds an *i18n.Bundle from the Store and hot-reloads it.
//
// An *i18n.Bundle is not safe to write while others read it, so we never
// mutate one: Reload builds a complete NEW bundle and publishes it with an
// atomic.Pointer. Readers take no locks, and a failed reload keeps the
// previous bundle.
type Manager struct {
	opts     Options
	cur      atomic.Pointer[snapshot]
	reloadMu sync.Mutex
}

// NewManager creates the Manager and performs the first load.
func NewManager(ctx context.Context, opts Options) (*Manager, error) {
	if opts.Store == nil {
		return nil, fmt.Errorf("habla: Options.Store is required")
	}
	if err := ValidateTenant(opts.Tenant); err != nil {
		return nil, err
	}
	m := &Manager{opts: opts}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) tenants() []string {
	if m.opts.Tenant == "" {
		return []string{""}
	}
	return []string{"", m.opts.Tenant}
}

func (m *Manager) storeVersion(ctx context.Context) (string, bool, error) {
	v, ok := m.opts.Store.(Versioner)
	if !ok {
		return "", false, nil
	}
	parts := make([]string, 0, 2)
	for _, t := range m.tenants() {
		s, err := v.Version(ctx, t)
		if err != nil {
			return "", true, err
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "|"), true, nil
}

func (m *Manager) build(ctx context.Context) (*snapshot, error) {
	version, _, err := m.storeVersion(ctx) // before reading: if something changes during the load, the next Watch reloads
	if err != nil {
		return nil, err
	}
	bundle := i18n.NewBundle(m.opts.DefaultLanguage)
	snap := &snapshot{bundle: bundle, version: version, loadedAt: time.Now()}
	seen := map[string]struct{}{}
	for _, tenant := range m.tenants() { // global first, tenant second: the tenant wins
		msgs, err := m.opts.Store.List(ctx, Filter{Tenant: tenant})
		if err != nil {
			return nil, err
		}
		byLocale := map[string][]*i18n.Message{}
		for _, msg := range msgs {
			byLocale[msg.Locale] = append(byLocale[msg.Locale], msg.I18n())
			snap.messages++
		}
		for loc, ims := range byLocale {
			tag, err := language.Parse(loc)
			if err != nil {
				return nil, fmt.Errorf("habla: bad locale %q in store: %w", loc, err)
			}
			if err := bundle.AddMessages(tag, ims...); err != nil {
				return nil, err
			}
			seen[loc] = struct{}{}
		}
	}
	for l := range seen {
		snap.locales = append(snap.locales, l)
	}
	sort.Strings(snap.locales)
	return snap, nil
}

// Reload reads the whole Store and publishes a new bundle. On failure it
// leaves the current one in place.
func (m *Manager) Reload(ctx context.Context) error {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()
	snap, err := m.build(ctx)
	if err != nil {
		return err
	}
	m.cur.Store(snap)
	return nil
}

// Bundle returns the current bundle. Do not modify it.
func (m *Manager) Bundle() *i18n.Bundle { return m.cur.Load().bundle }

// Localizer creates a localizer over the current bundle. Create one per
// request (it is cheap): an old localizer keeps using the bundle it was born with.
func (m *Manager) Localizer(langs ...string) *i18n.Localizer {
	return i18n.NewLocalizer(m.Bundle(), langs...)
}

// Localize is a shortcut for Localizer(langs...).Localize(lc).
func (m *Manager) Localize(langs []string, lc *i18n.LocalizeConfig) (string, error) {
	return m.Localizer(langs...).Localize(lc)
}

// Info returns data about the current load.
func (m *Manager) Info() Info {
	s := m.cur.Load()
	return Info{Tenant: m.opts.Tenant, Version: s.version, LoadedAt: s.loadedAt, Messages: s.messages, Locales: append([]string(nil), s.locales...)}
}

// Refresh reloads only when the Store changed (when it implements Versioner;
// otherwise it always reloads). It returns true when it reloaded.
func (m *Manager) Refresh(ctx context.Context) (bool, error) {
	v, ok, err := m.storeVersion(ctx)
	if err != nil {
		return false, err
	}
	if ok && v == m.cur.Load().version {
		return false, nil
	}
	return true, m.Reload(ctx)
}

// Watch calls Refresh every "every" until ctx ends. It lets several replicas
// of your API see changes made by another one. It blocks: start it with go.
func (m *Manager) Watch(ctx context.Context, every time.Duration, onError func(error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := m.Refresh(ctx); err != nil && onError != nil {
				onError(err)
			}
		}
	}
}

// Pool keeps one Manager per tenant, created on demand.
type Pool struct {
	opts Options
	mu   sync.RWMutex
	byID map[string]*Manager
}

// NewPool creates a Pool. Options.Tenant is ignored.
func NewPool(opts Options) *Pool {
	opts.Tenant = ""
	return &Pool{opts: opts, byID: map[string]*Manager{}}
}

// For returns the Manager for the tenant ("" = global messages only).
func (p *Pool) For(ctx context.Context, tenant string) (*Manager, error) {
	p.mu.RLock()
	m := p.byID[tenant]
	p.mu.RUnlock()
	if m != nil {
		return m, nil
	}
	o := p.opts
	o.Tenant = tenant
	m, err := NewManager(ctx, o)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if existing := p.byID[tenant]; existing != nil { // another goroutine won the race
		return existing, nil
	}
	p.byID[tenant] = m
	return m, nil
}

// Reload reloads the tenant's Manager (creating it if needed). Because
// tenant "" feeds every manager, reloading "" also reloads the others.
func (p *Pool) Reload(ctx context.Context, tenant string) error {
	m, err := p.For(ctx, tenant)
	if err != nil {
		return err
	}
	if err := m.Reload(ctx); err != nil {
		return err
	}
	if tenant != "" {
		return nil
	}
	for _, other := range p.managers() {
		if other.opts.Tenant != "" {
			if err := other.Reload(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Pool) managers() []*Manager {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]*Manager, 0, len(p.byID))
	for _, m := range p.byID {
		out = append(out, m)
	}
	return out
}

// Watch refreshes every created manager, every "every".
func (p *Pool) Watch(ctx context.Context, every time.Duration, onError func(error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, m := range p.managers() {
				if _, err := m.Refresh(ctx); err != nil && onError != nil {
					onError(err)
				}
			}
		}
	}
}

// Package memstore is an in-memory Store: for your app's tests, for
// development, and as the base of store/file.
package memstore

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lfcifuentes/habla"
)

// Store keeps messages in a map guarded by an RWMutex.
type Store struct {
	mu   sync.RWMutex
	data map[habla.Ref]habla.Message
	ver  atomic.Uint64
}

var (
	_ habla.Store     = (*Store)(nil)
	_ habla.Versioner = (*Store)(nil)
)

// New creates an empty Store.
func New() *Store { return &Store{data: map[habla.Ref]habla.Message{}} }

func (s *Store) List(_ context.Context, f habla.Filter) ([]habla.Message, error) {
	f, err := f.Normalize()
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	var out []habla.Message
	for _, m := range s.data {
		if f.Match(m) {
			out = append(out, m)
		}
	}
	s.mu.RUnlock()
	habla.SortMessages(out)
	return habla.Page(out, f.Limit, f.Offset), nil
}

func (s *Store) Get(_ context.Context, ref habla.Ref) (habla.Message, error) {
	ref, err := ref.Normalize()
	if err != nil {
		return habla.Message{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.data[ref]
	if !ok {
		return habla.Message{}, habla.ErrNotFound
	}
	return m, nil
}

func (s *Store) Upsert(_ context.Context, msgs ...habla.Message) error {
	msgs, err := habla.Prepare(msgs)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	s.mu.Lock()
	for _, m := range msgs {
		m.UpdatedAt = now
		s.data[m.Ref()] = m
	}
	s.mu.Unlock()
	s.ver.Add(1)
	return nil
}

func (s *Store) Delete(_ context.Context, ref habla.Ref) error {
	ref, err := ref.Normalize()
	if err != nil {
		return err
	}
	s.mu.Lock()
	_, ok := s.data[ref]
	delete(s.data, ref)
	s.mu.Unlock()
	if !ok {
		return habla.ErrNotFound
	}
	s.ver.Add(1)
	return nil
}

func (s *Store) Locales(_ context.Context, tenant string) ([]string, error) {
	if err := habla.ValidateTenant(tenant); err != nil {
		return nil, err
	}
	set := map[string]struct{}{}
	s.mu.RLock()
	for ref := range s.data {
		if ref.Tenant == tenant {
			set[ref.Locale] = struct{}{}
		}
	}
	s.mu.RUnlock()
	return keys(set), nil
}

func (s *Store) Tenants(_ context.Context) ([]string, error) {
	set := map[string]struct{}{}
	s.mu.RLock()
	for ref := range s.data {
		set[ref.Tenant] = struct{}{}
	}
	s.mu.RUnlock()
	return keys(set), nil
}

// Version changes on every write (it is global, not per tenant).
func (s *Store) Version(_ context.Context, _ string) (string, error) {
	return strconv.FormatUint(s.ver.Load(), 10), nil
}

// Replace replaces the whole contents (store/file uses it in Refresh).
func (s *Store) Replace(msgs []habla.Message) error {
	msgs, err := habla.Prepare(msgs)
	if err != nil {
		return err
	}
	data := make(map[habla.Ref]habla.Message, len(msgs))
	now := time.Now().UTC()
	for _, m := range msgs {
		m.UpdatedAt = now
		data[m.Ref()] = m
	}
	s.mu.Lock()
	s.data = data
	s.mu.Unlock()
	s.ver.Add(1)
	return nil
}

func keys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

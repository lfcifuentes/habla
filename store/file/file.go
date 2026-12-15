// Package filestore is a Store backed by a folder of locale files
// (dir/es.json, dir/<tenant>/es.json, or dir/<locale>/<group>.json).
// A directory named like a locale is a group folder, not a tenant.
// It is for development, for small
// projects without a database, and as a git-versioned seed.
//
// Limitations: a single process writes; hand edits on disk show up when
// you call Refresh.
package filestore

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	"github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

// Store keeps everything in memory and atomically rewrites the affected
// files on every Upsert or Delete.
type Store struct {
	*memstore.Store // List, Get, Locales, Tenants and Version come from memory
	dir             string
	codec           habla.Codec
	wmu             sync.Mutex // serializes disk writes
}

var _ habla.Store = (*Store)(nil)

// Option configures the Store.
type Option func(*Store)

// WithCodec changes the file format (JSON by default).
func WithCodec(c habla.Codec) Option { return func(s *Store) { s.codec = c } }

// New opens dir (creating it if needed) and loads the files it contains.
func New(ctx context.Context, dir string, opts ...Option) (*Store, error) {
	s := &Store{Store: memstore.New(), dir: dir, codec: habla.JSON}
	for _, o := range opts {
		o(s)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := s.Refresh(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Refresh reads the folder again and replaces what is in memory.
func (s *Store) Refresh(ctx context.Context) error {
	tmp := memstore.New()
	opt := habla.ImportOptions{Overwrite: true, Codecs: []habla.Codec{s.codec}}
	if _, err := habla.ImportDir(ctx, tmp, s.dir, "", opt); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, en := range entries {
		if !en.IsDir() || habla.ValidateTenant(en.Name()) != nil || en.Name() == "" {
			continue
		}
		if _, err := habla.CanonicalLocale(en.Name()); err == nil {
			continue // locale group folder (en/api.json), not a tenant
		}
		if _, err := habla.ImportDir(ctx, tmp, filepath.Join(s.dir, en.Name()), en.Name(), opt); err != nil {
			return err
		}
	}
	tenants, err := tmp.Tenants(ctx)
	if err != nil {
		return err
	}
	var all []habla.Message // List filters by exact tenant: gather each one
	for _, t := range tenants {
		part, err := tmp.List(ctx, habla.Filter{Tenant: t})
		if err != nil {
			return err
		}
		all = append(all, part...)
	}
	return s.Store.Replace(all)
}

// Upsert saves in memory and rewrites the files of the touched locales.
// If the disk write fails, memory is ahead: call Refresh.
func (s *Store) Upsert(ctx context.Context, msgs ...habla.Message) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	msgs, err := habla.Prepare(msgs)
	if err != nil {
		return err
	}
	if err := s.Store.Upsert(ctx, msgs...); err != nil {
		return err
	}
	touched := map[[2]string]bool{}
	for _, m := range msgs {
		touched[[2]string{m.Tenant, m.Locale}] = true
	}
	return s.persist(ctx, touched)
}

// Delete removes the message from memory and from the file (and deletes the file if it becomes empty).
func (s *Store) Delete(ctx context.Context, ref habla.Ref) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	ref, err := ref.Normalize()
	if err != nil {
		return err
	}
	if err := s.Store.Delete(ctx, ref); err != nil {
		return err
	}
	return s.persist(ctx, map[[2]string]bool{{ref.Tenant, ref.Locale}: true})
}

func (s *Store) persist(ctx context.Context, touched map[[2]string]bool) error {
	for k := range touched {
		tenant, locale := k[0], k[1]
		msgs, err := s.Store.List(ctx, habla.Filter{Tenant: tenant, Locale: locale})
		if err != nil {
			return err
		}
		path := habla.FilePath(s.dir, tenant, locale, s.codec)
		if len(msgs) == 0 {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		data, err := habla.Render(msgs, s.codec)
		if err != nil {
			return err
		}
		if err := habla.AtomicWriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

package habla

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var reservedFileKeys = map[string]bool{
	"id": true, "description": true, "hash": true, "leftdelim": true, "rightdelim": true,
	"zero": true, "one": true, "two": true, "few": true, "many": true, "other": true, "translation": true,
}

// fileValue returns the shortest form go-i18n understands: a string when the
// message only has "other"; an object when it has plurals, a description, or a hash.
// A key that matches a reserved field ("other", "one"...) is always written as
// an object, otherwise go-i18n would treat it as a message field.
func (m Message) fileValue() any {
	simple := m.Description == "" && m.Hash == "" && m.Zero == "" && m.One == "" &&
		m.Two == "" && m.Few == "" && m.Many == ""
	if simple && !reservedFileKeys[strings.ToLower(m.Key)] {
		return m.Other
	}
	obj := map[string]string{}
	set := func(k, v string) {
		if v != "" {
			obj[k] = v
		}
	}
	set("description", m.Description)
	set("hash", m.Hash)
	for _, f := range m.forms() {
		set(f.name, f.text)
	}
	return obj
}

// Render serializes messages of ONE locale as the contents of a file
// go-i18n can load. Keys come out sorted (git diffs stay clean).
func Render(msgs []Message, c Codec) ([]byte, error) {
	doc := make(map[string]any, len(msgs))
	for _, m := range msgs {
		doc[m.Key] = m.fileValue()
	}
	return c.Marshal(doc)
}

// FilePath is the path of a locale file: dir/es-CO.json, or
// dir/<tenant>/es-CO.json when there is a tenant.
func FilePath(dir, tenant, locale string, c Codec) string {
	if tenant != "" {
		dir = filepath.Join(dir, tenant)
	}
	return filepath.Join(dir, locale+"."+c.Extension())
}

// AtomicWriteFile writes a temp file in the same directory, fsyncs, and
// renames: a reader sees the old version or the new one, never a partial write.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = tmp.Close(); _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if d, err := os.Open(dir); err == nil { // directory fsync: best effort (not available on Windows)
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// Exporter writes the database out as locale files.
type Exporter struct {
	Store    Store
	Dir      string
	Codec    Codec       // defaults to JSON
	FileMode os.FileMode // defaults to 0o644
	// Prune deletes files for locales that no longer exist in the Store
	// (only files with the codec extension whose name is a locale).
	Prune bool
	// GroupFiles writes dir/<locale>/<group>.json. The first key segment is
	// the file name and is not repeated inside the file, so api.not_found
	// becomes api.json with the key not_found. A key with no dot stays in
	// <locale>.json. Off by default: one file per locale.
	GroupFiles bool
}

// ExportedFile describes a file that was written (or that was already up to date).
type ExportedFile struct {
	Path     string `json:"path"`
	Tenant   string `json:"tenant,omitempty"`
	Locale   string `json:"locale"`
	Messages int    `json:"messages"`
	Changed  bool   `json:"changed"` // false when the content was already identical and was not rewritten
}

func (e *Exporter) codec() Codec {
	if e.Codec == nil {
		return JSON
	}
	return e.Codec
}

// Export writes one file per locale of the tenant.
func (e *Exporter) Export(ctx context.Context, tenant string) ([]ExportedFile, error) {
	if e.Store == nil || e.Dir == "" {
		return nil, fmt.Errorf("habla: Exporter needs Store and Dir")
	}
	if err := ValidateTenant(tenant); err != nil {
		return nil, err
	}
	msgs, err := e.Store.List(ctx, Filter{Tenant: tenant})
	if err != nil {
		return nil, err
	}
	byLocale := map[string][]Message{}
	for _, m := range msgs {
		byLocale[m.Locale] = append(byLocale[m.Locale], m)
	}
	perm := e.FileMode
	if perm == 0 {
		perm = 0o644
	}
	c := e.codec()
	if e.GroupFiles {
		return e.exportGroups(tenant, byLocale, perm, c)
	}
	var out []ExportedFile
	keep := map[string]bool{}
	for loc, group := range byLocale {
		data, err := Render(group, c)
		if err != nil {
			return nil, fmt.Errorf("render %s: %w", loc, err)
		}
		path := FilePath(e.Dir, tenant, loc, c)
		keep[filepath.Base(path)] = true
		changed := true
		if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
			changed = false
		}
		if changed {
			if err := AtomicWriteFile(path, data, perm); err != nil {
				return nil, err
			}
		}
		out = append(out, ExportedFile{Path: path, Tenant: tenant, Locale: loc, Messages: len(group), Changed: changed})
	}
	if e.Prune {
		dir := e.Dir
		if tenant != "" {
			dir = filepath.Join(dir, tenant)
		}
		if err := pruneDir(dir, c, keep); err != nil {
			return out, err
		}
	}
	sortExported(out)
	return out, nil
}

// ExportAll exports every tenant (including the global one).
func (e *Exporter) ExportAll(ctx context.Context) ([]ExportedFile, error) {
	tenants, err := e.Store.Tenants(ctx)
	if err != nil {
		return nil, err
	}
	var all []ExportedFile
	for _, t := range tenants {
		files, err := e.Export(ctx, t)
		if err != nil {
			return all, err
		}
		all = append(all, files...)
	}
	return all, nil
}

func (e *Exporter) exportGroups(tenant string, byLocale map[string][]Message, perm os.FileMode, c Codec) ([]ExportedFile, error) {
	base := e.Dir
	if tenant != "" {
		base = filepath.Join(base, tenant)
	}
	type bucket struct {
		locale, group string
		msgs          []Message
	}
	var order []string
	buckets := map[string]*bucket{}
	for loc, group := range byLocale {
		for _, m := range group {
			name, rest, ok := strings.Cut(m.Key, ".")
			if !ok || validGroup(name) != nil {
				name, rest = "", m.Key
			} else {
				m.Key = rest
			}
			id := loc + "\x00" + name
			b := buckets[id]
			if b == nil {
				b = &bucket{locale: loc, group: name}
				buckets[id] = b
				order = append(order, id)
			}
			b.msgs = append(b.msgs, m)
		}
	}
	var out []ExportedFile
	keep := map[string]bool{}
	for _, id := range order {
		b := buckets[id]
		data, err := Render(b.msgs, c)
		if err != nil {
			return nil, fmt.Errorf("render %s: %w", b.locale, err)
		}
		path := FilePath(e.Dir, tenant, b.locale, c)
		rel := filepath.Base(path)
		if b.group != "" {
			path = filepath.Join(base, b.locale, b.group+"."+c.Extension())
			rel = filepath.Join(b.locale, b.group+"."+c.Extension())
		}
		keep[rel] = true
		changed := true
		if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
			changed = false
		}
		if changed {
			if err := AtomicWriteFile(path, data, perm); err != nil {
				return nil, err
			}
		}
		out = append(out, ExportedFile{Path: path, Tenant: tenant, Locale: b.locale, Messages: len(b.msgs), Changed: changed})
	}
	if e.Prune {
		if err := pruneGroups(base, c, keep); err != nil {
			return out, err
		}
	}
	sortExported(out)
	return out, nil
}

func pruneGroups(dir string, c Codec, keep map[string]bool) error {
	if err := pruneDir(dir, c, keep); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	for _, en := range entries {
		if !en.IsDir() {
			continue
		}
		if _, err := CanonicalLocale(en.Name()); err != nil {
			continue
		}
		sub := map[string]bool{}
		prefix := en.Name() + string(filepath.Separator)
		for rel := range keep {
			if strings.HasPrefix(rel, prefix) {
				sub[strings.TrimPrefix(rel, prefix)] = true
			}
		}
		if err := pruneGroupFiles(filepath.Join(dir, en.Name()), c, sub); err != nil {
			return err
		}
	}
	return nil
}

func pruneGroupFiles(dir string, c Codec, keep map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	suffix := "." + c.Extension()
	for _, en := range entries {
		name := en.Name()
		if en.IsDir() || !strings.HasSuffix(name, suffix) || keep[name] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func pruneDir(dir string, c Codec, keep map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	suffix := "." + c.Extension()
	for _, en := range entries {
		name := en.Name()
		if en.IsDir() || !strings.HasSuffix(name, suffix) || keep[name] {
			continue
		}
		if _, err := CanonicalLocale(strings.TrimSuffix(name, suffix)); err != nil {
			continue // does not look like a locale file: leave it alone
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func sortExported(f []ExportedFile) {
	for i := 1; i < len(f); i++ {
		for j := i; j > 0 && f[j].Locale < f[j-1].Locale; j-- {
			f[j], f[j-1] = f[j-1], f[j]
		}
	}
}

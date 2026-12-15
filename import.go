package habla

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// ImportOptions configures importing files into the Store.
type ImportOptions struct {
	// Overwrite replaces keys that already exist. When false, the database
	// values are kept (useful for seeding without clobbering edits).
	Overwrite bool
	// Codecs are the accepted formats; JSON only by default.
	Codecs []Codec
	// Locale forces the language. The file name is then only the format.
	// ImportDir sets it when the file lives in a directory named by the locale.
	Locale string
	// Prefix is prepended to every key ("api" turns not_found into api.not_found).
	// The file stem is the prefix for files inside a locale directory.
	Prefix string
}

// ImportResult summarizes what happened.
type ImportResult struct {
	Files   int `json:"files"`
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

func (r *ImportResult) add(o ImportResult) {
	r.Files += o.Files
	r.Created += o.Created
	r.Updated += o.Updated
	r.Skipped += o.Skipped
}

func unmarshalFuncs(codecs []Codec) map[string]i18n.UnmarshalFunc {
	if len(codecs) == 0 {
		codecs = []Codec{JSON}
	}
	m := make(map[string]i18n.UnmarshalFunc, len(codecs))
	for _, c := range codecs {
		m[c.Extension()] = c.Unmarshal
	}
	return m
}

// ImportBytes reads the contents of a go-i18n file. name picks the format
// and the language the same way go-i18n does: "es.json", "active.es-CO.toml"...
// It uses i18n.ParseMessageFileBytes, so it accepts everything go-i18n accepts
// (nested keys flattened with ".", v1 format, and so on).
func ImportBytes(ctx context.Context, st Store, tenant, name string, data []byte, opt ImportOptions) (ImportResult, error) {
	res := ImportResult{Files: 1}
	if err := ValidateTenant(tenant); err != nil {
		return res, err
	}
	prepared, err := prepareImport(name, data)
	if err != nil {
		return res, err
	}
	parseName := name
	if opt.Locale != "" {
		loc, err := CanonicalLocale(opt.Locale)
		if err != nil {
			return res, err
		}
		opt.Locale = loc
		parseName = loc + filepath.Ext(name)
	}
	if opt.Prefix != "" {
		if err := validGroup(opt.Prefix); err != nil {
			return res, err
		}
	}
	mf, err := i18n.ParseMessageFileBytes(prepared, parseName, unmarshalFuncs(opt.Codecs))
	if err != nil {
		return res, invalidf("%s: %v", name, err)
	}
	locale := opt.Locale
	if locale == "" {
		locale, err = CanonicalLocale(mf.Tag.String())
		if err != nil {
			return res, invalidf("%s: cannot infer locale from file name", name)
		}
	}
	existing, err := st.List(ctx, Filter{Tenant: tenant, Locale: locale})
	if err != nil {
		return res, err
	}
	have := make(map[string]bool, len(existing))
	for _, m := range existing {
		have[m.Key] = true
	}
	var batch []Message
	for _, im := range mf.Messages {
		m := FromI18n(tenant, locale, im)
		if opt.Prefix != "" {
			m.Key = opt.Prefix + "." + m.Key
		}
		switch {
		case have[m.Key] && !opt.Overwrite:
			res.Skipped++
			continue
		case have[m.Key]:
			res.Updated++
		default:
			res.Created++
		}
		batch = append(batch, m)
	}
	if len(batch) == 0 {
		return res, nil
	}
	return res, st.Upsert(ctx, batch...)
}

// ImportDir imports locale files in dir.
//
// A file en.json is the whole locale. A directory whose name is a locale
// (en/api.json, en/validations.json) is one group per file: the file stem
// is prepended to every key, so api.json's not_found is stored as
// api.not_found. Directories that are not locales are left alone (a tenant
// folder is loaded by the caller, with that tenant).
func ImportDir(ctx context.Context, st Store, dir, tenant string, opt ImportOptions) (ImportResult, error) {
	var total ImportResult
	entries, err := os.ReadDir(dir)
	if err != nil {
		return total, err
	}
	codecs := opt.Codecs
	if len(codecs) == 0 {
		codecs = []Codec{JSON}
	}
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".") {
			continue
		}
		if en.IsDir() {
			loc, err := CanonicalLocale(en.Name())
			if err != nil {
				continue
			}
			r, err := importGroups(ctx, st, filepath.Join(dir, en.Name()), tenant, loc, opt)
			total.add(r)
			if err != nil {
				return total, err
			}
			continue
		}
		ext := strings.TrimPrefix(filepath.Ext(en.Name()), ".")
		ok := false
		for _, c := range codecs {
			ok = ok || c.Extension() == ext
		}
		if !ok {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, en.Name()))
		if err != nil {
			return total, err
		}
		r, err := ImportBytes(ctx, st, tenant, en.Name(), data, opt)
		total.add(r)
		if err != nil {
			return total, fmt.Errorf("import %s: %w", en.Name(), err)
		}
	}
	return total, nil
}

func importGroups(ctx context.Context, st Store, dir, tenant, locale string, opt ImportOptions) (ImportResult, error) {
	var total ImportResult
	entries, err := os.ReadDir(dir)
	if err != nil {
		return total, err
	}
	codecs := opt.Codecs
	if len(codecs) == 0 {
		codecs = []Codec{JSON}
	}
	for _, en := range entries {
		if en.IsDir() || strings.HasPrefix(en.Name(), ".") {
			continue
		}
		ext := strings.TrimPrefix(filepath.Ext(en.Name()), ".")
		ok := false
		for _, c := range codecs {
			ok = ok || c.Extension() == ext
		}
		if !ok {
			continue
		}
		stem := strings.TrimSuffix(en.Name(), filepath.Ext(en.Name()))
		data, err := os.ReadFile(filepath.Join(dir, en.Name()))
		if err != nil {
			return total, err
		}
		groupOpt := opt
		groupOpt.Locale = locale
		groupOpt.Prefix = stem
		r, err := ImportBytes(ctx, st, tenant, en.Name(), data, groupOpt)
		total.add(r)
		if err != nil {
			return total, fmt.Errorf("import %s: %w", filepath.Join(filepath.Base(dir), en.Name()), err)
		}
	}
	return total, nil
}

func validGroup(s string) error {
	if s == "" || strings.ContainsAny(s, `/\`) || s == "." || s == ".." {
		return invalidf("invalid group %q", s)
	}
	return nil
}

// prepareImport flattens a JSON object only when a reserved message field
// (id, description, hash, leftdelim, rightdelim, zero, one, two, few, many,
// other, translation) is a string sitting next to an ordinary key.
// go-i18n would treat that object as a message and reject the other key.
// A reserved key whose value is an object is an ordinary path. An object
// made only of reserved string fields stays one message. A list of strings
// becomes indexed keys (features.0, features.1): go-i18n has no array value.
func prepareImport(name string, data []byte) ([]byte, error) {
	if !strings.EqualFold(filepath.Ext(name), ".json") {
		return data, nil
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return data, nil
	}
	flat := map[string]any{}
	if err := placeImport("", doc, flat); err != nil {
		return nil, err
	}
	out, err := json.Marshal(flat)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func placeImport(prefix string, doc map[string]any, out map[string]any) error {
	for k, v := range doc {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch n := v.(type) {
		case string:
			out[key] = n
		case map[string]any:
			if isMessageObject(n) {
				out[key] = n
				continue
			}
			if err := placeImport(key, n, out); err != nil {
				return err
			}
		case []any:
			if err := placeList(key, n, out); err != nil {
				return err
			}
		default:
			return invalidf("message %q: value must be a string, object, or list of strings", key)
		}
	}
	return nil
}

func placeList(prefix string, items []any, out map[string]any) error {
	for i, item := range items {
		key := prefix + "." + strconv.Itoa(i)
		text, ok := item.(string)
		if !ok {
			return invalidf("message %q: list items must be strings", key)
		}
		out[key] = text
	}
	return nil
}

func isMessageObject(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}
	for k, v := range m {
		if !reservedFileKeys[strings.ToLower(k)] {
			return false
		}
		if _, ok := v.(string); !ok {
			return false
		}
	}
	return true
}

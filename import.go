package habla

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
	mf, err := i18n.ParseMessageFileBytes(data, name, unmarshalFuncs(opt.Codecs))
	if err != nil {
		return res, invalidf("%s: %v", name, err)
	}
	locale, err := CanonicalLocale(mf.Tag.String())
	if err != nil {
		return res, invalidf("%s: cannot infer locale from file name", name)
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

// ImportDir imports every file in the directory (no recursion) whose
// extension matches a codec.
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

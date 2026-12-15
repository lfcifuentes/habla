package habla

import (
	"context"
	"fmt"
	"sort"
	"strings"
	texttemplate "text/template"
	"text/template/parse"
)

// MissingKeys are the base-locale keys absent from one other locale.
type MissingKeys struct {
	Locale string   `json:"locale"`
	Keys   []string `json:"keys"`
}

// VarMismatch is a key that exists in the base and in another locale, but
// the template variables differ. Missing are names used in the base and
// absent from the translation. Extra are names used only in the translation.
type VarMismatch struct {
	Locale  string   `json:"locale"`
	Key     string   `json:"key"`
	Missing []string `json:"missing,omitempty"`
	Extra   []string `json:"extra,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// Report compares every locale of a tenant with a base locale.
// Messages are the ones a reader would see: global rows, with that tenant's
// overrides on top. Variables are collected from every plural form of a message.
type Report struct {
	Base      string        `json:"base"`
	Missing   []MissingKeys `json:"missing"`
	Variables []VarMismatch `json:"variables"`
}

// Status builds a Report. base is required and must already contain messages.
func Status(ctx context.Context, st Store, tenant, base string) (Report, error) {
	var zero Report
	if st == nil {
		return zero, fmt.Errorf("habla: Store is required")
	}
	if err := ValidateTenant(tenant); err != nil {
		return zero, err
	}
	loc, err := CanonicalLocale(base)
	if err != nil {
		return zero, err
	}
	byLocale, err := mergedLocales(ctx, st, tenant)
	if err != nil {
		return zero, err
	}
	baseMsgs := byLocale[loc]
	if len(baseMsgs) == 0 {
		return zero, invalidf("base locale %q has no messages", loc)
	}
	report := Report{Base: loc, Missing: []MissingKeys{}, Variables: []VarMismatch{}}
	locales := make([]string, 0, len(byLocale))
	for l := range byLocale {
		if l != loc {
			locales = append(locales, l)
		}
	}
	sort.Strings(locales)
	baseVars := map[string]map[string]struct{}{}
	for key, m := range baseMsgs {
		names, err := messageVars(m)
		if err != nil {
			report.Variables = append(report.Variables, VarMismatch{Locale: loc, Key: key, Error: err.Error()})
			continue
		}
		baseVars[key] = names
	}
	for _, l := range locales {
		msgs := byLocale[l]
		var missing []string
		for key := range baseMsgs {
			if _, ok := msgs[key]; !ok {
				missing = append(missing, key)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			report.Missing = append(report.Missing, MissingKeys{Locale: l, Keys: missing})
		}
		var mismatches []VarMismatch
		for key, m := range msgs {
			want, ok := baseVars[key]
			if !ok {
				continue
			}
			got, err := messageVars(m)
			if err != nil {
				mismatches = append(mismatches, VarMismatch{Locale: l, Key: key, Error: err.Error()})
				continue
			}
			miss, extra := diffVars(want, got)
			if len(miss) == 0 && len(extra) == 0 {
				continue
			}
			mismatches = append(mismatches, VarMismatch{Locale: l, Key: key, Missing: miss, Extra: extra})
		}
		sort.Slice(mismatches, func(i, j int) bool { return mismatches[i].Key < mismatches[j].Key })
		report.Variables = append(report.Variables, mismatches...)
	}
	sort.Slice(report.Variables, func(i, j int) bool {
		if report.Variables[i].Locale != report.Variables[j].Locale {
			return report.Variables[i].Locale < report.Variables[j].Locale
		}
		return report.Variables[i].Key < report.Variables[j].Key
	})
	return report, nil
}

func mergedLocales(ctx context.Context, st Store, tenant string) (map[string]map[string]Message, error) {
	scopes := []string{""}
	if tenant != "" {
		scopes = append(scopes, tenant)
	}
	out := map[string]map[string]Message{}
	for _, scope := range scopes {
		msgs, err := st.List(ctx, Filter{Tenant: scope})
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			if out[m.Locale] == nil {
				out[m.Locale] = map[string]Message{}
			}
			out[m.Locale][m.Key] = m
		}
	}
	return out, nil
}

func messageVars(m Message) (map[string]struct{}, error) {
	set := map[string]struct{}{}
	for _, f := range m.forms() {
		if f.text == "" {
			continue
		}
		t, err := texttemplate.New(m.Key).Parse(f.text)
		if err != nil {
			return nil, fmt.Errorf("form %s: %w", f.name, err)
		}
		walkVars(t.Root, set)
	}
	return set, nil
}

func walkVars(n parse.Node, set map[string]struct{}) {
	if n == nil {
		return
	}
	switch x := n.(type) {
	case *parse.ListNode:
		for _, c := range x.Nodes {
			walkVars(c, set)
		}
	case *parse.ActionNode:
		walkVars(x.Pipe, set)
	case *parse.PipeNode:
		for _, c := range x.Cmds {
			walkVars(c, set)
		}
		for _, d := range x.Decl {
			walkVars(d, set)
		}
	case *parse.CommandNode:
		for _, a := range x.Args {
			walkVars(a, set)
		}
	case *parse.IfNode:
		walkVars(x.Pipe, set)
		walkVars(x.List, set)
		walkVars(x.ElseList, set)
	case *parse.RangeNode:
		walkVars(x.Pipe, set)
		walkVars(x.List, set)
		walkVars(x.ElseList, set)
	case *parse.WithNode:
		walkVars(x.Pipe, set)
		walkVars(x.List, set)
		walkVars(x.ElseList, set)
	case *parse.TemplateNode:
		walkVars(x.Pipe, set)
	case *parse.FieldNode:
		if len(x.Ident) > 0 {
			set[strings.Join(x.Ident, ".")] = struct{}{}
		}
	case *parse.ChainNode:
		walkVars(x.Node, set)
	}
}

func diffVars(base, other map[string]struct{}) (missing, extra []string) {
	for name := range base {
		if _, ok := other[name]; !ok {
			missing = append(missing, name)
		}
	}
	for name := range other {
		if _, ok := base[name]; !ok {
			extra = append(extra, name)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return missing, extra
}

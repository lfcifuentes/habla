package httpapi_test

import "github.com/nicksnyder/go-i18n/v2/i18n"

func localizeCfg(id string, count int) *i18n.LocalizeConfig {
	return &i18n.LocalizeConfig{MessageID: id, PluralCount: count, TemplateData: map[string]any{"Count": count}}
}

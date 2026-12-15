// Package yamlcodec provides the YAML format (es.yaml) for Exporter and Import.
package yamlcodec

import (
	"go.yaml.in/yaml/v3"

	"github.com/lfcifuentes/habla"
)

type codec struct{}

// Codec is the YAML codec. It uses the same YAML module as go-i18n v2.7.0.
var Codec habla.Codec = codec{}

func (codec) Extension() string               { return "yaml" }
func (codec) Marshal(v any) ([]byte, error)   { return yaml.Marshal(v) }
func (codec) Unmarshal(b []byte, v any) error { return yaml.Unmarshal(b, v) }

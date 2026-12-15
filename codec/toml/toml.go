// Package tomlcodec provides the TOML format (es.toml) for Exporter and Import.
package tomlcodec

import (
	"bytes"

	"github.com/BurntSushi/toml"

	"github.com/lfcifuentes/habla"
)

type codec struct{}

// Codec is the TOML codec.
var Codec habla.Codec = codec{}

func (codec) Extension() string { return "toml" }

func (codec) Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (codec) Unmarshal(b []byte, v any) error { return toml.Unmarshal(b, v) }

package habla

import (
	"bytes"
	"encoding/json"
)

// Codec serializes one locale file document. go-i18n picks the format from
// the file extension (es.json, es.yaml, es.toml). JSON is built in; YAML and
// TOML live in codec/yaml and codec/toml so you do not pull those
// dependencies unless you use them.
type Codec interface {
	Extension() string // no dot: "json"
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, v any) error
}

type jsonCodec struct{}

// JSON is the default codec.
var JSON Codec = jsonCodec{}

func (jsonCodec) Extension() string { return "json" }

func (jsonCodec) Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // do not turn < > & into \u003c: texts may contain HTML
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (jsonCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

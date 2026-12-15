package tomlcodec_test

import (
	"testing"

	tomlcodec "github.com/lfcifuentes/habla/codec/toml"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestRoundTrip(t *testing.T) { storetest.CodecRoundTrip(t, tomlcodec.Codec) }

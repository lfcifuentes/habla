package yamlcodec_test

import (
	"testing"

	yamlcodec "github.com/lfcifuentes/habla/codec/yaml"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestRoundTrip(t *testing.T) { storetest.CodecRoundTrip(t, yamlcodec.Codec) }

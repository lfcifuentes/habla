package memstore_test

import (
	"testing"

	"github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) habla.Store { return memstore.New() })
}

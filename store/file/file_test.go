package filestore_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/lfcifuentes/habla"
	filestore "github.com/lfcifuentes/habla/store/file"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) habla.Store {
		s, err := filestore.New(context.Background(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return s
	})
}

func TestPersistsToDiskAndReloads(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, _ := filestore.New(ctx, dir)
	if err := s.Upsert(ctx,
		habla.Message{Locale: "es", Key: "a", Other: "A"},
		habla.Message{Tenant: "acme", Locale: "es", Key: "a", Other: "A acme"},
	); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"es.json", "acme/es.json"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("expected %s on disk: %v", p, err)
		}
	}
	// another process (or a person) opens the same folder
	s2, err := filestore.New(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s2.Get(ctx, habla.Ref{Tenant: "acme", Locale: "es", Key: "a"})
	if err != nil || m.Other != "A acme" {
		t.Fatalf("reopened: %+v %v", m, err)
	}
	// hand edit + Refresh
	if err := os.WriteFile(filepath.Join(dir, "es.json"), []byte(`{"a": "A editado a mano", "b": "B"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s2.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if m, _ := s2.Get(ctx, habla.Ref{Locale: "es", Key: "b"}); m.Other != "B" {
		t.Errorf("Refresh did not pick up manual edit: %+v", m)
	}
	// deleting a whole locale removes the file
	_ = s2.Delete(ctx, habla.Ref{Tenant: "acme", Locale: "es", Key: "a"})
	if _, err := os.Stat(filepath.Join(dir, "acme", "es.json")); !os.IsNotExist(err) {
		t.Error("empty locale file should be removed")
	}
}

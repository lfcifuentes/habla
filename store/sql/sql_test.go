package sqlstore_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/glebarez/go-sqlite" // registers the "sqlite" driver (pure Go)

	"github.com/lfcifuentes/habla"
	sqlstore "github.com/lfcifuentes/habla/store/sql"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) habla.Store {
		db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "t.db"))
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		s, err := sqlstore.New(db, sqlstore.SQLite)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Migrate(context.Background()); err != nil {
			t.Fatal(err)
		}
		return s
	})
}

func TestRejectsUnsafeTableName(t *testing.T) {
	if _, err := sqlstore.New(nil, sqlstore.Postgres, sqlstore.WithTable("x; DROP TABLE users")); err == nil {
		t.Error("table name must be validated")
	}
}

func TestPostgresDDL(t *testing.T) {
	ddl := sqlstore.DDL(sqlstore.Postgres, "i18n_messages")
	for _, want := range []string{"TIMESTAMPTZ", "PRIMARY KEY (tenant, locale, msg_key)", "now()"} {
		if !strings.Contains(ddl, want) {
			t.Errorf("DDL missing %q", want)
		}
	}
}

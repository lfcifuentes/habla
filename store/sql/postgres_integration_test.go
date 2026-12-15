//go:build integration

package sqlstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // driver "pgx"

	"github.com/lfcifuentes/habla"
	sqlstore "github.com/lfcifuentes/habla/store/sql"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestContractPostgres(t *testing.T) {
	dsn := os.Getenv("HABLA_PG_DSN")
	if dsn == "" {
		t.Skip("HABLA_PG_DSN not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	storetest.Run(t, func(t *testing.T) habla.Store {
		table := fmt.Sprintf("i18n_sql_%d", time.Now().UnixNano())
		s, err := sqlstore.New(db, sqlstore.Postgres, sqlstore.WithTable(table))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Migrate(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = db.Exec("DROP TABLE " + table) })
		return s
	})
}

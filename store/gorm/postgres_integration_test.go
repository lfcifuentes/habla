//go:build integration

package gormstore_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/lfcifuentes/habla"
	gormstore "github.com/lfcifuentes/habla/store/gorm"
	"github.com/lfcifuentes/habla/store/storetest"
)

// Runs the same contract suite against a real PostgreSQL:
//
//	HABLA_PG_DSN="postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable" go test -tags integration ./...
func TestContractPostgres(t *testing.T) {
	dsn := os.Getenv("HABLA_PG_DSN")
	if dsn == "" {
		t.Skip("HABLA_PG_DSN not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	storetest.Run(t, func(t *testing.T) habla.Store {
		table := fmt.Sprintf("i18n_t_%d", time.Now().UnixNano())
		s := gormstore.New(db, gormstore.WithTable(table))
		if err := s.AutoMigrate(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DROP TABLE " + strings.ToLower(table)) })
		return s
	})
}

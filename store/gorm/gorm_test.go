package gormstore_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite" // pure Go SQLite, no CGO
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/lfcifuentes/habla"
	gormstore "github.com/lfcifuentes/habla/store/gorm"
	"github.com/lfcifuentes/habla/store/storetest"
)

func open(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "t.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) habla.Store {
		s := gormstore.New(open(t))
		if err := s.AutoMigrate(context.Background()); err != nil {
			t.Fatal(err)
		}
		return s
	})
}

func TestCustomTable(t *testing.T) {
	s := gormstore.New(open(t), gormstore.WithTable("traducciones"))
	ctx := context.Background()
	if err := s.AutoMigrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Upsert(ctx, habla.Message{Locale: "es", Key: "k", Other: "v"}); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Get(ctx, habla.Ref{Locale: "es", Key: "k"}); err != nil || m.Other != "v" {
		t.Fatalf("%+v %v", m, err)
	}
}

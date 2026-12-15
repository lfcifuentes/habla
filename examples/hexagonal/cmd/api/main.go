// Runnable example: Gin + GORM + habla with a hexagonal layout.
//
//	DATABASE_URL=postgres://user:pass@localhost:5432/app?sslmode=disable go run ./examples/hexagonal/cmd/api
//
// Without DATABASE_URL it uses a local SQLite file (./example.db).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/glebarez/sqlite"
	"golang.org/x/text/language"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/examples/hexagonal/internal/adapter/httpin"
	i18nadapter "github.com/lfcifuentes/habla/examples/hexagonal/internal/adapter/i18n"
	"github.com/lfcifuentes/habla/examples/hexagonal/internal/app"
	"github.com/lfcifuentes/habla/httpapi"
	gormstore "github.com/lfcifuentes/habla/store/gorm"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// 1. Database
	var dial gorm.Dialector = sqlite.Open("example.db")
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		dial = postgres.Open(dsn)
	}
	db, err := gorm.Open(dial, &gorm.Config{})
	if err != nil {
		log.Error("db", "err", err)
		os.Exit(1)
	}

	// 2. Store + migration (in production: your versioned migration using the guide's SQL)
	store := gormstore.New(db)
	if err := store.AutoMigrate(ctx); err != nil {
		log.Error("migrate", "err", err)
		os.Exit(1)
	}

	// 3. Seed: files -> database, only when the database is empty
	if existing, _ := store.List(ctx, habla.Filter{Limit: 1}); len(existing) == 0 {
		if res, err := habla.ImportDir(ctx, store, "locales", "", habla.ImportOptions{}); err == nil {
			log.Info("seeded from files", "result", res)
		}
	}

	// 4. Manager pool (one per agency) with automatic reload across replicas
	pool := habla.NewPool(habla.Options{Store: store, DefaultLanguage: language.Spanish})
	go pool.Watch(ctx, 5*time.Second, func(err error) { log.Error("i18n watch", "err", err) })

	// 5. Admin service: DB -> in-memory bundle -> files
	svc := httpapi.NewService(httpapi.Config{
		Store:      store,
		Reload:     pool.Reload,
		Exporter:   &habla.Exporter{Store: store, Dir: "locales-out", Prune: true},
		AutoReload: true,
	})

	// 6. Use case + adapters
	welcome := app.NewWelcome(i18nadapter.New(pool, log))
	router := httpin.NewRouter(welcome, svc)

	go func() { <-ctx.Done(); os.Exit(0) }()
	log.Info("listening on :8080")
	if err := router.Run(":8080"); err != nil {
		log.Error("server", "err", err)
	}
}

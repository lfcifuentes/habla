# habla

<p align="center">
  <img src="_logo/image.png" alt="habla logo: a Gopher with speech bubbles showing H and は" width="220">
</p>

<p align="center"><sub>Gopher original design by Renée French, <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>.</sub></p>

Database-backed translations for [go-i18n v2](https://github.com/nicksnyder/go-i18n): keep messages in a database, manage them through an HTTP API, hot-reload the `*i18n.Bundle`, and export them as the `locales/{lang}.json|yaml|toml` files that go-i18n already loads.

It is a **companion library, not a fork**. It depends on go-i18n and only uses its public API (`Bundle.AddMessages`, `i18n.ParseMessageFileBytes`, `i18n.Message`). Anything that works with go-i18n keeps working.

```text
 DB (Store) ──► Manager  ──► *i18n.Bundle            hot reload, goroutine-safe
 DB (Store) ──► Exporter ──► locales/es-CO.json       atomic writes, stable key order
 locales/*  ──► Import   ──► DB (Store)               seed or round-trip
 DB (Store) ◄── httpapi  ◄── your admin UI / scripts  net/http and Gin
```

## Features

- **Store port** (`List/Get/Upsert/Delete/Locales/Tenants`) with all CLDR plural forms (`zero/one/two/few/many/other`), description and hash.
- **Adapters in separate packages**: `store/gorm` (GORM v2), `store/sql` (database/sql: PostgreSQL, SQLite), `store/file` (a folder of locale files), `store/memory`. A shared contract suite, `store/storetest`, lets you test your own adapter.
- **Manager**: builds a *new* bundle from the store and publishes it with an `atomic.Pointer`. Readers take no lock, and a failed reload keeps the previous bundle. `Watch` polls an optional `Versioner` so several replicas converge.
- **Exporter / importer**: JSON built in; YAML and TOML in `codec/yaml` and `codec/toml`. Files are written atomically (temp file + fsync + rename) and are not rewritten when nothing changed.
- **HTTP**: a framework-free `httpapi.Service`, a `net/http` handler, and a Gin adapter (`httpapi/gin`). CRUD, bulk upsert, file preview, export, reload.
- **Optional multi-tenancy**: a `tenant` column. A tenant's messages are layered over the global ones, so a tenant only stores what it overrides.

## Install

```sh
go get github.com/lfcifuentes/habla@latest
```

Import only the packages you use. A program that imports the core (and `store/memory` or `httpapi`) does not download GORM or Gin. Those libraries are requirements of **this** module, because the adapters ship in the same module; they are not added to your `go.mod` unless you import `store/gorm` or `httpapi/gin`. Splitting them into their own modules is on the roadmap (see *Status*).

## Quick start

`db` is your `*gorm.DB`. `r` is your `*gin.Engine`. The default table is `i18n_messages`; pass `gormstore.WithTable("translations")` to use another name (the SQL migration in `migrations/` uses the default name).

```go
import (
	"context"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
	"gorm.io/gorm"

	"github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/httpapi"
	ginapi "github.com/lfcifuentes/habla/httpapi/gin"
	gormstore "github.com/lfcifuentes/habla/store/gorm"
)

func setup(ctx context.Context, db *gorm.DB, r *gin.Engine) {
	store := gormstore.New(db) // or gormstore.New(db, gormstore.WithTable("translations"))
	if err := store.AutoMigrate(ctx); err != nil {
		log.Fatal(err)
	}

	pool := habla.NewPool(habla.Options{Store: store, DefaultLanguage: language.Spanish})
	go pool.Watch(ctx, 5*time.Second, func(err error) { log.Println(err) })

	mgr, err := pool.For(ctx, "") // "" = global; "agency-7" = global + that tenant's overrides
	if err != nil {
		log.Fatal(err)
	}
	msg, err := mgr.Localize([]string{"es-CO"}, &i18n.LocalizeConfig{
		MessageID:    "welcome.title",
		TemplateData: map[string]any{"Name": "Luis"},
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Println(msg)

	svc := httpapi.NewService(httpapi.Config{
		Store:      store,
		Reload:     pool.Reload,
		Exporter:   &habla.Exporter{Store: store, Dir: "locales"},
		AutoReload: true,
	})
	// tenant comes from your auth, never from the body or the query string.
	ginapi.Register(r.Group("/admin/i18n", authMiddleware), svc, func(c *gin.Context) (string, error) {
		v, ok := c.Get("tenant")
		if !ok {
			return "", httpapi.ErrUnauthorized
		}
		return v.(string), nil
	})
}
```

`authMiddleware` is yours: it authenticates the caller and stores the tenant on the Gin context. A runnable program (Gin + GORM + PostgreSQL or SQLite, including that middleware stand-in) is in [`examples/hexagonal`](examples/hexagonal). The same service mounts on `net/http` with `httpapi.NewHandler`.

## HTTP API

| Method | Path | Purpose |
|---|---|---|
| GET | `/messages?locale=&prefix=&q=&limit=&offset=` | List / search |
| PUT | `/messages` | Bulk upsert (max 1000) |
| GET | `/locales` | Locales that have messages |
| GET / PUT / DELETE | `/locales/{locale}/messages/{key...}` | Read / upsert / delete one message |
| GET | `/files/{locale}.{ext}` | Preview the file that would be exported |
| POST | `/export` | Write the database to locale files |
| POST | `/reload` | Rebuild the in-memory bundle |
| GET | `/status?base=` | Keys missing from other locales, and template variables that differ |

**Authentication is yours.** Mount the routes behind your middleware and derive the tenant from the authenticated identity. The tenant is *never* read from the request body or query string.

`GET /status?base=es` compares that locale with the others of the same tenant. Global messages are included, and the tenant's rows override them. `missing` lists base keys absent from a locale. `variables` lists `{{.Name}}` names present in the base message and missing from the translation, plus names that appear only in the translation. Every plural form of a message counts.

## Public catalog

A separate read-only handler for the page or the client. It does not register the admin routes. The locale is read from the first source that has one: the path (`/es`), the query (`locale` or `lang`), the `X-Locale` header, then the first tag of `Accept-Language`. The path wins when several are present. `prefix=auth.` keeps keys that start with `auth.` `?nested=1` rebuilds dotted keys into the nested object a locale file uses, so `products.widget.description` is again `products` → `widget` → `description`. A dense index sequence (`features.0`, `features.1`) comes back as the array `features`. Without `nested`, those keys stay dotted. Pass `httpapi.CatalogNested()` to nest every request. A message that is only `other` is a string; one with plurals is an object of the forms that exist. The description and hash columns are left out. A key whose last segment is `description` is an ordinary message and comes back as text.

```go
h := httpapi.NewCatalogHandler(svc, tenantFromYourAuth)
mux.Handle("/i18n/", http.StripPrefix("/i18n", h))
mux.Handle("/i18n", http.StripPrefix("/i18n", h)) // ?locale= / ?lang= / Accept-Language
// Gin: ginapi.RegisterCatalog(r.Group("/i18n"), svc, tenantFromGin)
```

Responses send `ETag` (when the store implements `Versioner`), `Cache-Control: private, max-age=60`, and `CDN-Cache-Control: no-store`. `If-None-Match` answers `304`. A shared cache must not store this response: the tenant is not part of the URL, so the first caller's catalog would be reused for the next one.

The handler reads at most 2000 messages. Above that it returns 400; narrow the catalog with `?prefix=` or raise the cap. `?tenant=` is ignored. To stop the client from choosing the prefix, fix it on the server:

```go
httpapi.NewCatalogHandler(svc, tenantFromYourAuth, httpapi.CatalogPrefix("auth."))
```

When the front file has many top-level keys and only the API copy should stay off this route, exclude that prefix. The client cannot ask for it back. The cap applies after the exclusion.

```go
httpapi.NewCatalogHandler(svc, tenantFromYourAuth, httpapi.CatalogExclude("api."))
```

## Files and database

Locale files and the database are the same catalog. Seed the database from files, and write the files back out after edits.

Files to database. `Overwrite: false` keeps keys you already changed in the database. A JSON group that mixes `description` with ordinary keys (`name`, `title`, …) is flattened first, so `description` becomes part of the key. An object that only has message fields (`other`, `one`, `description`, …) stays a single message. A list of strings becomes indexed keys (`features.0`, `features.1`). go-i18n still receives one message per item. A list item that is not a string is rejected. `?nested=1` turns that index sequence back into an array.

```go
res, err := habla.ImportDir(ctx, store, "locales", "", habla.ImportOptions{Overwrite: false})
```

One file is `habla.ImportBytes`. The HTTP API does not import; the hexagonal example seeds `locales/` only when the table is empty.

Database to files. `Prune` deletes a locale file that no longer exists in the store. An unchanged file is not rewritten.

```go
files, err := habla.ExportAll(ctx, &habla.Exporter{Store: store, Dir: "locales", Prune: true})
```

Global messages go to `locales/es-CO.json`. A tenant goes to `locales/<tenant>/es-CO.json`. `POST /export` runs the same export. JSON is built in; pass `codec/yaml` or `codec/toml` in `ImportOptions.Codecs` and `Exporter.Codec` for the other formats.

A directory whose name is a locale holds one file per group. The file name is the first part of the key:

```
locales/en/api.json            →  api.not_found
locales/en/validations.json    →  validations.required
locales/es/api.json
```

`ImportDir` reads that layout and the single `es.json` file. A folder that is not a locale (`acme/`) is still a tenant, not a group. Write the split files back with `Exporter.GroupFiles`. A directory named like a locale cannot also be a tenant.

## File format

Exported files are plain go-i18n message files. A message with only `other` is written as a string; messages with plurals, a description or a hash are written as objects:

```json
{
  "auth.login": "Iniciar sesión",
  "cart.items": {
    "description": "Items in the cart",
    "one": "{{.Count}} ítem",
    "other": "{{.Count}} ítems"
  }
}
```

Importing uses go-i18n's own parser, so nested keys are flattened to `a.b` exactly as go-i18n does.

## How it differs from other options

This list comes from a manual search of GitHub and pkg.go.dev (December 2026) and may be incomplete.

- **[arthurkushman/intl](https://pkg.go.dev/github.com/arthurkushman/intl)** — DB-backed translations that call go-i18n; own two-table schema (source_message / message), last published in 2022 per pkg.go.dev. It does not manage files or HTTP.
- **[qor/i18n](https://github.com/qor/i18n)** — its own i18n system with a database backend; not built on go-i18n.
- **Translation management servers** (e.g. [parrot](https://github.com/anthonynsimon/parrot), [glossa](https://github.com/felixgeelhaar/glossa), [go-translation-api](https://github.com/toolani/go-translation-api)) — separate services with their own UIs. habla is a library you embed in your own app and keeps go-i18n as the runtime.
- **[gomnium locale](https://pkg.go.dev/github.com/gomnium/gomnium/locale/store/orm)** and **[epistemer/i18n](https://pkg.go.dev/github.com/epistemer/i18n)** — their own engines (not go-i18n).

## Status and limitations

- Pre-1.0: the API may change.
- Tested with go-i18n **v2.7.0**; SQLite (pure Go) in the default test run and PostgreSQL 17 via `-tags integration`. MySQL is not supported by `store/sql` (different upsert syntax) and untested with GORM.
- Custom template delimiters (`LeftDelim`/`RightDelim`) are not persisted.
- `Version()` is "row count + latest `updated_at`": it detects inserts, updates and nearly all deletes, but it is a cheap heuristic, not a checksum.
- Text search (`q=`) lower-cases ASCII only on SQLite.
- One Go module. This repo's `go.mod` lists GORM, Gin and the drivers. Your module does not, unless you import those packages. Splitting the adapters into their own modules is on the roadmap.

## Development

```sh
go build ./... && go vet ./... && go test -race ./...
# against a real PostgreSQL:
HABLA_PG_DSN="postgres://postgres@localhost:5432/postgres?sslmode=disable" go test -tags integration ./store/...
```

## License

MIT. See [LICENSE](LICENSE).

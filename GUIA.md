
# Librería complementaria para go-i18n v2: traducciones en base de datos, API y archivos físicos

> Guía práctica para construir y publicar **habla**.
> Para Luis Cifuentes. Todo el código de esta guía vive en `/workspace/go-i18n-store/` y **compila y pasa sus tests**; lo que no pude verificar está marcado con ⚠️.
>
> Ruta del módulo usada en todo el código: `github.com/lfcifuentes/habla`.

## Índice

1. [Qué vamos a construir (y por qué no es un fork)](#1-qué-vamos-a-construir-y-por-qué-no-es-un-fork)
2. [Estado del arte: ¿ya existe algo así?](#2-estado-del-arte-ya-existe-algo-así)
3. [Cómo funciona: DB → API → archivo](#3-cómo-funciona-db--api--archivo)
4. [Árbol del repositorio](#4-árbol-del-repositorio)
5. [Crear el módulo](#5-crear-el-módulo)
6. [El núcleo (paquete habla)](#6-el-núcleo-paquete-habla)
7. [Adaptadores de almacenamiento](#7-adaptadores-de-almacenamiento)
8. [Codecs YAML y TOML](#8-codecs-yaml-y-toml)
9. [API HTTP: net/http y Gin](#9-api-http-nethttp-y-gin)
10. [Modelo GORM y migración en Postgres](#10-modelo-gorm-y-migración-en-postgres)
11. [Integrarlo en una app Gin con arquitectura hexagonal](#11-integrarlo-en-una-app-gin-con-arquitectura-hexagonal)
12. [Endpoints de la API](#12-endpoints-de-la-api)
13. [Flujo de exportación y recarga en caliente](#13-flujo-de-exportación-y-recarga-en-caliente)
14. [Multi-tenancy (multi-agencia)](#14-multi-tenancy-multi-agencia)
15. [Seguridad](#15-seguridad)
16. [Tests](#16-tests)
17. [Cómo publicarlo](#17-cómo-publicarlo)
18. [Borrador de issue/discussion para go-i18n (en inglés)](#18-borrador-de-issuediscussion-para-go-i18n-en-inglés)
19. [Roadmap](#19-roadmap)
20. [Limitaciones y lo que NO verifiqué](#20-limitaciones-y-lo-que-no-verifiqué)
21. [Apéndice: código de los tests](#21-apéndice-código-de-los-tests)

---

## 1. Qué vamos a construir (y por qué no es un fork)

En Laravel tenías esto: las traducciones viven en una tabla, se administran por API y se **reflejan en un archivo físico** que el framework carga. Queremos lo mismo en Go, encima de [`nicksnyder/go-i18n` v2](https://github.com/nicksnyder/go-i18n):

```text
                 ┌──────────────► *i18n.Bundle   (Manager: recarga en caliente)
 Base de datos ──┤
   (Store)       └──────────────► locales/es-CO.json|yaml|toml   (Exporter: escritura atómica)
       ▲
       │  API HTTP (net/http o Gin): CRUD, lote, vista previa, exportar, recargar
       │  Importador: locales/*.json ──► base de datos (sembrar o ida y vuelta)
```

**Por qué companion library y no fork** (la decisión que ya acordamos):

| | Fork de go-i18n | Companion library |
|---|---|---|
| Mantenimiento | Heredas plurales CLDR, parser, plantillas… y debes sincronizar cada release | Solo usas su API pública; los plurales/CLDR/parser los mantiene su autor |
| Usuarios | Divide la comunidad en dos versiones | Cualquiera con go-i18n lo adopta sin migrar nada |
| Alcance | go-i18n carga y traduce mensajes; **no** los guarda ni administra | Es justo lo que falta: persistencia, administración y exportación |
| Compatibilidad | Cambian tipos y comportamiento | Los archivos exportados son archivos normales de go-i18n |

La librería **solo** usa esta API de go-i18n (verificada contra el código de v2.7.0, ver sección 2):

```go
i18n.NewBundle(defaultLanguage language.Tag) *i18n.Bundle
(*Bundle).AddMessages(tag language.Tag, messages ...*i18n.Message) error
i18n.ParseMessageFileBytes(buf []byte, path string, unmarshalFuncs map[string]i18n.UnmarshalFunc) (*i18n.MessageFile, error)
i18n.NewLocalizer(bundle *i18n.Bundle, langs ...string) *i18n.Localizer
type i18n.Message struct { ID, Hash, Description, LeftDelim, RightDelim, Zero, One, Two, Few, Many, Other string }
type i18n.UnmarshalFunc func(data []byte, v interface{}) error
```

---

## 2. Estado del arte: ¿ya existe algo así?

Búsqueda hecha el 14-dic-2026 en GitHub y pkg.go.dev (con un buscador web; **puede estar incompleta**).

**go-i18n v2: versión y API confirmadas**

- Última versión estable: **v2.7.0** (release del 27-oct-2026 según la página de releases de GitHub; `go list -m -versions` en esta caja también la lista como la última).
- El `go.mod` de go-i18n declara `go 1.26.0` → tu librería necesita Go ≥ 1.26.
- Novedad de v2.7.0: `i18n.ParseMessageBytes` / `Bundle.ParseMessageBytes` (parsear con etiqueta de idioma explícita; sirve para estructuras tipo `locales/en/translation.json`). Esta guía usa `ParseMessageFileBytes`, que existe desde antes.
- **Importante:** la documentación del propio tipo dice *"It is not goroutine safe to modify the bundle while Localizers are reading from it"*. Por eso el Manager nunca modifica un bundle publicado: construye uno nuevo y lo intercambia (sección 3 y 6.4).

**Lo que encontré**

| Proyecto | Qué es | Relación con go-i18n | Diferencia con esta librería |
|---|---|---|---|
| [arthurkushman/intl](https://pkg.go.dev/github.com/arthurkushman/intl) | Traducciones en BD (PostgreSQL, MySQL, MSSQL, SQLite, OCI), MIT | Usa go-i18n v2 para renderizar | Es lo más parecido. Esquema propio de dos tablas (`source_message`/`message`), última publicación en 2022 según pkg.go.dev, 0 importadores. No vi API HTTP, exportación a archivos ni hot reload |
| [qor/i18n](https://github.com/qor/i18n) | Sistema i18n propio con backend de BD y admin (ecosistema QOR) | No usa go-i18n | Motor aparte; no revisé su estado de mantenimiento |
| [epistemer/i18n](https://pkg.go.dev/github.com/epistemer/i18n) | Textos editables en runtime sobre bbolt (white-labeling) | No usa go-i18n | Motor propio, pre-v1 |
| [gomnium locale](https://pkg.go.dev/github.com/gomnium/gomnium/locale/store/orm) | Motor + store Postgres con flujo de revisión/publicación | No usa go-i18n | Motor propio, mucho más grande |
| [parrot](https://github.com/anthonynsimon/parrot), [glossa](https://github.com/felixgeelhaar/glossa), [go-translation-api](https://github.com/toolani/go-translation-api) | Plataformas/servidores de gestión de traducciones (REST, UI; glossa es multi-tenant) | No son una librería sobre go-i18n | Servicios separados; aquí embebes la librería en tu app y go-i18n sigue siendo el runtime |
| [gotrans](https://pkg.go.dev/github.com/ivan-gorbushko/gotrans) | Traducción de campos de entidades (contenido), no de textos de UI | — | Problema distinto |

**Conclusión honesta:** no encontré una librería mantenida que combine *go-i18n + store con adaptadores + exportación atómica a archivos + API HTTP + recarga en caliente + tenants*. Hay piezas sueltas (sobre todo `arthurkushman/intl` para el almacenamiento) y plataformas completas, pero no este hueco. Como la búsqueda no es exhaustiva, **antes de publicar repite la búsqueda** (pkg.go.dev: "go-i18n database", GitHub: "go-i18n gorm") y abre el issue de la sección 18: el mantenedor conoce mejor que nadie qué existe.

---

## 3. Cómo funciona: DB → API → archivo

Decisiones de diseño (todas cubiertas por tests):

1. **El bundle nunca se muta.** `Manager.Reload` construye un `*i18n.Bundle` **nuevo** completo, lo publica con `atomic.Pointer` y los lectores no toman locks. Si la recarga falla (BD caída, locale inválido) se sigue sirviendo el bundle anterior. (Test con `-race`: 8 goroutines traduciendo mientras se recarga 50 veces.)
2. **Un solo puerto de persistencia** (`Store`). Cada adaptador pasa la **misma batería de contrato** (`storetest`), así que cambiar de GORM a SQL puro (o a archivos) no cambia el comportamiento.
3. **La validación vive en el núcleo, no en cada adaptador:** `Prepare`/`Normalize` canonicaliza el locale (`es_co` → `es-CO`), exige la forma `other`, limita la clave a 255 bytes y restringe el tenant a `[A-Za-z0-9_-]{1,64}` (porque se usa como **nombre de carpeta** al exportar: evita path traversal).
4. **Los archivos exportados son archivos normales de go-i18n.** Un mensaje con solo `other` se escribe como string; con plurales/descripción/hash, como objeto. Las claves salen ordenadas y no se reescribe un archivo si el contenido no cambió (diffs limpios en git, sin tocar el mtime).
5. **Importar usa el parser de go-i18n** (`ParseMessageFileBytes`), así que acepta todo lo que él acepta: claves anidadas (se aplanan a `a.b`), formato v1, etc.
6. **Multi-tenancy opcional:** columna `tenant` (`""` = global). Un Manager de tenant monta los mensajes del tenant **encima** de los globales.

**Sobre la analogía con Laravel:** allí el archivo físico era lo que Laravel cargaba. Aquí el **Manager carga desde la base de datos** (más fresco, sin I/O de disco) y el archivo es un *artefacto*: sirve para versionar en git, respaldo, CDN/app móvil, o arrancar sin BD. Si prefieres que el runtime lea los archivos, usa `store/file` como Store o carga los archivos con el `LoadMessageFile` normal de go-i18n; ambos caminos funcionan.

---

## 4. Árbol del repositorio

```text
habla/                                  (/workspace/go-i18n-store)
├── go.mod / go.sum
├── LICENSE                                 MIT
├── README.md                               borrador en inglés
├── GUIA.md                                 esta guía
├── doc.go                                  documentación del paquete
├── message.go                              Message, Ref, validación
├── store.go                                interfaz Store, Versioner, Filter
├── codec.go                                interfaz Codec + JSON
├── manager.go                              Manager (hot reload) y Pool (un Manager por tenant)
├── export.go                               Render, AtomicWriteFile, Exporter
├── import.go                               ImportBytes, ImportDir
├── example_test.go · manager_test.go · export_test.go
├── codec/
│   ├── yaml/yaml.go (+ test)               formato YAML
│   └── toml/toml.go (+ test)               formato TOML
├── store/
│   ├── memory/memory.go (+ test)           Store en memoria
│   ├── file/file.go (+ test)               Store sobre carpeta de archivos
│   ├── gorm/gorm.go (+ tests)              Store GORM
│   ├── sql/sql.go (+ tests)                Store database/sql (Postgres, SQLite)
│   └── storetest/storetest.go              batería de contrato para cualquier Store
├── httpapi/
│   ├── service.go                          lógica de la API (sin framework)
│   ├── handler.go                          adaptador net/http
│   ├── handler_test.go · helpers_test.go
│   └── gin/gin.go (+ test)                 adaptador Gin
├── migrations/001_create_i18n_messages.{up,down}.sql
├── examples/hexagonal/                     app Gin + GORM de ejemplo
│   ├── cmd/api/main.go                     raíz de composición
│   ├── internal/domain/translator.go       puerto
│   ├── internal/app/welcome.go             caso de uso
│   ├── internal/adapter/i18n/translator.go adaptador de salida
│   ├── internal/adapter/httpin/router.go   adaptador de entrada (Gin)
│   └── locales/{es,en}.json                semilla
└── .github/workflows/ci.yml
```

> Los archivos `*_test.go` y `postgres_integration_test.go` están en el apéndice (sección 21).

---

## 5. Crear el módulo

```bash
mkdir habla && cd habla
go mod init github.com/lfcifuentes/habla
go mod edit -go=1.26.0                           # mínimo exigido por go-i18n v2.7.0

go get github.com/nicksnyder/go-i18n/v2@v2.7.0
go get gorm.io/gorm github.com/gin-gonic/gin
go get github.com/BurntSushi/toml go.yaml.in/yaml/v3
# solo para tests/ejemplo:
go get github.com/glebarez/sqlite github.com/glebarez/go-sqlite gorm.io/driver/postgres github.com/jackc/pgx/v5
```

> Tras copiar los archivos, ejecuta `go mod tidy`. Si usas otro nombre de módulo, reemplaza el placeholder en todos los imports:
>
> ```bash
> grep -rl 'github.com/lfcifuentes/habla' . | xargs sed -i 's#github.com/lfcifuentes/habla#github.com/TU-USUARIO/habla#g'
> # macOS (sed de BSD):  xargs sed -i '' 's#...#...#g'
> ```

Importante con `go.mod`: **deja `go 1.26.0`**. Si `go mod tidy` sube la directiva a la versión de tu toolchain (a mí me la subió a `1.27.3`), obligarías a todos tus usuarios a usar esa versión. Corrígelo con `go mod edit -go=1.26.0`.

---

## 6. El núcleo (paquete habla)

### 6.1 `message.go` — el tipo Message y la validación

`Message` es el equivalente persistible de `*i18n.Message`: añade `Tenant` y `Locale` y usa la `Key` como ID. `Normalize` valida y canonicaliza; `CheckTemplates` detecta plantillas rotas (`{{.Name`) **antes** de guardarlas.

**`message.go`**

```go
package habla

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	texttemplate "text/template"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

var (
	// ErrNotFound lo devuelven Get y Delete cuando la traducción no existe.
	ErrNotFound = errors.New("habla: message not found")
	// ErrInvalid envuelve cualquier error de validación de entrada.
	ErrInvalid = errors.New("habla: invalid input")
)

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Ref identifica una traducción: (tenant, locale, key).
// Tenant "" es el espacio global (el único si no usas multi-tenancy).
type Ref struct {
	Tenant string `json:"tenant,omitempty"`
	Locale string `json:"locale"`
	Key    string `json:"key"`
}

// Message es una traducción persistible. Es el equivalente "con tenant y
// locale" de *i18n.Message de go-i18n: mismas formas plurales CLDR.
type Message struct {
	Tenant      string    `json:"tenant,omitempty"`
	Locale      string    `json:"locale"`
	Key         string    `json:"key"`
	Description string    `json:"description,omitempty"`
	Hash        string    `json:"hash,omitempty"`
	Zero        string    `json:"zero,omitempty"`
	One         string    `json:"one,omitempty"`
	Two         string    `json:"two,omitempty"`
	Few         string    `json:"few,omitempty"`
	Many        string    `json:"many,omitempty"`
	Other       string    `json:"other"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Ref devuelve la clave compuesta del mensaje.
func (m Message) Ref() Ref { return Ref{m.Tenant, m.Locale, m.Key} }

// I18n convierte el mensaje al tipo de go-i18n (el ID es la Key).
func (m Message) I18n() *i18n.Message {
	return &i18n.Message{
		ID: m.Key, Description: m.Description, Hash: m.Hash,
		Zero: m.Zero, One: m.One, Two: m.Two, Few: m.Few, Many: m.Many, Other: m.Other,
	}
}

// FromI18n convierte un *i18n.Message (por ejemplo, leído de un archivo).
func FromI18n(tenant, locale string, im *i18n.Message) Message {
	return Message{
		Tenant: tenant, Locale: locale, Key: im.ID,
		Description: im.Description, Hash: im.Hash,
		Zero: im.Zero, One: im.One, Two: im.Two, Few: im.Few, Many: im.Many, Other: im.Other,
	}
}

type form struct{ name, text string }

func (m Message) forms() []form {
	return []form{{"zero", m.Zero}, {"one", m.One}, {"two", m.Two}, {"few", m.Few}, {"many", m.Many}, {"other", m.Other}}
}

var (
	tenantRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	maxKeyBytes  = 255
	maxLocaleLen = 35
)

// ValidateTenant acepta "" (global) o un slug seguro para usar como nombre de
// carpeta: letras, números, "_" y "-", máximo 64. Nunca contiene "/" ni "..".
func ValidateTenant(t string) error {
	if t == "" || tenantRe.MatchString(t) {
		return nil
	}
	return invalidf("tenant %q must match %s", t, tenantRe)
}

// CanonicalLocale valida una etiqueta BCP 47 y la devuelve canónica
// ("es_co" -> "es-CO").
func CanonicalLocale(s string) (string, error) {
	if s == "" || len(s) > maxLocaleLen {
		return "", invalidf("invalid locale %q", s)
	}
	tag, err := language.Parse(strings.ReplaceAll(s, "_", "-"))
	if err != nil || tag == language.Und {
		return "", invalidf("invalid locale %q", s)
	}
	return tag.String(), nil
}

// ValidateKey exige 1..255 bytes UTF-8 sin caracteres de control ni espacios
// en los extremos.
func ValidateKey(k string) error {
	if k == "" || len(k) > maxKeyBytes || !utf8.ValidString(k) || strings.TrimSpace(k) != k {
		return invalidf("invalid key %q", k)
	}
	for _, r := range k {
		if unicode.IsControl(r) {
			return invalidf("key contains control characters")
		}
	}
	return nil
}

// Normalize valida y canonicaliza la referencia.
func (r Ref) Normalize() (Ref, error) {
	if err := ValidateTenant(r.Tenant); err != nil {
		return r, err
	}
	loc, err := CanonicalLocale(r.Locale)
	if err != nil {
		return r, err
	}
	if err := ValidateKey(r.Key); err != nil {
		return r, err
	}
	r.Locale = loc
	return r, nil
}

// Normalize valida y canonicaliza el mensaje. Exige la forma "other", que es
// la que go-i18n usa como respaldo para cualquier cantidad.
func (m *Message) Normalize() error {
	ref, err := m.Ref().Normalize()
	if err != nil {
		return err
	}
	m.Tenant, m.Locale, m.Key = ref.Tenant, ref.Locale, ref.Key
	if m.Other == "" {
		return invalidf("message %q: the \"other\" form is required", m.Key)
	}
	if len(m.Hash) > 64 {
		return invalidf("hash too long")
	}
	return nil
}

// CheckTemplates comprueba que cada forma sea una plantilla text/template
// válida. funcs son las que pasarás en i18n.LocalizeConfig.Funcs (puede ser nil).
func (m Message) CheckTemplates(funcs texttemplate.FuncMap) error {
	for _, f := range m.forms() {
		if f.text == "" {
			continue
		}
		if _, err := texttemplate.New(m.Key).Funcs(funcs).Parse(f.text); err != nil {
			return invalidf("message %q, form %q: %v", m.Key, f.name, err)
		}
	}
	return nil
}

// Prepare normaliza todos los mensajes y elimina duplicados (gana el último).
// Los stores lo llaman en Upsert para que nada inválido llegue a la base.
func Prepare(msgs []Message) ([]Message, error) {
	out := make([]Message, 0, len(msgs))
	idx := make(map[Ref]int, len(msgs))
	for _, m := range msgs {
		if err := m.Normalize(); err != nil {
			return nil, err
		}
		if i, ok := idx[m.Ref()]; ok {
			out[i] = m
			continue
		}
		idx[m.Ref()] = len(out)
		out = append(out, m)
	}
	return out, nil
}
```

### 6.2 `store.go` — el puerto

La interfaz que implementa cada adaptador. `Versioner` es opcional y alimenta a `Manager.Watch`.

**`store.go`**

```go
package habla

import (
	"context"
	"sort"
	"strings"
)

// Filter acota List. Tenant se compara siempre de forma exacta ("" = global).
type Filter struct {
	Tenant    string
	Locale    string // "" = todos los locales
	KeyPrefix string // prefijo exacto (sensible a mayúsculas)
	Search    string // subcadena en key u other, sin distinguir mayúsculas (ASCII)
	Limit     int    // 0 = sin límite
	Offset    int
}

// Normalize valida el filtro y canonicaliza el locale.
func (f Filter) Normalize() (Filter, error) {
	if err := ValidateTenant(f.Tenant); err != nil {
		return f, err
	}
	if f.Locale != "" {
		loc, err := CanonicalLocale(f.Locale)
		if err != nil {
			return f, err
		}
		f.Locale = loc
	}
	if f.Limit < 0 || f.Offset < 0 {
		return f, invalidf("limit and offset must be >= 0")
	}
	return f, nil
}

// Match indica si m cumple el filtro (Limit y Offset no se evalúan).
func (f Filter) Match(m Message) bool {
	if m.Tenant != f.Tenant || (f.Locale != "" && m.Locale != f.Locale) {
		return false
	}
	if f.KeyPrefix != "" && !strings.HasPrefix(m.Key, f.KeyPrefix) {
		return false
	}
	if f.Search != "" {
		q := strings.ToLower(f.Search)
		if !strings.Contains(strings.ToLower(m.Key), q) && !strings.Contains(strings.ToLower(m.Other), q) {
			return false
		}
	}
	return true
}

// Store es el puerto de persistencia. Los adaptadores viven en subpaquetes
// (store/gorm, store/sql, store/file, store/memory).
//
// Contrato (lo verifica store/storetest):
//   - Upsert es atómico para todo el lote y valida con Prepare.
//   - List ordena por (tenant, locale, key).
//   - Get y Delete devuelven ErrNotFound si no existe la clave.
//   - Todas las entradas se canonicalizan igual (locale "es_co" == "es-CO").
type Store interface {
	List(ctx context.Context, f Filter) ([]Message, error)
	Get(ctx context.Context, ref Ref) (Message, error)
	Upsert(ctx context.Context, msgs ...Message) error
	Delete(ctx context.Context, ref Ref) error
	Locales(ctx context.Context, tenant string) ([]string, error)
	Tenants(ctx context.Context) ([]string, error)
}

// Versioner es opcional: devuelve una cadena que cambia cuando cambian los
// mensajes de un tenant. Manager.Watch la usa para no recargar en vano.
type Versioner interface {
	Version(ctx context.Context, tenant string) (string, error)
}

// SortMessages ordena por (tenant, locale, key).
func SortMessages(msgs []Message) {
	sort.Slice(msgs, func(i, j int) bool {
		a, b := msgs[i], msgs[j]
		if a.Tenant != b.Tenant {
			return a.Tenant < b.Tenant
		}
		if a.Locale != b.Locale {
			return a.Locale < b.Locale
		}
		return a.Key < b.Key
	})
}

// Page aplica limit/offset a una lista ya ordenada.
func Page(msgs []Message, limit, offset int) []Message {
	if offset >= len(msgs) {
		return nil
	}
	msgs = msgs[offset:]
	if limit > 0 && limit < len(msgs) {
		msgs = msgs[:limit]
	}
	return msgs
}

// EscapeLike escapa %, _ y \ para usarlos en LIKE ... ESCAPE '\'.
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}
```

### 6.3 `codec.go` — formatos de archivo

JSON va en el núcleo (stdlib). YAML y TOML están en subpaquetes para no arrastrar sus dependencias. Nota: `SetEscapeHTML(false)` evita que `<b>` salga como `\u003cb\u003e` en el archivo.

**`codec.go`**

```go
package habla

import (
	"bytes"
	"encoding/json"
)

// Codec serializa el documento de un archivo de locale. go-i18n decide el
// formato por la extensión del archivo (es.json, es.yaml, es.toml).
// JSON viene incluido; YAML y TOML están en codec/yaml y codec/toml para que
// no arrastres esas dependencias si no las usas.
type Codec interface {
	Extension() string // sin punto: "json"
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, v any) error
}

type jsonCodec struct{}

// JSON es el codec por defecto.
var JSON Codec = jsonCodec{}

func (jsonCodec) Extension() string { return "json" }

func (jsonCodec) Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // no conviertas < > & en \u003c: los textos pueden llevar HTML
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (jsonCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }
```

### 6.4 `manager.go` — recarga en caliente y multi-tenant

- `Reload` → bundle nuevo + `atomic.Pointer` (nunca se muta uno publicado).
- `Localizer` crea un `*i18n.Localizer` sobre el bundle vigente: **créalo por petición** (es barato).
- `Watch` compara la `Version` del store y recarga solo si cambió; así varias réplicas de tu API convergen sin tocar el bundle cuando no hay cambios.
- `Pool` mantiene un Manager por tenant, creados bajo demanda.

**`manager.go`**

```go
package habla

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

// Options configura un Manager o un Pool.
type Options struct {
	Store           Store
	DefaultLanguage language.Tag // idioma de respaldo del bundle
	// Tenant solo aplica a Manager. Los mensajes del tenant se montan
	// encima de los globales (tenant ""), así que un tenant solo tiene que
	// guardar lo que cambia.
	Tenant string
}

type snapshot struct {
	bundle   *i18n.Bundle
	version  string
	loadedAt time.Time
	messages int
	locales  []string
}

// Info describe la carga actual de un Manager.
type Info struct {
	Tenant   string    `json:"tenant,omitempty"`
	Version  string    `json:"version,omitempty"`
	LoadedAt time.Time `json:"loaded_at"`
	Messages int       `json:"messages"`
	Locales  []string  `json:"locales"`
}

// Manager construye un *i18n.Bundle desde el Store y lo recarga en caliente.
//
// Un *i18n.Bundle no es seguro para escribir mientras otros lo leen, así que
// nunca lo modificamos: Reload arma un bundle NUEVO completo y lo publica con
// un atomic.Pointer. Los lectores no toman locks, y si la recarga falla se
// queda el bundle anterior.
type Manager struct {
	opts     Options
	cur      atomic.Pointer[snapshot]
	reloadMu sync.Mutex
}

// NewManager crea el Manager y hace la primera carga.
func NewManager(ctx context.Context, opts Options) (*Manager, error) {
	if opts.Store == nil {
		return nil, fmt.Errorf("habla: Options.Store is required")
	}
	if err := ValidateTenant(opts.Tenant); err != nil {
		return nil, err
	}
	m := &Manager{opts: opts}
	if err := m.Reload(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) tenants() []string {
	if m.opts.Tenant == "" {
		return []string{""}
	}
	return []string{"", m.opts.Tenant}
}

func (m *Manager) storeVersion(ctx context.Context) (string, bool, error) {
	v, ok := m.opts.Store.(Versioner)
	if !ok {
		return "", false, nil
	}
	parts := make([]string, 0, 2)
	for _, t := range m.tenants() {
		s, err := v.Version(ctx, t)
		if err != nil {
			return "", true, err
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "|"), true, nil
}

func (m *Manager) build(ctx context.Context) (*snapshot, error) {
	version, _, err := m.storeVersion(ctx) // antes de leer: si algo cambia durante la carga, el próximo Watch recarga
	if err != nil {
		return nil, err
	}
	bundle := i18n.NewBundle(m.opts.DefaultLanguage)
	snap := &snapshot{bundle: bundle, version: version, loadedAt: time.Now()}
	seen := map[string]struct{}{}
	for _, tenant := range m.tenants() { // global primero, tenant después: el tenant gana
		msgs, err := m.opts.Store.List(ctx, Filter{Tenant: tenant})
		if err != nil {
			return nil, err
		}
		byLocale := map[string][]*i18n.Message{}
		for _, msg := range msgs {
			byLocale[msg.Locale] = append(byLocale[msg.Locale], msg.I18n())
			snap.messages++
		}
		for loc, ims := range byLocale {
			tag, err := language.Parse(loc)
			if err != nil {
				return nil, fmt.Errorf("habla: bad locale %q in store: %w", loc, err)
			}
			if err := bundle.AddMessages(tag, ims...); err != nil {
				return nil, err
			}
			seen[loc] = struct{}{}
		}
	}
	for l := range seen {
		snap.locales = append(snap.locales, l)
	}
	sort.Strings(snap.locales)
	return snap, nil
}

// Reload lee el Store completo y publica un bundle nuevo. Si falla, no toca
// el actual.
func (m *Manager) Reload(ctx context.Context) error {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()
	snap, err := m.build(ctx)
	if err != nil {
		return err
	}
	m.cur.Store(snap)
	return nil
}

// Bundle devuelve el bundle vigente. No lo modifiques.
func (m *Manager) Bundle() *i18n.Bundle { return m.cur.Load().bundle }

// Localizer crea un localizer sobre el bundle vigente. Créalo por petición
// (es barato): un localizer viejo sigue usando el bundle con el que nació.
func (m *Manager) Localizer(langs ...string) *i18n.Localizer {
	return i18n.NewLocalizer(m.Bundle(), langs...)
}

// Localize es un atajo: Localizer(langs...).Localize(lc).
func (m *Manager) Localize(langs []string, lc *i18n.LocalizeConfig) (string, error) {
	return m.Localizer(langs...).Localize(lc)
}

// Info devuelve datos de la carga vigente.
func (m *Manager) Info() Info {
	s := m.cur.Load()
	return Info{Tenant: m.opts.Tenant, Version: s.version, LoadedAt: s.loadedAt, Messages: s.messages, Locales: append([]string(nil), s.locales...)}
}

// Refresh recarga solo si el Store cambió (si implementa Versioner; si no,
// recarga siempre). Devuelve true si recargó.
func (m *Manager) Refresh(ctx context.Context) (bool, error) {
	v, ok, err := m.storeVersion(ctx)
	if err != nil {
		return false, err
	}
	if ok && v == m.cur.Load().version {
		return false, nil
	}
	return true, m.Reload(ctx)
}

// Watch llama a Refresh cada "every" hasta que ctx termine. Sirve para que
// varias réplicas de tu API vean los cambios hechos por otra. Bloquea:
// lánzalo con go.
func (m *Manager) Watch(ctx context.Context, every time.Duration, onError func(error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := m.Refresh(ctx); err != nil && onError != nil {
				onError(err)
			}
		}
	}
}

// Pool mantiene un Manager por tenant, creados bajo demanda.
type Pool struct {
	opts Options
	mu   sync.RWMutex
	byID map[string]*Manager
}

// NewPool crea un Pool. Options.Tenant se ignora.
func NewPool(opts Options) *Pool {
	opts.Tenant = ""
	return &Pool{opts: opts, byID: map[string]*Manager{}}
}

// For devuelve el Manager del tenant ("" = solo mensajes globales).
func (p *Pool) For(ctx context.Context, tenant string) (*Manager, error) {
	p.mu.RLock()
	m := p.byID[tenant]
	p.mu.RUnlock()
	if m != nil {
		return m, nil
	}
	o := p.opts
	o.Tenant = tenant
	m, err := NewManager(ctx, o)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if existing := p.byID[tenant]; existing != nil { // otro goroutine ganó la carrera
		return existing, nil
	}
	p.byID[tenant] = m
	return m, nil
}

// Reload recarga el Manager del tenant (lo crea si no existía). Como el
// tenant "" alimenta a todos, recargar "" recarga también a los demás.
func (p *Pool) Reload(ctx context.Context, tenant string) error {
	m, err := p.For(ctx, tenant)
	if err != nil {
		return err
	}
	if err := m.Reload(ctx); err != nil {
		return err
	}
	if tenant != "" {
		return nil
	}
	for _, other := range p.managers() {
		if other.opts.Tenant != "" {
			if err := other.Reload(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Pool) managers() []*Manager {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]*Manager, 0, len(p.byID))
	for _, m := range p.byID {
		out = append(out, m)
	}
	return out
}

// Watch hace Refresh de todos los managers creados, cada "every".
func (p *Pool) Watch(ctx context.Context, every time.Duration, onError func(error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, m := range p.managers() {
				if _, err := m.Refresh(ctx); err != nil && onError != nil {
					onError(err)
				}
			}
		}
	}
}
```

### 6.5 `export.go` — DB → archivos

`Render` genera el contenido; `AtomicWriteFile` escribe a un temporal en el **mismo directorio**, hace `fsync` y `rename`: un lector (o go-i18n cargando el archivo) ve la versión vieja o la nueva, nunca una a medias. Una clave llamada `other`, `one`… (nombres reservados de go-i18n) siempre se escribe en forma de objeto para que go-i18n no la confunda con un campo.

**`export.go`**

```go
package habla

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var reservedFileKeys = map[string]bool{
	"id": true, "description": true, "hash": true, "leftdelim": true, "rightdelim": true,
	"zero": true, "one": true, "two": true, "few": true, "many": true, "other": true, "translation": true,
}

// fileValue devuelve la forma más corta que go-i18n entiende: un string si el
// mensaje solo tiene "other"; un objeto si tiene plurales, descripción o hash.
// Una clave que se llame como un campo reservado ("other", "one"...) siempre va
// en forma de objeto, porque si no go-i18n la confundiría con un mensaje.
func (m Message) fileValue() any {
	simple := m.Description == "" && m.Hash == "" && m.Zero == "" && m.One == "" &&
		m.Two == "" && m.Few == "" && m.Many == ""
	if simple && !reservedFileKeys[strings.ToLower(m.Key)] {
		return m.Other
	}
	obj := map[string]string{}
	set := func(k, v string) {
		if v != "" {
			obj[k] = v
		}
	}
	set("description", m.Description)
	set("hash", m.Hash)
	for _, f := range m.forms() {
		set(f.name, f.text)
	}
	return obj
}

// Render serializa mensajes de UN locale como el contenido de un archivo
// que go-i18n puede cargar. Las claves salen ordenadas (los diffs en git
// quedan limpios).
func Render(msgs []Message, c Codec) ([]byte, error) {
	doc := make(map[string]any, len(msgs))
	for _, m := range msgs {
		doc[m.Key] = m.fileValue()
	}
	return c.Marshal(doc)
}

// FilePath es la ruta del archivo de un locale: dir/es-CO.json, o
// dir/<tenant>/es-CO.json si hay tenant.
func FilePath(dir, tenant, locale string, c Codec) string {
	if tenant != "" {
		dir = filepath.Join(dir, tenant)
	}
	return filepath.Join(dir, locale+"."+c.Extension())
}

// AtomicWriteFile escribe en un temporal del mismo directorio, hace fsync y
// renombra: quien lea el archivo ve la versión vieja o la nueva, nunca una
// a medias.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = tmp.Close(); _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if d, err := os.Open(dir); err == nil { // fsync del directorio: mejor esfuerzo (no existe en Windows)
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// Exporter escribe la base de datos como archivos de locale.
type Exporter struct {
	Store    Store
	Dir      string
	Codec    Codec       // por defecto JSON
	FileMode os.FileMode // por defecto 0o644
	// Prune borra los archivos de locales que ya no existen en el Store
	// (solo archivos con la extensión del codec, cuyo nombre sea un locale).
	Prune bool
}

// ExportedFile describe un archivo escrito (o que ya estaba al día).
type ExportedFile struct {
	Path     string `json:"path"`
	Tenant   string `json:"tenant,omitempty"`
	Locale   string `json:"locale"`
	Messages int    `json:"messages"`
	Changed  bool   `json:"changed"` // false si el contenido ya era idéntico y no se reescribió
}

func (e *Exporter) codec() Codec {
	if e.Codec == nil {
		return JSON
	}
	return e.Codec
}

// Export escribe un archivo por locale del tenant.
func (e *Exporter) Export(ctx context.Context, tenant string) ([]ExportedFile, error) {
	if e.Store == nil || e.Dir == "" {
		return nil, fmt.Errorf("habla: Exporter needs Store and Dir")
	}
	if err := ValidateTenant(tenant); err != nil {
		return nil, err
	}
	msgs, err := e.Store.List(ctx, Filter{Tenant: tenant})
	if err != nil {
		return nil, err
	}
	byLocale := map[string][]Message{}
	for _, m := range msgs {
		byLocale[m.Locale] = append(byLocale[m.Locale], m)
	}
	perm := e.FileMode
	if perm == 0 {
		perm = 0o644
	}
	c := e.codec()
	var out []ExportedFile
	keep := map[string]bool{}
	for loc, group := range byLocale {
		data, err := Render(group, c)
		if err != nil {
			return nil, fmt.Errorf("render %s: %w", loc, err)
		}
		path := FilePath(e.Dir, tenant, loc, c)
		keep[filepath.Base(path)] = true
		changed := true
		if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
			changed = false
		}
		if changed {
			if err := AtomicWriteFile(path, data, perm); err != nil {
				return nil, err
			}
		}
		out = append(out, ExportedFile{Path: path, Tenant: tenant, Locale: loc, Messages: len(group), Changed: changed})
	}
	if e.Prune {
		dir := e.Dir
		if tenant != "" {
			dir = filepath.Join(dir, tenant)
		}
		if err := pruneDir(dir, c, keep); err != nil {
			return out, err
		}
	}
	sortExported(out)
	return out, nil
}

// ExportAll exporta todos los tenants (incluido el global).
func (e *Exporter) ExportAll(ctx context.Context) ([]ExportedFile, error) {
	tenants, err := e.Store.Tenants(ctx)
	if err != nil {
		return nil, err
	}
	var all []ExportedFile
	for _, t := range tenants {
		files, err := e.Export(ctx, t)
		if err != nil {
			return all, err
		}
		all = append(all, files...)
	}
	return all, nil
}

func pruneDir(dir string, c Codec, keep map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	suffix := "." + c.Extension()
	for _, en := range entries {
		name := en.Name()
		if en.IsDir() || !strings.HasSuffix(name, suffix) || keep[name] {
			continue
		}
		if _, err := CanonicalLocale(strings.TrimSuffix(name, suffix)); err != nil {
			continue // no parece un archivo de locale: no se toca
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func sortExported(f []ExportedFile) {
	for i := 1; i < len(f); i++ {
		for j := i; j > 0 && f[j].Locale < f[j-1].Locale; j-- {
			f[j], f[j-1] = f[j-1], f[j]
		}
	}
}
```

### 6.6 `import.go` — archivos → DB

**`import.go`**

```go
package habla

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nicksnyder/go-i18n/v2/i18n"
)

// ImportOptions configura la importación de archivos al Store.
type ImportOptions struct {
	// Overwrite reemplaza las claves que ya existen. Si es false, se
	// conservan las de la base (útil para sembrar sin pisar ediciones).
	Overwrite bool
	// Codecs son los formatos aceptados; por defecto solo JSON.
	Codecs []Codec
}

// ImportResult resume lo ocurrido.
type ImportResult struct {
	Files   int `json:"files"`
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

func (r *ImportResult) add(o ImportResult) {
	r.Files += o.Files
	r.Created += o.Created
	r.Updated += o.Updated
	r.Skipped += o.Skipped
}

func unmarshalFuncs(codecs []Codec) map[string]i18n.UnmarshalFunc {
	if len(codecs) == 0 {
		codecs = []Codec{JSON}
	}
	m := make(map[string]i18n.UnmarshalFunc, len(codecs))
	for _, c := range codecs {
		m[c.Extension()] = c.Unmarshal
	}
	return m
}

// ImportBytes lee el contenido de un archivo de go-i18n. name decide formato
// e idioma igual que en go-i18n: "es.json", "active.es-CO.toml"...
// Usa i18n.ParseMessageFileBytes, así que acepta todo lo que go-i18n acepta
// (claves anidadas aplanadas con ".", formato v1, etc.).
func ImportBytes(ctx context.Context, st Store, tenant, name string, data []byte, opt ImportOptions) (ImportResult, error) {
	res := ImportResult{Files: 1}
	if err := ValidateTenant(tenant); err != nil {
		return res, err
	}
	mf, err := i18n.ParseMessageFileBytes(data, name, unmarshalFuncs(opt.Codecs))
	if err != nil {
		return res, invalidf("%s: %v", name, err)
	}
	locale, err := CanonicalLocale(mf.Tag.String())
	if err != nil {
		return res, invalidf("%s: cannot infer locale from file name", name)
	}
	existing, err := st.List(ctx, Filter{Tenant: tenant, Locale: locale})
	if err != nil {
		return res, err
	}
	have := make(map[string]bool, len(existing))
	for _, m := range existing {
		have[m.Key] = true
	}
	var batch []Message
	for _, im := range mf.Messages {
		m := FromI18n(tenant, locale, im)
		switch {
		case have[m.Key] && !opt.Overwrite:
			res.Skipped++
			continue
		case have[m.Key]:
			res.Updated++
		default:
			res.Created++
		}
		batch = append(batch, m)
	}
	if len(batch) == 0 {
		return res, nil
	}
	return res, st.Upsert(ctx, batch...)
}

// ImportDir importa todos los archivos del directorio (sin recursión) cuya
// extensión corresponda a un codec.
func ImportDir(ctx context.Context, st Store, dir, tenant string, opt ImportOptions) (ImportResult, error) {
	var total ImportResult
	entries, err := os.ReadDir(dir)
	if err != nil {
		return total, err
	}
	codecs := opt.Codecs
	if len(codecs) == 0 {
		codecs = []Codec{JSON}
	}
	for _, en := range entries {
		if en.IsDir() || strings.HasPrefix(en.Name(), ".") {
			continue
		}
		ext := strings.TrimPrefix(filepath.Ext(en.Name()), ".")
		ok := false
		for _, c := range codecs {
			ok = ok || c.Extension() == ext
		}
		if !ok {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, en.Name()))
		if err != nil {
			return total, err
		}
		r, err := ImportBytes(ctx, st, tenant, en.Name(), data, opt)
		total.add(r)
		if err != nil {
			return total, fmt.Errorf("import %s: %w", en.Name(), err)
		}
	}
	return total, nil
}
```

---

## 7. Adaptadores de almacenamiento

Todos validan igual (vía `Prepare`/`Normalize`) y devuelven `ErrNotFound`/`ErrInvalid`.

### 7.1 `store/memory/memory.go`

Para tests de tu app, desarrollo y como base de `store/file`.

**`store/memory/memory.go`**

```go
// Package memstore es un Store en memoria: sirve para tests de tu app, para
// desarrollo y como base de store/file.
package memstore

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	habla "github.com/lfcifuentes/habla"
)

// Store guarda los mensajes en un mapa protegido por RWMutex.
type Store struct {
	mu   sync.RWMutex
	data map[habla.Ref]habla.Message
	ver  atomic.Uint64
}

var (
	_ habla.Store     = (*Store)(nil)
	_ habla.Versioner = (*Store)(nil)
)

// New crea un Store vacío.
func New() *Store { return &Store{data: map[habla.Ref]habla.Message{}} }

func (s *Store) List(_ context.Context, f habla.Filter) ([]habla.Message, error) {
	f, err := f.Normalize()
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	var out []habla.Message
	for _, m := range s.data {
		if f.Match(m) {
			out = append(out, m)
		}
	}
	s.mu.RUnlock()
	habla.SortMessages(out)
	return habla.Page(out, f.Limit, f.Offset), nil
}

func (s *Store) Get(_ context.Context, ref habla.Ref) (habla.Message, error) {
	ref, err := ref.Normalize()
	if err != nil {
		return habla.Message{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.data[ref]
	if !ok {
		return habla.Message{}, habla.ErrNotFound
	}
	return m, nil
}

func (s *Store) Upsert(_ context.Context, msgs ...habla.Message) error {
	msgs, err := habla.Prepare(msgs)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	s.mu.Lock()
	for _, m := range msgs {
		m.UpdatedAt = now
		s.data[m.Ref()] = m
	}
	s.mu.Unlock()
	s.ver.Add(1)
	return nil
}

func (s *Store) Delete(_ context.Context, ref habla.Ref) error {
	ref, err := ref.Normalize()
	if err != nil {
		return err
	}
	s.mu.Lock()
	_, ok := s.data[ref]
	delete(s.data, ref)
	s.mu.Unlock()
	if !ok {
		return habla.ErrNotFound
	}
	s.ver.Add(1)
	return nil
}

func (s *Store) Locales(_ context.Context, tenant string) ([]string, error) {
	if err := habla.ValidateTenant(tenant); err != nil {
		return nil, err
	}
	set := map[string]struct{}{}
	s.mu.RLock()
	for ref := range s.data {
		if ref.Tenant == tenant {
			set[ref.Locale] = struct{}{}
		}
	}
	s.mu.RUnlock()
	return keys(set), nil
}

func (s *Store) Tenants(_ context.Context) ([]string, error) {
	set := map[string]struct{}{}
	s.mu.RLock()
	for ref := range s.data {
		set[ref.Tenant] = struct{}{}
	}
	s.mu.RUnlock()
	return keys(set), nil
}

// Version cambia con cada escritura (es global, no por tenant).
func (s *Store) Version(_ context.Context, _ string) (string, error) {
	return strconv.FormatUint(s.ver.Load(), 10), nil
}

// Replace sustituye todo el contenido (lo usa store/file en Refresh).
func (s *Store) Replace(msgs []habla.Message) error {
	msgs, err := habla.Prepare(msgs)
	if err != nil {
		return err
	}
	data := make(map[habla.Ref]habla.Message, len(msgs))
	now := time.Now().UTC()
	for _, m := range msgs {
		m.UpdatedAt = now
		data[m.Ref()] = m
	}
	s.mu.Lock()
	s.data = data
	s.mu.Unlock()
	s.ver.Add(1)
	return nil
}

func keys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
```

### 7.2 `store/file/file.go`

Una carpeta de archivos como Store (`dir/es.json`, `dir/<tenant>/es.json`). Cada `Upsert`/`Delete` reescribe de forma atómica los archivos afectados. Un solo proceso escribe; los cambios manuales se leen con `Refresh`.

**`store/file/file.go`**

```go
// Package filestore es un Store respaldado por una carpeta de archivos de
// locale (dir/es.json, dir/<tenant>/es.json). Sirve para desarrollo, para
// proyectos pequeños sin base de datos y como "semilla" versionada en git.
//
// Limitaciones: un solo proceso escribe; los cambios hechos a mano en disco
// se ven al llamar Refresh.
package filestore

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	habla "github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

// Store mantiene todo en memoria y reescribe (de forma atómica) los archivos
// afectados en cada Upsert o Delete.
type Store struct {
	*memstore.Store // List, Get, Locales, Tenants y Version vienen de memoria
	dir             string
	codec           habla.Codec
	wmu             sync.Mutex // serializa escrituras a disco
}

var _ habla.Store = (*Store)(nil)

// Option configura el Store.
type Option func(*Store)

// WithCodec cambia el formato de los archivos (por defecto JSON).
func WithCodec(c habla.Codec) Option { return func(s *Store) { s.codec = c } }

// New abre dir (lo crea si no existe) y carga los archivos que contenga.
func New(ctx context.Context, dir string, opts ...Option) (*Store, error) {
	s := &Store{Store: memstore.New(), dir: dir, codec: habla.JSON}
	for _, o := range opts {
		o(s)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := s.Refresh(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Refresh vuelve a leer la carpeta y reemplaza lo que hay en memoria.
func (s *Store) Refresh(ctx context.Context) error {
	tmp := memstore.New()
	opt := habla.ImportOptions{Overwrite: true, Codecs: []habla.Codec{s.codec}}
	if _, err := habla.ImportDir(ctx, tmp, s.dir, "", opt); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, en := range entries {
		if !en.IsDir() || habla.ValidateTenant(en.Name()) != nil || en.Name() == "" {
			continue
		}
		if _, err := habla.ImportDir(ctx, tmp, filepath.Join(s.dir, en.Name()), en.Name(), opt); err != nil {
			return err
		}
	}
	tenants, err := tmp.Tenants(ctx)
	if err != nil {
		return err
	}
	var all []habla.Message // List filtra por tenant exacto: se junta cada uno
	for _, t := range tenants {
		part, err := tmp.List(ctx, habla.Filter{Tenant: t})
		if err != nil {
			return err
		}
		all = append(all, part...)
	}
	return s.Store.Replace(all)
}

// Upsert guarda en memoria y reescribe los archivos de los locales tocados.
// Si falla la escritura a disco, memoria queda por delante: llama a Refresh.
func (s *Store) Upsert(ctx context.Context, msgs ...habla.Message) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	msgs, err := habla.Prepare(msgs)
	if err != nil {
		return err
	}
	if err := s.Store.Upsert(ctx, msgs...); err != nil {
		return err
	}
	touched := map[[2]string]bool{}
	for _, m := range msgs {
		touched[[2]string{m.Tenant, m.Locale}] = true
	}
	return s.persist(ctx, touched)
}

// Delete borra de memoria y del archivo (y borra el archivo si queda vacío).
func (s *Store) Delete(ctx context.Context, ref habla.Ref) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	ref, err := ref.Normalize()
	if err != nil {
		return err
	}
	if err := s.Store.Delete(ctx, ref); err != nil {
		return err
	}
	return s.persist(ctx, map[[2]string]bool{{ref.Tenant, ref.Locale}: true})
}

func (s *Store) persist(ctx context.Context, touched map[[2]string]bool) error {
	for k := range touched {
		tenant, locale := k[0], k[1]
		msgs, err := s.Store.List(ctx, habla.Filter{Tenant: tenant, Locale: locale})
		if err != nil {
			return err
		}
		path := habla.FilePath(s.dir, tenant, locale, s.codec)
		if len(msgs) == 0 {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		data, err := habla.Render(msgs, s.codec)
		if err != nil {
			return err
		}
		if err := habla.AtomicWriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
```

### 7.3 `store/gorm/gorm.go`

La clave primaria es `(tenant, locale, msg_key)`, **la misma** que usa `store/sql` y la migración SQL de la sección 10: puedes cambiar de adaptador sin migrar datos. La columna se llama `msg_key` para evitar palabras reservadas.

**`store/gorm/gorm.go`**

```go
// Package gormstore implementa habla.Store sobre GORM v2. Probado con
// SQLite (glebarez/sqlite, en los tests); el esquema y el upsert son SQL
// estándar de PostgreSQL.
package gormstore

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	habla "github.com/lfcifuentes/habla"
)

// DefaultTable es el nombre de tabla por defecto.
const DefaultTable = "i18n_messages"

// Row es el modelo GORM. La clave primaria es (tenant, locale, msg_key), la
// misma que usan store/sql y la migración SQL de la guía: puedes cambiar de
// adaptador sin migrar datos. La columna se llama msg_key (y no key) para
// evitar palabras reservadas en otros motores.
type Row struct {
	Tenant      string `gorm:"primaryKey;size:64;not null"`
	Locale      string `gorm:"primaryKey;size:35;not null"`
	Key         string `gorm:"column:msg_key;primaryKey;size:255;not null"`
	Description string `gorm:"type:text;not null"`
	Hash        string `gorm:"size:64;not null"`
	Zero        string `gorm:"type:text;not null"`
	One         string `gorm:"type:text;not null"`
	Two         string `gorm:"type:text;not null"`
	Few         string `gorm:"type:text;not null"`
	Many        string `gorm:"type:text;not null"`
	Other       string `gorm:"type:text;not null"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TableName es el nombre por defecto (se puede cambiar con WithTable).
func (Row) TableName() string { return DefaultTable }

func (r Row) message() habla.Message {
	return habla.Message{
		Tenant: r.Tenant, Locale: r.Locale, Key: r.Key, Description: r.Description, Hash: r.Hash,
		Zero: r.Zero, One: r.One, Two: r.Two, Few: r.Few, Many: r.Many, Other: r.Other,
		UpdatedAt: r.UpdatedAt,
	}
}

func rowOf(m habla.Message) Row {
	return Row{
		Tenant: m.Tenant, Locale: m.Locale, Key: m.Key, Description: m.Description, Hash: m.Hash,
		Zero: m.Zero, One: m.One, Two: m.Two, Few: m.Few, Many: m.Many, Other: m.Other,
	}
}

// Store es el adaptador GORM.
type Store struct {
	db    *gorm.DB
	table string
}

var (
	_ habla.Store     = (*Store)(nil)
	_ habla.Versioner = (*Store)(nil)
)

// Option configura el Store.
type Option func(*Store)

// WithTable cambia el nombre de la tabla.
func WithTable(name string) Option { return func(s *Store) { s.table = name } }

// New crea el Store. No migra nada: llama a AutoMigrate o usa tu propia migración.
func New(db *gorm.DB, opts ...Option) *Store {
	s := &Store{db: db, table: DefaultTable}
	for _, o := range opts {
		o(s)
	}
	return s
}

// AutoMigrate crea o actualiza la tabla. En producción prefiere una
// migración versionada (la guía incluye el SQL).
func (s *Store) AutoMigrate(ctx context.Context) error {
	return s.tx(ctx).AutoMigrate(&Row{})
}

func (s *Store) tx(ctx context.Context) *gorm.DB {
	return s.db.WithContext(ctx).Table(s.table)
}

func (s *Store) List(ctx context.Context, f habla.Filter) ([]habla.Message, error) {
	f, err := f.Normalize()
	if err != nil {
		return nil, err
	}
	q := s.tx(ctx).Where("tenant = ?", f.Tenant)
	if f.Locale != "" {
		q = q.Where("locale = ?", f.Locale)
	}
	if f.KeyPrefix != "" {
		// substr es portable y distingue mayúsculas (LIKE en SQLite no).
		q = q.Where("substr(msg_key, 1, ?) = ?", utf8.RuneCountInString(f.KeyPrefix), f.KeyPrefix)
	}
	if f.Search != "" {
		pat := "%" + habla.EscapeLike(lowerASCII(f.Search)) + "%"
		q = q.Where(`(lower(msg_key) LIKE ? ESCAPE '\' OR lower(other) LIKE ? ESCAPE '\')`, pat, pat)
	}
	q = q.Order("tenant, locale, msg_key")
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	if f.Offset > 0 {
		q = q.Offset(f.Offset)
	}
	var rows []Row
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]habla.Message, len(rows))
	for i, r := range rows {
		out[i] = r.message()
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, ref habla.Ref) (habla.Message, error) {
	ref, err := ref.Normalize()
	if err != nil {
		return habla.Message{}, err
	}
	var r Row
	err = s.tx(ctx).Where("tenant = ? AND locale = ? AND msg_key = ?", ref.Tenant, ref.Locale, ref.Key).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return habla.Message{}, habla.ErrNotFound
	}
	if err != nil {
		return habla.Message{}, err
	}
	return r.message(), nil
}

// Upsert inserta o actualiza todo el lote en una sola transacción.
func (s *Store) Upsert(ctx context.Context, msgs ...habla.Message) error {
	msgs, err := habla.Prepare(msgs)
	if err != nil || len(msgs) == 0 {
		return err
	}
	rows := make([]Row, len(msgs))
	for i, m := range msgs {
		rows[i] = rowOf(m)
	}
	return s.tx(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant"}, {Name: "locale"}, {Name: "msg_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"description", "hash", "zero", "one", "two", "few", "many", "other", "updated_at",
		}),
	}).CreateInBatches(&rows, 200).Error
}

func (s *Store) Delete(ctx context.Context, ref habla.Ref) error {
	ref, err := ref.Normalize()
	if err != nil {
		return err
	}
	res := s.tx(ctx).Where("tenant = ? AND locale = ? AND msg_key = ?", ref.Tenant, ref.Locale, ref.Key).Delete(&Row{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return habla.ErrNotFound
	}
	return nil
}

func (s *Store) Locales(ctx context.Context, tenant string) ([]string, error) {
	if err := habla.ValidateTenant(tenant); err != nil {
		return nil, err
	}
	var out []string
	err := s.tx(ctx).Where("tenant = ?", tenant).Distinct().Order("locale").Pluck("locale", &out).Error
	return out, err
}

func (s *Store) Tenants(ctx context.Context) ([]string, error) {
	var out []string
	err := s.tx(ctx).Distinct().Order("tenant").Pluck("tenant", &out).Error
	return out, err
}

// Version combina el número de filas y el último updated_at del tenant.
// Detecta altas, cambios y casi todos los borrados; no es una garantía
// criptográfica (ver notas en la guía).
func (s *Store) Version(ctx context.Context, tenant string) (string, error) {
	if err := habla.ValidateTenant(tenant); err != nil {
		return "", err
	}
	var res struct {
		N    int64
		Last sql.NullString
	}
	err := s.tx(ctx).Where("tenant = ?", tenant).Select("COUNT(*) AS n, MAX(updated_at) AS last").Scan(&res).Error
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(res.N, 10) + "@" + res.Last.String, nil
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
```

### 7.4 `store/sql/sql.go`

Sin ORM: `database/sql` con `INSERT … ON CONFLICT … DO UPDATE`. Dialectos: Postgres y SQLite. El nombre de tabla se interpola en el SQL, por eso `New` lo valida con una regex.

**`store/sql/sql.go`**

```go
// Package sqlstore implementa habla.Store sobre database/sql, sin ORM.
// Dialectos: PostgreSQL (pgx, lib/pq) y SQLite. Usa INSERT ... ON CONFLICT.
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	habla "github.com/lfcifuentes/habla"
)

// Dialect elige los placeholders y los tipos del DDL.
type Dialect int

const (
	Postgres Dialect = iota // $1, $2...
	SQLite                  // ?
)

// DefaultTable es la tabla por defecto.
const DefaultTable = "i18n_messages"

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

// Store es el adaptador database/sql.
type Store struct {
	db    *sql.DB
	d     Dialect
	table string
}

var (
	_ habla.Store     = (*Store)(nil)
	_ habla.Versioner = (*Store)(nil)
)

// Option configura el Store.
type Option func(*Store)

// WithTable cambia la tabla. El nombre se interpola en el SQL, por eso New lo
// valida contra [A-Za-z_][A-Za-z0-9_]*.
func WithTable(name string) Option { return func(s *Store) { s.table = name } }

// New crea el Store. No migra: llama a Migrate o aplica DDL tú mismo.
func New(db *sql.DB, d Dialect, opts ...Option) (*Store, error) {
	s := &Store{db: db, d: d, table: DefaultTable}
	for _, o := range opts {
		o(s)
	}
	if !identRe.MatchString(s.table) {
		return nil, fmt.Errorf("sqlstore: invalid table name %q", s.table)
	}
	return s, nil
}

// DDL devuelve el CREATE TABLE para el dialecto.
func DDL(d Dialect, table string) string {
	ts, now := "TIMESTAMPTZ", "now()"
	if d == SQLite {
		ts, now = "TIMESTAMP", "CURRENT_TIMESTAMP"
	}
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %[1]s (
  tenant      VARCHAR(64)  NOT NULL DEFAULT '',
  locale      VARCHAR(35)  NOT NULL,
  msg_key     VARCHAR(255) NOT NULL,
  description TEXT         NOT NULL DEFAULT '',
  hash        VARCHAR(64)  NOT NULL DEFAULT '',
  zero        TEXT         NOT NULL DEFAULT '',
  one         TEXT         NOT NULL DEFAULT '',
  two         TEXT         NOT NULL DEFAULT '',
  few         TEXT         NOT NULL DEFAULT '',
  many        TEXT         NOT NULL DEFAULT '',
  other       TEXT         NOT NULL,
  created_at  %[2]s        NOT NULL DEFAULT %[3]s,
  updated_at  %[2]s        NOT NULL DEFAULT %[3]s,
  PRIMARY KEY (tenant, locale, msg_key)
)`, table, ts, now)
}

// Migrate ejecuta el DDL (idempotente).
func (s *Store) Migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, DDL(s.d, s.table))
	return err
}

type args struct {
	d Dialect
	v []any
}

func (a *args) add(v any) string {
	a.v = append(a.v, v)
	if a.d == Postgres {
		return "$" + strconv.Itoa(len(a.v))
	}
	return "?"
}

const cols = "tenant, locale, msg_key, description, hash, zero, one, two, few, many, other, updated_at"

func scan(sc interface{ Scan(...any) error }) (habla.Message, error) {
	var m habla.Message
	err := sc.Scan(&m.Tenant, &m.Locale, &m.Key, &m.Description, &m.Hash,
		&m.Zero, &m.One, &m.Two, &m.Few, &m.Many, &m.Other, &m.UpdatedAt)
	return m, err
}

func (s *Store) List(ctx context.Context, f habla.Filter) ([]habla.Message, error) {
	f, err := f.Normalize()
	if err != nil {
		return nil, err
	}
	a := &args{d: s.d}
	var q strings.Builder
	q.WriteString("SELECT " + cols + " FROM " + s.table + " WHERE tenant = " + a.add(f.Tenant))
	if f.Locale != "" {
		q.WriteString(" AND locale = " + a.add(f.Locale))
	}
	if f.KeyPrefix != "" {
		n, p := a.add(utf8.RuneCountInString(f.KeyPrefix)), a.add(f.KeyPrefix)
		q.WriteString(" AND substr(msg_key, 1, " + n + ") = " + p)
	}
	if f.Search != "" {
		pat := "%" + habla.EscapeLike(strings.ToLower(f.Search)) + "%"
		p1, p2 := a.add(pat), a.add(pat)
		q.WriteString(` AND (lower(msg_key) LIKE ` + p1 + ` ESCAPE '\' OR lower(other) LIKE ` + p2 + ` ESCAPE '\')`)
	}
	q.WriteString(" ORDER BY tenant, locale, msg_key")
	if f.Limit > 0 {
		q.WriteString(" LIMIT " + strconv.Itoa(f.Limit))
	} else if f.Offset > 0 && s.d == SQLite {
		q.WriteString(" LIMIT -1") // SQLite no admite OFFSET sin LIMIT
	}
	if f.Offset > 0 {
		q.WriteString(" OFFSET " + strconv.Itoa(f.Offset))
	}
	rows, err := s.db.QueryContext(ctx, q.String(), a.v...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []habla.Message
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Get(ctx context.Context, ref habla.Ref) (habla.Message, error) {
	ref, err := ref.Normalize()
	if err != nil {
		return habla.Message{}, err
	}
	a := &args{d: s.d}
	q := "SELECT " + cols + " FROM " + s.table + " WHERE tenant = " + a.add(ref.Tenant) +
		" AND locale = " + a.add(ref.Locale) + " AND msg_key = " + a.add(ref.Key)
	m, err := scan(s.db.QueryRowContext(ctx, q, a.v...))
	if errors.Is(err, sql.ErrNoRows) {
		return m, habla.ErrNotFound
	}
	return m, err
}

// Upsert ejecuta todo el lote dentro de una transacción.
func (s *Store) Upsert(ctx context.Context, msgs ...habla.Message) error {
	msgs, err := habla.Prepare(msgs)
	if err != nil || len(msgs) == 0 {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	for _, m := range msgs {
		a := &args{d: s.d}
		ph := []string{a.add(m.Tenant), a.add(m.Locale), a.add(m.Key), a.add(m.Description), a.add(m.Hash),
			a.add(m.Zero), a.add(m.One), a.add(m.Two), a.add(m.Few), a.add(m.Many), a.add(m.Other), a.add(now)}
		q := "INSERT INTO " + s.table + " (" + cols + ") VALUES (" + strings.Join(ph, ", ") + ")" +
			" ON CONFLICT (tenant, locale, msg_key) DO UPDATE SET description = excluded.description," +
			" hash = excluded.hash, zero = excluded.zero, one = excluded.one, two = excluded.two," +
			" few = excluded.few, many = excluded.many, other = excluded.other, updated_at = excluded.updated_at"
		if _, err := tx.ExecContext(ctx, q, a.v...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Delete(ctx context.Context, ref habla.Ref) error {
	ref, err := ref.Normalize()
	if err != nil {
		return err
	}
	a := &args{d: s.d}
	q := "DELETE FROM " + s.table + " WHERE tenant = " + a.add(ref.Tenant) +
		" AND locale = " + a.add(ref.Locale) + " AND msg_key = " + a.add(ref.Key)
	res, err := s.db.ExecContext(ctx, q, a.v...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return habla.ErrNotFound
	}
	return nil
}

func (s *Store) column(ctx context.Context, q string, v ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, q, v...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) Locales(ctx context.Context, tenant string) ([]string, error) {
	if err := habla.ValidateTenant(tenant); err != nil {
		return nil, err
	}
	a := &args{d: s.d}
	return s.column(ctx, "SELECT DISTINCT locale FROM "+s.table+" WHERE tenant = "+a.add(tenant)+" ORDER BY locale", a.v...)
}

func (s *Store) Tenants(ctx context.Context) ([]string, error) {
	return s.column(ctx, "SELECT DISTINCT tenant FROM "+s.table+" ORDER BY tenant")
}

// Version: filas + último updated_at del tenant.
func (s *Store) Version(ctx context.Context, tenant string) (string, error) {
	if err := habla.ValidateTenant(tenant); err != nil {
		return "", err
	}
	a := &args{d: s.d}
	var n int64
	var last sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*), MAX(updated_at) FROM "+s.table+" WHERE tenant = "+a.add(tenant), a.v...).Scan(&n, &last)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(n, 10) + "@" + last.String, nil
}
```

### 7.5 `store/storetest/storetest.go` — contrato para tu propio adaptador

Si escribes un adaptador (MySQL, Mongo, Redis…), pásale tu constructor a `storetest.Run` y tendrás las 12 pruebas de contrato.

<details><summary>Ver código completo</summary>

**`store/storetest/storetest.go`**

```go
// Package storetest es una batería de pruebas de contrato para
// implementaciones de habla.Store. Si escribes un adaptador nuevo,
// pásale tu constructor a Run.
package storetest

import (
	"context"
	"errors"
	"reflect"
	"testing"

	habla "github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

// Run ejecuta los tests de contrato. newStore debe devolver un Store vacío
// y aislado en cada llamada.
func Run(t *testing.T, newStore func(t *testing.T) habla.Store) {
	ctx := context.Background()
	msg := func(tenant, locale, key, other string) habla.Message {
		return habla.Message{Tenant: tenant, Locale: locale, Key: key, Other: other}
	}
	keysOf := func(ms []habla.Message) []string {
		out := []string{}
		for _, m := range ms {
			out = append(out, m.Tenant+"/"+m.Locale+"/"+m.Key)
		}
		return out
	}

	t.Run("upsert-get-roundtrip-plurals", func(t *testing.T) {
		s := newStore(t)
		in := habla.Message{
			Locale: "es-CO", Key: "cart.items", Description: "ítems en el carrito", Hash: "abc123",
			Zero: "Sin ítems", One: "{{.Count}} ítem", Two: "Dos ítems", Few: "pocos", Many: "muchos", Other: "{{.Count}} ítems",
		}
		if err := s.Upsert(ctx, in); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, habla.Ref{Locale: "es-CO", Key: "cart.items"})
		if err != nil {
			t.Fatal(err)
		}
		if got.UpdatedAt.IsZero() {
			t.Error("UpdatedAt should be set")
		}
		got.UpdatedAt = in.UpdatedAt
		if !reflect.DeepEqual(got, in) {
			t.Errorf("roundtrip mismatch:\n got %+v\nwant %+v", got, in)
		}
	})

	t.Run("upsert-updates-existing", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es", "hi", "Hola"))
		if err := s.Upsert(ctx, msg("", "es", "hi", "Buenas")); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(ctx, habla.Ref{Locale: "es", Key: "hi"})
		if got.Other != "Buenas" {
			t.Errorf("Other = %q", got.Other)
		}
		all, _ := s.List(ctx, habla.Filter{})
		if len(all) != 1 {
			t.Errorf("want 1 row, got %d", len(all))
		}
	})

	t.Run("batch-with-duplicates-last-wins", func(t *testing.T) {
		s := newStore(t)
		if err := s.Upsert(ctx, msg("", "es", "k", "uno"), msg("", "es", "k", "dos")); err != nil {
			t.Fatal(err)
		}
		got, _ := s.Get(ctx, habla.Ref{Locale: "es", Key: "k"})
		if got.Other != "dos" {
			t.Errorf("Other = %q", got.Other)
		}
	})

	t.Run("invalid-input-is-rejected-atomically", func(t *testing.T) {
		s := newStore(t)
		err := s.Upsert(ctx, msg("", "es", "ok", "bien"), msg("", "not a locale!", "bad", "mal"))
		if !errors.Is(err, habla.ErrInvalid) {
			t.Fatalf("want ErrInvalid, got %v", err)
		}
		if all, _ := s.List(ctx, habla.Filter{}); len(all) != 0 {
			t.Errorf("nothing should be saved, got %v", keysOf(all))
		}
		if err := s.Upsert(ctx, msg("../etc", "es", "k", "x")); !errors.Is(err, habla.ErrInvalid) {
			t.Errorf("path-like tenant must be invalid, got %v", err)
		}
		if err := s.Upsert(ctx, habla.Message{Locale: "es", Key: "k"}); !errors.Is(err, habla.ErrInvalid) {
			t.Errorf("missing other must be invalid, got %v", err)
		}
	})

	t.Run("locale-is-canonicalized", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es_co", "k", "x"))
		if _, err := s.Get(ctx, habla.Ref{Locale: "es-CO", Key: "k"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Get(ctx, habla.Ref{Locale: "ES-co", Key: "k"}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("not-found", func(t *testing.T) {
		s := newStore(t)
		if _, err := s.Get(ctx, habla.Ref{Locale: "es", Key: "nope"}); !errors.Is(err, habla.ErrNotFound) {
			t.Errorf("Get: %v", err)
		}
		if err := s.Delete(ctx, habla.Ref{Locale: "es", Key: "nope"}); !errors.Is(err, habla.ErrNotFound) {
			t.Errorf("Delete: %v", err)
		}
	})

	t.Run("delete", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es", "a", "A"), msg("", "es", "b", "B"))
		if err := s.Delete(ctx, habla.Ref{Locale: "es", Key: "a"}); err != nil {
			t.Fatal(err)
		}
		all, _ := s.List(ctx, habla.Filter{})
		if got := keysOf(all); !reflect.DeepEqual(got, []string{"/es/b"}) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("list-filters-order-paging", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx,
			msg("", "es", "auth.login", "Iniciar sesión"),
			msg("", "es", "auth.logout", "Cerrar sesión"),
			msg("", "es", "cart.title", "Carrito"),
			msg("", "en", "auth.login", "Log in"),
			msg("acme", "es", "auth.login", "Entrar (Acme)"),
		)
		check := func(name string, f habla.Filter, want []string) {
			t.Helper()
			got, err := s.List(ctx, f)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !reflect.DeepEqual(keysOf(got), want) {
				t.Errorf("%s: got %v want %v", name, keysOf(got), want)
			}
		}
		check("tenant exact", habla.Filter{}, []string{"/en/auth.login", "/es/auth.login", "/es/auth.logout", "/es/cart.title"})
		check("other tenant", habla.Filter{Tenant: "acme"}, []string{"acme/es/auth.login"})
		check("locale", habla.Filter{Locale: "en"}, []string{"/en/auth.login"})
		check("prefix", habla.Filter{Locale: "es", KeyPrefix: "auth."}, []string{"/es/auth.login", "/es/auth.logout"})
		check("prefix is case-sensitive", habla.Filter{Locale: "es", KeyPrefix: "AUTH."}, []string{})
		check("search key", habla.Filter{Locale: "es", Search: "CART"}, []string{"/es/cart.title"})
		check("search text", habla.Filter{Locale: "es", Search: "cerrar"}, []string{"/es/auth.logout"})
		check("search escapes wildcards", habla.Filter{Search: "%"}, []string{})
		check("limit", habla.Filter{Locale: "es", Limit: 2}, []string{"/es/auth.login", "/es/auth.logout"})
		check("offset", habla.Filter{Locale: "es", Limit: 2, Offset: 2}, []string{"/es/cart.title"})
		check("offset without limit", habla.Filter{Locale: "es", Offset: 1}, []string{"/es/auth.logout", "/es/cart.title"})
	})

	t.Run("tenants-and-locales", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es", "a", "A"), msg("", "en", "a", "A"), msg("acme", "pt-BR", "a", "A"))
		if got, _ := s.Locales(ctx, ""); !reflect.DeepEqual(got, []string{"en", "es"}) {
			t.Errorf("locales(\"\") = %v", got)
		}
		if got, _ := s.Locales(ctx, "acme"); !reflect.DeepEqual(got, []string{"pt-BR"}) {
			t.Errorf("locales(acme) = %v", got)
		}
		if got, _ := s.Tenants(ctx); !reflect.DeepEqual(got, []string{"", "acme"}) {
			t.Errorf("tenants = %q", got)
		}
	})

	t.Run("tenant-isolation", func(t *testing.T) {
		s := newStore(t)
		_ = s.Upsert(ctx, msg("", "es", "k", "global"), msg("acme", "es", "k", "acme"))
		g, _ := s.Get(ctx, habla.Ref{Locale: "es", Key: "k"})
		a, _ := s.Get(ctx, habla.Ref{Tenant: "acme", Locale: "es", Key: "k"})
		if g.Other != "global" || a.Other != "acme" {
			t.Errorf("g=%q a=%q", g.Other, a.Other)
		}
	})

	t.Run("version-changes", func(t *testing.T) {
		s := newStore(t)
		v, ok := s.(habla.Versioner)
		if !ok {
			t.Skip("store does not implement Versioner")
		}
		v0, err := v.Version(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		_ = s.Upsert(ctx, msg("", "es", "k", "uno"))
		v1, _ := v.Version(ctx, "")
		if v1 == v0 {
			t.Error("version should change after insert")
		}
		_ = s.Delete(ctx, habla.Ref{Locale: "es", Key: "k"})
		v2, _ := v.Version(ctx, "")
		if v2 == v1 {
			t.Error("version should change after delete")
		}
	})

	t.Run("unicode-and-html-survive", func(t *testing.T) {
		s := newStore(t)
		txt := "¡Hola, {{.Name}}! <b>ñandú</b> 日本語 \"comillas\" 'simples' \\ barra"
		_ = s.Upsert(ctx, msg("", "es", "k", txt))
		got, _ := s.Get(ctx, habla.Ref{Locale: "es", Key: "k"})
		if got.Other != txt {
			t.Errorf("got %q", got.Other)
		}
	})
}

// SampleMessages son mensajes que ejercitan los casos difíciles del formato
// de archivos de go-i18n: plurales, descripción/hash, claves con puntos y
// claves que se llaman como campos reservados ("other", "one").
func SampleMessages() []habla.Message {
	return []habla.Message{
		{Locale: "es-CO", Key: "hello", Other: "Hola, {{.Name}}"},
		{Locale: "es-CO", Key: "cart.items", Description: "ítems en el carrito", Hash: "h1",
			One: "{{.Count}} ítem", Other: "{{.Count}} ítems"},
		{Locale: "es-CO", Key: "a.b.c", Other: "clave con puntos"},
		{Locale: "es-CO", Key: "other", Other: "clave reservada"},
		{Locale: "es-CO", Key: "one", Other: "otra reservada"},
		{Locale: "es-CO", Key: "html", Other: "<b>negrita</b> & \"comillas\""},
	}
}

// CodecRoundTrip comprueba que Render -> ImportBytes devuelve los mismos
// mensajes con el codec dado (usando el parser real de go-i18n).
func CodecRoundTrip(t *testing.T, c habla.Codec) {
	t.Helper()
	ctx := context.Background()
	in := SampleMessages()
	data, err := habla.Render(in, c)
	if err != nil {
		t.Fatal(err)
	}
	st := memstore.New()
	res, err := habla.ImportBytes(ctx, st, "", "es-CO."+c.Extension(), data, habla.ImportOptions{Codecs: []habla.Codec{c}})
	if err != nil {
		t.Fatalf("import: %v\n%s", err, data)
	}
	if res.Created != len(in) {
		t.Errorf("created %d, want %d\n%s", res.Created, len(in), data)
	}
	out, _ := st.List(ctx, habla.Filter{})
	for i := range out {
		out[i].UpdatedAt = in[0].UpdatedAt
	}
	habla.SortMessages(in)
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round trip mismatch\n in: %+v\nout: %+v\nfile:\n%s", in, out, data)
	}
}
```

</details>

---

## 8. Codecs YAML y TOML

**`codec/yaml/yaml.go`**

```go
// Package yamlcodec aporta el formato YAML (es.yaml) para Exporter e Import.
package yamlcodec

import (
	"go.yaml.in/yaml/v3"

	habla "github.com/lfcifuentes/habla"
)

type codec struct{}

// Codec es el codec YAML. Usa el mismo módulo YAML que go-i18n v2.7.0.
var Codec habla.Codec = codec{}

func (codec) Extension() string               { return "yaml" }
func (codec) Marshal(v any) ([]byte, error)   { return yaml.Marshal(v) }
func (codec) Unmarshal(b []byte, v any) error { return yaml.Unmarshal(b, v) }
```

**`codec/toml/toml.go`**

```go
// Package tomlcodec aporta el formato TOML (es.toml) para Exporter e Import.
package tomlcodec

import (
	"bytes"

	"github.com/BurntSushi/toml"

	habla "github.com/lfcifuentes/habla"
)

type codec struct{}

// Codec es el codec TOML.
var Codec habla.Codec = codec{}

func (codec) Extension() string { return "toml" }

func (codec) Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (codec) Unmarshal(b []byte, v any) error { return toml.Unmarshal(b, v) }
```

Uso: `&habla.Exporter{Store: st, Dir: "locales", Codec: tomlcodec.Codec}` y, para importar, `ImportOptions{Codecs: []habla.Codec{yamlcodec.Codec}}`.

---

## 9. API HTTP: net/http y Gin

Principio: **la API no autentica**. Montas las rutas detrás de tu middleware y el **tenant sale de la identidad ya autenticada** (tu `current_agency_id`), nunca del body o de la query. En `PUT /messages` (lote) el tenant de cada mensaje se **fuerza** al del llamador aunque el cliente mande otro (hay un test que lo prueba).

### 9.1 `httpapi/service.go` — la capa de aplicación (sin framework)

**`httpapi/service.go`**

```go
// Package httpapi expone la administración de traducciones por HTTP.
//
// Service contiene la lógica sin depender de ningún framework (es la capa de
// aplicación); NewHandler la monta sobre net/http y httpapi/gin sobre Gin.
// Este paquete NO hace autenticación: pon tu middleware delante y devuelve el
// tenant desde TenantFunc a partir de la identidad ya autenticada, nunca de
// un parámetro que el cliente pueda falsear.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	texttemplate "text/template"

	habla "github.com/lfcifuentes/habla"
)

var (
	// ErrUnauthorized: devuélvelo desde TenantFunc para responder 401.
	ErrUnauthorized = errors.New("httpapi: unauthorized")
	// ErrUnavailable: la operación no está configurada (501).
	ErrUnavailable = errors.New("httpapi: operation not configured")
)

// Status traduce un error a código HTTP.
func Status(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, habla.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, habla.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(err, ErrUnavailable):
		return http.StatusNotImplemented
	default:
		return http.StatusInternalServerError
	}
}

// PublicMessage es el texto que se devuelve al cliente: los errores de
// validación se muestran; los internos (SQL, disco) no.
func PublicMessage(err error) string {
	if Status(err) == http.StatusInternalServerError {
		return "internal error"
	}
	return err.Error()
}

// Config configura el Service.
type Config struct {
	Store habla.Store
	// Reload recarga el bundle del tenant (p. ej. pool.Reload). Opcional.
	Reload func(ctx context.Context, tenant string) error
	// Exporter escribe los archivos. Opcional.
	Exporter *habla.Exporter
	// AutoReload recarga tras cada Put/Delete; AutoExport además exporta.
	AutoReload bool
	AutoExport bool
	// Codecs para GET /files/{locale}.{ext}; por defecto solo JSON.
	Codecs []habla.Codec
	// TemplateFuncs: las funciones que pasas en LocalizeConfig.Funcs, para
	// que la validación de plantillas no rechace {{ miFunc . }}.
	TemplateFuncs texttemplate.FuncMap
	// SkipTemplateCheck desactiva la validación de plantillas al guardar.
	SkipTemplateCheck bool
	// MaxBulk limita PutMany (por defecto 1000).
	MaxBulk int
}

// Service son las operaciones de la API.
type Service struct{ cfg Config }

// NewService crea el Service.
func NewService(cfg Config) *Service {
	if cfg.MaxBulk <= 0 {
		cfg.MaxBulk = 1000
	}
	if len(cfg.Codecs) == 0 {
		cfg.Codecs = []habla.Codec{habla.JSON}
	}
	return &Service{cfg: cfg}
}

// Body es el cuerpo de PUT /locales/{locale}/messages/{key}.
type Body struct {
	Description string `json:"description"`
	Hash        string `json:"hash"`
	Zero        string `json:"zero"`
	One         string `json:"one"`
	Two         string `json:"two"`
	Few         string `json:"few"`
	Many        string `json:"many"`
	Other       string `json:"other"`
}

// ListQuery son los filtros de GET /messages.
type ListQuery struct {
	Locale, Prefix, Q string
	Limit, Offset     int
}

func (s *Service) check(m habla.Message) error {
	if s.cfg.SkipTemplateCheck {
		return nil
	}
	return m.CheckTemplates(s.cfg.TemplateFuncs)
}

func (s *Service) List(ctx context.Context, tenant string, q ListQuery) ([]habla.Message, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	return s.cfg.Store.List(ctx, habla.Filter{
		Tenant: tenant, Locale: q.Locale, KeyPrefix: q.Prefix, Search: q.Q, Limit: q.Limit, Offset: q.Offset,
	})
}

func (s *Service) Get(ctx context.Context, tenant, locale, key string) (habla.Message, error) {
	return s.cfg.Store.Get(ctx, habla.Ref{Tenant: tenant, Locale: locale, Key: key})
}

func (s *Service) Put(ctx context.Context, tenant, locale, key string, b Body) (habla.Message, error) {
	m := habla.Message{
		Tenant: tenant, Locale: locale, Key: key, Description: b.Description, Hash: b.Hash,
		Zero: b.Zero, One: b.One, Two: b.Two, Few: b.Few, Many: b.Many, Other: b.Other,
	}
	if err := m.Normalize(); err != nil {
		return m, err
	}
	if err := s.check(m); err != nil {
		return m, err
	}
	if err := s.cfg.Store.Upsert(ctx, m); err != nil {
		return m, err
	}
	if err := s.after(ctx, tenant); err != nil {
		return m, err
	}
	return s.cfg.Store.Get(ctx, m.Ref())
}

// PutMany guarda hasta MaxBulk mensajes de golpe. El tenant de cada mensaje
// se FUERZA al del llamador: lo que el cliente ponga en "tenant" se ignora.
func (s *Service) PutMany(ctx context.Context, tenant string, msgs []habla.Message) (int, error) {
	if len(msgs) == 0 {
		return 0, fmt.Errorf("%w: empty list", habla.ErrInvalid)
	}
	if len(msgs) > s.cfg.MaxBulk {
		return 0, fmt.Errorf("%w: at most %d messages per request", habla.ErrInvalid, s.cfg.MaxBulk)
	}
	for i := range msgs {
		msgs[i].Tenant = tenant
		if err := msgs[i].Normalize(); err != nil {
			return 0, err
		}
		if err := s.check(msgs[i]); err != nil {
			return 0, err
		}
	}
	if err := s.cfg.Store.Upsert(ctx, msgs...); err != nil {
		return 0, err
	}
	return len(msgs), s.after(ctx, tenant)
}

func (s *Service) Delete(ctx context.Context, tenant, locale, key string) error {
	if err := s.cfg.Store.Delete(ctx, habla.Ref{Tenant: tenant, Locale: locale, Key: key}); err != nil {
		return err
	}
	return s.after(ctx, tenant)
}

func (s *Service) Locales(ctx context.Context, tenant string) ([]string, error) {
	return s.cfg.Store.Locales(ctx, tenant)
}

// Reload recarga el bundle en memoria del tenant.
func (s *Service) Reload(ctx context.Context, tenant string) error {
	if s.cfg.Reload == nil {
		return ErrUnavailable
	}
	return s.cfg.Reload(ctx, tenant)
}

// Export escribe los archivos del tenant en disco.
func (s *Service) Export(ctx context.Context, tenant string) ([]habla.ExportedFile, error) {
	if s.cfg.Exporter == nil {
		return nil, ErrUnavailable
	}
	return s.cfg.Exporter.Export(ctx, tenant)
}

// Render devuelve el contenido del archivo de un locale sin escribirlo:
// file es "es-CO.json" (o .yaml/.toml si configuraste el codec).
func (s *Service) Render(ctx context.Context, tenant, file string) (data []byte, contentType string, err error) {
	dot := strings.LastIndex(file, ".")
	if dot <= 0 {
		return nil, "", fmt.Errorf("%w: expected <locale>.<ext>", habla.ErrInvalid)
	}
	locale, ext := file[:dot], file[dot+1:]
	var codec habla.Codec
	for _, c := range s.cfg.Codecs {
		if c.Extension() == ext {
			codec = c
		}
	}
	if codec == nil {
		return nil, "", fmt.Errorf("%w: unsupported format %q", habla.ErrInvalid, ext)
	}
	msgs, err := s.cfg.Store.List(ctx, habla.Filter{Tenant: tenant, Locale: locale})
	if err != nil {
		return nil, "", err
	}
	if len(msgs) == 0 {
		return nil, "", habla.ErrNotFound
	}
	data, err = habla.Render(msgs, codec)
	ct := "text/plain; charset=utf-8"
	if ext == "json" {
		ct = "application/json; charset=utf-8"
	}
	return data, ct, err
}

func (s *Service) after(ctx context.Context, tenant string) error {
	if s.cfg.AutoExport && s.cfg.Exporter != nil {
		if _, err := s.cfg.Exporter.Export(ctx, tenant); err != nil {
			return err
		}
	}
	if s.cfg.AutoReload && s.cfg.Reload != nil {
		return s.cfg.Reload(ctx, tenant)
	}
	return nil
}

// DecodeJSON lee como máximo 1 MiB y rechaza campos desconocidos.
func DecodeJSON(r io.Reader, v any) error {
	dec := json.NewDecoder(io.LimitReader(r, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%w: bad JSON body: %v", habla.ErrInvalid, err)
	}
	return nil
}
```

### 9.2 `httpapi/handler.go` — adaptador net/http (Go 1.22+)

**`httpapi/handler.go`**

```go
package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	habla "github.com/lfcifuentes/habla"
)

// TenantFunc resuelve el tenant de la petición (desde tu auth). Si devuelve
// error, la respuesta es 401 (con ErrUnauthorized) o el código que
// corresponda a ese error.
type TenantFunc func(r *http.Request) (string, error)

// NoTenant es el TenantFunc para apps sin multi-tenancy.
func NoTenant(*http.Request) (string, error) { return "", nil }

// NewHandler monta la API sobre net/http (Go 1.22+ patterns). Móntala con
// un prefijo: mux.Handle("/api/i18n/", http.StripPrefix("/api/i18n", h)).
//
//	GET    /messages?locale=&prefix=&q=&limit=&offset=
//	PUT    /messages                        (lote: [{"locale","key","other",...}])
//	GET    /locales
//	GET    /locales/{locale}/messages/{key...}
//	PUT    /locales/{locale}/messages/{key...}
//	DELETE /locales/{locale}/messages/{key...}
//	GET    /files/{locale}.{ext}            (contenido del archivo, sin escribir)
//	POST   /export                          (DB -> archivos)
//	POST   /reload                          (recarga el bundle en memoria)
func NewHandler(svc *Service, tenant TenantFunc) http.Handler {
	if tenant == nil {
		tenant = NoTenant
	}
	h := &handler{svc: svc, tenant: tenant}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /messages", h.wrap(h.list))
	mux.HandleFunc("PUT /messages", h.wrap(h.putMany))
	mux.HandleFunc("GET /locales", h.wrap(h.locales))
	mux.HandleFunc("GET /locales/{locale}/messages/{key...}", h.wrap(h.get))
	mux.HandleFunc("PUT /locales/{locale}/messages/{key...}", h.wrap(h.put))
	mux.HandleFunc("DELETE /locales/{locale}/messages/{key...}", h.wrap(h.del))
	mux.HandleFunc("GET /files/{file}", h.wrap(h.file))
	mux.HandleFunc("POST /export", h.wrap(h.export))
	mux.HandleFunc("POST /reload", h.wrap(h.reload))
	return mux
}

type handler struct {
	svc    *Service
	tenant TenantFunc
}

type reqFunc func(w http.ResponseWriter, r *http.Request, tenant string) (status int, body any, err error)

func (h *handler) wrap(fn reqFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenant, err := h.tenant(r)
		var status int
		var body any
		if err == nil {
			status, body, err = fn(w, r, tenant)
		}
		if err != nil {
			writeJSON(w, Status(err), map[string]string{"error": PublicMessage(err)})
			return
		}
		if body == nil {
			w.WriteHeader(status)
			return
		}
		if raw, ok := body.(rawBody); ok {
			w.Header().Set("Content-Type", raw.contentType)
			w.WriteHeader(status)
			_, _ = w.Write(raw.data)
			return
		}
		writeJSON(w, status, body)
	}
}

type rawBody struct {
	data        []byte
	contentType string
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (h *handler) list(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	q := r.URL.Query()
	lim, _ := strconv.Atoi(q.Get("limit"))
	off, _ := strconv.Atoi(q.Get("offset"))
	msgs, err := h.svc.List(r.Context(), tenant, ListQuery{
		Locale: q.Get("locale"), Prefix: q.Get("prefix"), Q: q.Get("q"), Limit: lim, Offset: off,
	})
	if err != nil {
		return 0, nil, err
	}
	if msgs == nil {
		msgs = []habla.Message{}
	}
	return http.StatusOK, map[string]any{"data": msgs}, nil
}

func (h *handler) putMany(w http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	var msgs []habla.Message
	if err := DecodeJSON(r.Body, &msgs); err != nil {
		return 0, nil, err
	}
	n, err := h.svc.PutMany(r.Context(), tenant, msgs)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, map[string]int{"saved": n}, nil
}

func (h *handler) locales(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	l, err := h.svc.Locales(r.Context(), tenant)
	if err != nil {
		return 0, nil, err
	}
	if l == nil {
		l = []string{}
	}
	return http.StatusOK, map[string]any{"data": l}, nil
}

func (h *handler) get(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	m, err := h.svc.Get(r.Context(), tenant, r.PathValue("locale"), r.PathValue("key"))
	return http.StatusOK, m, err
}

func (h *handler) put(w http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	var b Body
	if err := DecodeJSON(r.Body, &b); err != nil {
		return 0, nil, err
	}
	m, err := h.svc.Put(r.Context(), tenant, r.PathValue("locale"), r.PathValue("key"), b)
	return http.StatusOK, m, err
}

func (h *handler) del(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	err := h.svc.Delete(r.Context(), tenant, r.PathValue("locale"), r.PathValue("key"))
	return http.StatusNoContent, nil, err
}

func (h *handler) file(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	data, ct, err := h.svc.Render(r.Context(), tenant, r.PathValue("file"))
	return http.StatusOK, rawBody{data, ct}, err
}

func (h *handler) export(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	files, err := h.svc.Export(r.Context(), tenant)
	return http.StatusOK, map[string]any{"files": files}, err
}

func (h *handler) reload(_ http.ResponseWriter, r *http.Request, tenant string) (int, any, error) {
	err := h.svc.Reload(r.Context(), tenant)
	return http.StatusOK, map[string]string{"status": "reloaded"}, err
}
```

Montaje con prefijo:

```go
mux := http.NewServeMux()
mux.Handle("/api/i18n/", http.StripPrefix("/api/i18n", httpapi.NewHandler(svc, tenantFromAuth)))
```

### 9.3 `httpapi/gin/gin.go` — adaptador Gin

**`httpapi/gin/gin.go`**

```go
// Package ginapi monta httpapi.Service sobre Gin.
package ginapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	habla "github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/httpapi"
)

// TenantFunc resuelve el tenant desde el contexto de Gin (JWT, sesión,
// agencia actual...). nil = sin multi-tenancy.
type TenantFunc func(c *gin.Context) (string, error)

// Register registra las rutas en rg (un *gin.Engine o un *gin.RouterGroup,
// por ejemplo r.Group("/api/i18n", authMiddleware)). Las rutas son las
// mismas que httpapi.NewHandler.
func Register(rg gin.IRouter, svc *httpapi.Service, tenant TenantFunc) {
	h := &handler{svc: svc, tenant: tenant}
	rg.GET("/messages", h.wrap(h.list))
	rg.PUT("/messages", h.wrap(h.putMany))
	rg.GET("/locales", h.wrap(h.locales))
	rg.GET("/locales/:locale/messages/*key", h.wrap(h.get))
	rg.PUT("/locales/:locale/messages/*key", h.wrap(h.put))
	rg.DELETE("/locales/:locale/messages/*key", h.wrap(h.del))
	rg.GET("/files/:file", h.wrap(h.file))
	rg.POST("/export", h.wrap(h.export))
	rg.POST("/reload", h.wrap(h.reload))
}

type handler struct {
	svc    *httpapi.Service
	tenant TenantFunc
}

func (h *handler) wrap(fn func(c *gin.Context, tenant string) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		tenant := ""
		var err error
		if h.tenant != nil {
			tenant, err = h.tenant(c)
		}
		if err == nil {
			err = fn(c, tenant)
		}
		if err != nil {
			c.AbortWithStatusJSON(httpapi.Status(err), gin.H{"error": httpapi.PublicMessage(err)})
		}
	}
}

func key(c *gin.Context) string { return strings.TrimPrefix(c.Param("key"), "/") }

func (h *handler) list(c *gin.Context, tenant string) error {
	lim, _ := strconv.Atoi(c.Query("limit"))
	off, _ := strconv.Atoi(c.Query("offset"))
	msgs, err := h.svc.List(c.Request.Context(), tenant, httpapi.ListQuery{
		Locale: c.Query("locale"), Prefix: c.Query("prefix"), Q: c.Query("q"), Limit: lim, Offset: off,
	})
	if err != nil {
		return err
	}
	if msgs == nil {
		msgs = []habla.Message{}
	}
	c.JSON(http.StatusOK, gin.H{"data": msgs})
	return nil
}

func (h *handler) putMany(c *gin.Context, tenant string) error {
	var msgs []habla.Message
	if err := httpapi.DecodeJSON(c.Request.Body, &msgs); err != nil {
		return err
	}
	n, err := h.svc.PutMany(c.Request.Context(), tenant, msgs)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"saved": n})
	return nil
}

func (h *handler) locales(c *gin.Context, tenant string) error {
	l, err := h.svc.Locales(c.Request.Context(), tenant)
	if err != nil {
		return err
	}
	if l == nil {
		l = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"data": l})
	return nil
}

func (h *handler) get(c *gin.Context, tenant string) error {
	m, err := h.svc.Get(c.Request.Context(), tenant, c.Param("locale"), key(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, m)
	return nil
}

func (h *handler) put(c *gin.Context, tenant string) error {
	var b httpapi.Body
	if err := httpapi.DecodeJSON(c.Request.Body, &b); err != nil {
		return err
	}
	m, err := h.svc.Put(c.Request.Context(), tenant, c.Param("locale"), key(c), b)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, m)
	return nil
}

func (h *handler) del(c *gin.Context, tenant string) error {
	if err := h.svc.Delete(c.Request.Context(), tenant, c.Param("locale"), key(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *handler) file(c *gin.Context, tenant string) error {
	data, ct, err := h.svc.Render(c.Request.Context(), tenant, c.Param("file"))
	if err != nil {
		return err
	}
	c.Data(http.StatusOK, ct, data)
	return nil
}

func (h *handler) export(c *gin.Context, tenant string) error {
	files, err := h.svc.Export(c.Request.Context(), tenant)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"files": files})
	return nil
}

func (h *handler) reload(c *gin.Context, tenant string) error {
	if err := h.svc.Reload(c.Request.Context(), tenant); err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"status": "reloaded"})
	return nil
}
```

---

## 10. Modelo GORM y migración en Postgres

**Migración SQL** (`migrations/001_create_i18n_messages.up.sql`) — la recomendada en producción (golang-migrate, goose, atlas…):

**`migrations/001_create_i18n_messages.up.sql`**

```sql
-- PostgreSQL. Mismo esquema que crea store/gorm (AutoMigrate) y store/sql (Migrate).
CREATE TABLE IF NOT EXISTS i18n_messages (
  tenant      VARCHAR(64)  NOT NULL DEFAULT '',   -- '' = global; si no usas multi-tenancy, déjalo así
  locale      VARCHAR(35)  NOT NULL,              -- BCP 47: es, es-CO, pt-BR
  msg_key     VARCHAR(255) NOT NULL,              -- "auth.login", "cart.items"
  description TEXT         NOT NULL DEFAULT '',   -- contexto para traductores
  hash        VARCHAR(64)  NOT NULL DEFAULT '',   -- opcional: hash del texto fuente (goi18n merge)
  zero        TEXT         NOT NULL DEFAULT '',
  one         TEXT         NOT NULL DEFAULT '',
  two         TEXT         NOT NULL DEFAULT '',
  few         TEXT         NOT NULL DEFAULT '',
  many        TEXT         NOT NULL DEFAULT '',
  other       TEXT         NOT NULL,              -- forma obligatoria (respaldo de go-i18n)
  created_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant, locale, msg_key)
);

-- Opcional: acelera la búsqueda por texto en un panel de administración grande.
-- CREATE EXTENSION IF NOT EXISTS pg_trgm;
-- CREATE INDEX i18n_messages_other_trgm ON i18n_messages USING gin (lower(other) gin_trgm_ops);
```

**`migrations/001_create_i18n_messages.down.sql`**

```sql
DROP TABLE IF EXISTS i18n_messages;
```

**Modelo GORM** (está en `store/gorm/gorm.go`; el fragmento relevante):

```go
type Row struct {
	Tenant      string `gorm:"primaryKey;size:64;not null"`
	Locale      string `gorm:"primaryKey;size:35;not null"`
	Key         string `gorm:"column:msg_key;primaryKey;size:255;not null"`
	Description string `gorm:"type:text;not null"`
	Hash        string `gorm:"size:64;not null"`
	Zero, One, Two, Few, Many, Other string // todas type:text;not null
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
```

`store.AutoMigrate(ctx)` lo crea en desarrollo. Verifiqué en PostgreSQL 17.12 que produce las mismas columnas y la misma clave primaria `(tenant, locale, msg_key)` que el SQL de arriba. **Diferencias a tener en cuenta:** AutoMigrate deja `created_at`/`updated_at` sin `NOT NULL DEFAULT now()` (los llena GORM desde Go) y no pone los `DEFAULT ''` de las columnas de texto; el SQL manual sí. Elige **un** camino por entorno y no mezcles.

> Si quieres otro nombre de tabla: `gormstore.New(db, gormstore.WithTable("traducciones"))`.

---

## 11. Integrarlo en una app Gin con arquitectura hexagonal

El ejemplo está en `examples/hexagonal` y **lo ejecuté contra PostgreSQL 17** (salida real en la sección 12). Reparto de capas:

```text
domain          puerto Translator (+ tenant en el contexto)          no importa go-i18n, GORM ni Gin
app             caso de uso Welcome                                  solo conoce el puerto
adapter/i18n    implementa Translator con habla.Pool             ← adaptador de salida
adapter/httpin  router Gin, middleware de auth, ginapi.Register      ← adaptador de entrada
cmd/api         raíz de composición: BD → Store → Pool → Service → router
```

La regla SOLID/hexagonal: **tu dominio depende de `Translator`, no de go-i18n**. Si mañana cambias de librería, solo reescribes un adaptador.

### 11.1 Puerto (dominio)

**`examples/hexagonal/internal/domain/translator.go`**

```go
// Package domain define los puertos. No importa go-i18n, ni GORM, ni Gin.
package domain

import "context"

// Translator es el puerto de traducción que usa el dominio y los casos de uso.
type Translator interface {
	// T traduce key a lang. Si no existe devuelve la propia key (nunca falla).
	T(ctx context.Context, lang, key string, data map[string]any) string
	// Plural elige la forma plural (one/other/...) según count.
	Plural(ctx context.Context, lang, key string, count int, data map[string]any) string
}

type tenantKey struct{}

// WithTenant guarda en el contexto la agencia/tenant de la petición.
func WithTenant(ctx context.Context, tenant string) context.Context {
	return context.WithValue(ctx, tenantKey{}, tenant)
}

// TenantFrom devuelve el tenant del contexto ("" si no hay).
func TenantFrom(ctx context.Context) string {
	t, _ := ctx.Value(tenantKey{}).(string)
	return t
}
```

### 11.2 Caso de uso

**`examples/hexagonal/internal/app/welcome.go`**

```go
// Package app contiene casos de uso. Solo conoce el puerto domain.Translator.
package app

import (
	"context"

	"github.com/lfcifuentes/habla/examples/hexagonal/internal/domain"
)

type Welcome struct{ tr domain.Translator }

func NewWelcome(tr domain.Translator) *Welcome { return &Welcome{tr: tr} }

// Message arma el saludo y el aviso de pendientes en el idioma del usuario.
func (u *Welcome) Message(ctx context.Context, lang, name string, unread int) string {
	hi := u.tr.T(ctx, lang, "welcome.title", map[string]any{"Name": name})
	pending := u.tr.Plural(ctx, lang, "inbox.unread", unread, nil)
	return hi + " " + pending
}
```

### 11.3 Adaptador de salida (habla)

**`examples/hexagonal/internal/adapter/i18n/translator.go`**

```go
// Package i18nadapter implementa domain.Translator con habla.
package i18nadapter

import (
	"context"
	"log/slog"

	"github.com/nicksnyder/go-i18n/v2/i18n"

	habla "github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/examples/hexagonal/internal/domain"
)

type Translator struct {
	pool *habla.Pool
	log  *slog.Logger
}

var _ domain.Translator = (*Translator)(nil)

func New(pool *habla.Pool, log *slog.Logger) *Translator {
	return &Translator{pool: pool, log: log}
}

func (t *Translator) localize(ctx context.Context, lang, key string, count *int, data map[string]any) string {
	m, err := t.pool.For(ctx, domain.TenantFrom(ctx))
	if err != nil {
		t.log.Error("i18n manager", "err", err)
		return key
	}
	lc := &i18n.LocalizeConfig{MessageID: key, TemplateData: data}
	if count != nil {
		lc.PluralCount = *count
		if data == nil {
			lc.TemplateData = map[string]any{"Count": *count}
		}
	}
	out, err := m.Localize([]string{lang}, lc)
	if err != nil {
		// MessageNotFoundErr es normal mientras faltan traducciones: devolvemos la key.
		t.log.Warn("missing translation", "lang", lang, "key", key, "err", err)
		if out == "" {
			return key
		}
	}
	return out
}

func (t *Translator) T(ctx context.Context, lang, key string, data map[string]any) string {
	return t.localize(ctx, lang, key, nil, data)
}

func (t *Translator) Plural(ctx context.Context, lang, key string, count int, data map[string]any) string {
	return t.localize(ctx, lang, key, &count, data)
}
```

### 11.4 Adaptador de entrada (Gin)

`DevAuth` **simula** tu autenticación (Passport + `current_agency_id` en Laravel). Reemplázalo por la validación real de tu JWT. Lo que importa: `TenantFromGin` lee el tenant de la **identidad**, no de lo que mande el cliente.

**`examples/hexagonal/internal/adapter/httpin/router.go`**

```go
// Package httpin es el adaptador de entrada HTTP (Gin).
package httpin

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/lfcifuentes/habla/examples/hexagonal/internal/app"
	"github.com/lfcifuentes/habla/examples/hexagonal/internal/domain"
	"github.com/lfcifuentes/habla/httpapi"
	ginapi "github.com/lfcifuentes/habla/httpapi/gin"
)

const agencyKey = "current_agency_id"

// DevAuth SIMULA tu autenticación (en Laravel: Passport + current_agency_id).
// Acepta "Authorization: Bearer dev-admin" y toma la agencia de X-Agency-ID.
// REEMPLÁZALO por la validación real de tu JWT/sesión.
func DevAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer dev-admin" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		c.Set(agencyKey, c.GetHeader("X-Agency-ID")) // "" = traducciones globales
		c.Next()
	}
}

// TenantFromGin saca el tenant de la identidad ya autenticada, nunca del body ni de la query.
func TenantFromGin(c *gin.Context) (string, error) {
	v, ok := c.Get(agencyKey)
	if !ok {
		return "", httpapi.ErrUnauthorized
	}
	return v.(string), nil
}

func NewRouter(welcome *app.Welcome, i18nSvc *httpapi.Service) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())

	// API pública del producto: usa el caso de uso con el tenant en el contexto.
	r.GET("/welcome", func(c *gin.Context) {
		ctx := domain.WithTenant(c.Request.Context(), c.GetHeader("X-Agency-ID"))
		unread, _ := strconv.Atoi(c.DefaultQuery("unread", "0"))
		lang := c.DefaultQuery("lang", "es")
		c.JSON(http.StatusOK, gin.H{"message": welcome.Message(ctx, lang, c.DefaultQuery("name", "Luis"), unread)})
	})

	// API de administración de traducciones, protegida.
	ginapi.Register(r.Group("/admin/i18n", DevAuth()), i18nSvc, TenantFromGin)
	return r
}
```

### 11.5 Raíz de composición

**`examples/hexagonal/cmd/api/main.go`**

```go
// Ejemplo ejecutable: Gin + GORM + habla con arquitectura hexagonal.
//
//	DATABASE_URL=postgres://user:pass@localhost:5432/app?sslmode=disable go run ./examples/hexagonal/cmd/api
//
// Sin DATABASE_URL usa un SQLite local (./example.db).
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

	habla "github.com/lfcifuentes/habla"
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

	// 1. Base de datos
	var dial gorm.Dialector = sqlite.Open("example.db")
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		dial = postgres.Open(dsn)
	}
	db, err := gorm.Open(dial, &gorm.Config{})
	if err != nil {
		log.Error("db", "err", err)
		os.Exit(1)
	}

	// 2. Store + migración (en producción: tu migración versionada con el SQL de la guía)
	store := gormstore.New(db)
	if err := store.AutoMigrate(ctx); err != nil {
		log.Error("migrate", "err", err)
		os.Exit(1)
	}

	// 3. Siembra inicial: archivos -> base de datos, solo si la base está vacía
	if existing, _ := store.List(ctx, habla.Filter{Limit: 1}); len(existing) == 0 {
		if res, err := habla.ImportDir(ctx, store, "locales", "", habla.ImportOptions{}); err == nil {
			log.Info("seeded from files", "result", res)
		}
	}

	// 4. Pool de managers (uno por agencia) con recarga automática entre réplicas
	pool := habla.NewPool(habla.Options{Store: store, DefaultLanguage: language.Spanish})
	go pool.Watch(ctx, 5*time.Second, func(err error) { log.Error("i18n watch", "err", err) })

	// 5. Servicio de administración: DB -> bundle en memoria -> archivos
	svc := httpapi.NewService(httpapi.Config{
		Store:      store,
		Reload:     pool.Reload,
		Exporter:   &habla.Exporter{Store: store, Dir: "locales-out", Prune: true},
		AutoReload: true,
	})

	// 6. Caso de uso + adaptadores
	welcome := app.NewWelcome(i18nadapter.New(pool, log))
	router := httpin.NewRouter(welcome, svc)

	go func() { <-ctx.Done(); os.Exit(0) }()
	log.Info("listening on :8080")
	if err := router.Run(":8080"); err != nil {
		log.Error("server", "err", err)
	}
}
```

Para correrlo (desde la carpeta `examples/hexagonal`, para que encuentre `./locales`):

```bash
cd examples/hexagonal
# con Postgres
DATABASE_URL='postgres://user:pass@localhost:5432/app?sslmode=disable' go run ./cmd/api
# sin DATABASE_URL usa SQLite (./example.db)
```

---

## 12. Endpoints de la API

Prefijo en el ejemplo: `/admin/i18n`. Todos bajo tu middleware de auth.

| Método | Ruta | Para qué | Respuesta |
|---|---|---|---|
| GET | `/messages?locale=&prefix=&q=&limit=&offset=` | Listar/buscar (límite por defecto 200, máx. 1000) | `{"data":[…]}` |
| PUT | `/messages` | Lote (máx. 1000). Cuerpo: `[{"locale","key","other",…}]` | `{"saved":n}` |
| GET | `/locales` | Locales con mensajes del tenant | `{"data":["en","es"]}` |
| GET | `/locales/{locale}/messages/{key...}` | Leer uno | mensaje / 404 |
| PUT | `/locales/{locale}/messages/{key...}` | Crear o actualizar | mensaje guardado |
| DELETE | `/locales/{locale}/messages/{key...}` | Borrar | 204 / 404 |
| GET | `/files/{locale}.{ext}` | Vista previa del archivo, **sin escribirlo** | contenido del archivo |
| POST | `/export` | DB → archivos en disco | `{"files":[{path,locale,messages,changed}]}` |
| POST | `/reload` | Reconstruir el bundle en memoria | `{"status":"reloaded"}` |

Códigos: `400` validación (locale inválido, falta `other`, JSON malo, campo desconocido, plantilla rota), `401` sin identidad, `404` no existe, `501` operación no configurada, `500` error interno (el mensaje real **no** se envía al cliente).

Cuerpo de `PUT .../messages/{key}` (campos desconocidos → 400):

```json
{
  "description": "Ítems en el carrito (contexto para traductores)",
  "one":   "{{.Count}} ítem",
  "other": "{{.Count}} ítems"
}
```

### Salida real del ejemplo (PostgreSQL 17.12, ejecutado el 14-dic-2026)

```text
$ curl "localhost:8080/welcome?unread=1&name=Luis"
{"message":"¡Hola, Luis! Tienes 1 mensaje sin leer."}

$ curl "localhost:8080/welcome?unread=3&lang=en"
{"message":"Hello, Luis! You have 3 unread messages."}

$ curl -i localhost:8080/admin/i18n/messages            # sin token
HTTP/1.1 401 Unauthorized

# Override para la agencia 7 (el tenant sale del header X-Agency-ID del DevAuth)
$ curl -X PUT -H "Authorization: Bearer dev-admin" -H "X-Agency-ID: 7" \
    -d '{"other":"¡Bienvenido a la agencia 7, {{.Name}}!"}' \
    localhost:8080/admin/i18n/locales/es/messages/welcome.title
{"tenant":"7","locale":"es","key":"welcome.title","other":"¡Bienvenido a la agencia 7, {{.Name}}!","updated_at":"…"}

$ curl -H "X-Agency-ID: 7" "localhost:8080/welcome?unread=0"     # AutoReload: ya se ve, sin reiniciar
{"message":"¡Bienvenido a la agencia 7, Luis! Tienes 0 mensajes sin leer."}

$ curl "localhost:8080/welcome?unread=0"                         # el global no cambió
{"message":"¡Hola, Luis! Tienes 0 mensajes sin leer."}

$ curl -X POST -H "Authorization: Bearer dev-admin" -H "X-Agency-ID: 7" localhost:8080/admin/i18n/export
{"files":[{"path":"locales-out/7/es.json","tenant":"7","locale":"es","messages":1,"changed":true}]}

$ cat locales-out/en.json                                        # tras exportar el global
{
  "inbox.unread": {
    "one": "You have {{.Count}} unread message.",
    "other": "You have {{.Count}} unread messages."
  },
  "welcome.title": "Hello, {{.Name}}!"
}

$ curl -X PUT -H "Authorization: Bearer dev-admin" -d '{"other":"{{.Name"}' localhost:8080/admin/i18n/locales/es/messages/x
{"error":"habla: invalid input: message \"x\", form \"other\": template: x:1: unclosed action"}
```

---

## 13. Flujo de exportación y recarga en caliente

**Camino completo cuando alguien edita una traducción:**

1. `PUT /locales/es/messages/welcome.title` → `Service.Put` valida (locale, `other`, plantilla) → `Store.Upsert` (transacción).
2. `AutoReload: true` → `pool.Reload(ctx, tenant)` → bundle **nuevo** → swap atómico. Desde ese instante las peticiones nuevas ven el texto nuevo. Las que ya tenían un Localizer siguen con el bundle anterior hasta terminar (por eso se crea el Localizer por petición).
3. `POST /export` (o `AutoExport: true`) → `Exporter.Export` escribe `locales/{lang}.json` de forma atómica y devuelve qué archivos **cambiaron**. Con `Prune: true` borra los archivos de locales que ya no existen en la BD (solo archivos con la extensión del codec y nombre de locale válido).

**Varias réplicas.** `AutoReload` solo recarga la réplica que atendió la petición. Las demás se enteran con `Watch`:

```go
go pool.Watch(ctx, 5*time.Second, func(err error) { log.Error("i18n watch", "err", err) })
```

Cada 5 s consulta `Store.Version(tenant)` (`COUNT(*)` + `MAX(updated_at)`, una consulta barata) y recarga **solo si cambió**. Es una heurística: detecta altas, ediciones y casi todos los borrados, pero no es un checksum. Alternativas para más adelante: `LISTEN/NOTIFY` de Postgres o un contador en Redis (roadmap).

**Sembrar la BD desde archivos** (primer arranque, o migrar de un proyecto que ya tenía `locales/*.json`):

```go
res, err := habla.ImportDir(ctx, store, "locales", "", habla.ImportOptions{Overwrite: false})
// res = {Files:2 Created:4 Updated:0 Skipped:0}
```

`Overwrite: false` conserva lo que ya editaron en la base (útil para re-sembrar sin pisar). Con `Overwrite: true` el archivo gana.

**Exportar en CI/deploy** (para versionar en git o empaquetar en la imagen):

```go
ex := &habla.Exporter{Store: store, Dir: "locales", Prune: true}
files, err := ex.ExportAll(ctx) // global + todos los tenants (carpeta por tenant)
```

---

## 14. Multi-tenancy (multi-agencia)

Opcional: si no lo usas, deja el tenant en `""` y olvida este capítulo.

- Columna `tenant` (`""` = global). Para tu Laravel multi-agencia: `tenant = strconv.Itoa(current_agency_id)` (o su UUID).
- **Herencia:** `pool.For(ctx, "7")` devuelve un Manager con los mensajes globales y, encima, los de la agencia 7. La agencia solo guarda lo que **sobrescribe**; el resto lo hereda. Si cambias un texto global, `pool.Reload(ctx, "")` recarga también a los tenants ya creados.
- **Archivos:** el global va en `locales/es.json`; el de una agencia en `locales/7/es.json`.
- **Aislamiento:** todas las consultas filtran por tenant **exacto**. El tenant lo decide `TenantFunc` desde tu auth. Probado: un admin de la agencia A que manda `"tenant":"B"` en el lote termina escribiendo en A.
- Límite del tenant: `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$` (se usa como carpeta).

---

## 15. Seguridad

| Riesgo | Qué hace la librería | Qué haces tú |
|---|---|---|
| Acceso a la API | Nada: **no autentica** | Middleware de auth y roles (solo admins) |
| Fuga entre tenants | Tenant solo desde `TenantFunc`; se fuerza en lote | Sacarlo de la identidad, no del request |
| Path traversal al exportar | Tenant restringido a slug; locale canonicalizado por `x/text/language` | No uses el tenant de otras formas en rutas |
| Plantillas con datos peligrosos | `text/template` solo ve lo que le pases como TemplateData | **No pases structs con métodos sensibles**; pasa `map[string]any` simples |
| Plantillas rotas en producción | `CheckTemplates` rechaza con 400 al guardar | Pasa tus `TemplateFuncs` para que no rechace funciones propias |
| XSS | Los textos se guardan tal cual (puede haber HTML) | **Escapa al renderizar** en HTML (`html/template` o escapado en el front) |
| DoS por cuerpo gigante | Máx. 1 MiB por petición, 1000 mensajes por lote, 1000 por página | Rate limit en tu gateway |
| Fuga de errores internos | Los 500 devuelven solo "internal error" | Registra el error real en tus logs |
| SQL injection | Consultas parametrizadas; la tabla (única parte interpolada) se valida con regex | No pases nombres de tabla del usuario |

---

## 16. Tests

```bash
go build ./... && go vet ./... && go test -race -count=1 ./...
# contra un PostgreSQL real:
HABLA_PG_DSN='postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable' \
  go test -tags integration -count=1 ./store/...
```

**Resultado en esta caja (14-dic-2026, Go 1.27.3 linux/amd64, go-i18n v2.7.0, GORM v1.31.2, Gin v1.12.0):**

- `go build ./...` ✅ · `go vet ./...` ✅ · `gofmt -l .` sin diferencias ✅
- `go test -race -count=1 ./...` ✅ — 79 casos de prueba pasan (cobertura: núcleo 78,9 %, gorm 88,8 %, sql 87,8 %, httpapi 82 %).
- `go test -tags integration ./store/...` contra **PostgreSQL 17.12** (binarios embebidos de zonky.io, no un Postgres de sistema) ✅ — los adaptadores GORM y SQL pasan los 12 casos de contrato.
- Ejemplo hexagonal ejecutado contra ese Postgres y probado con curl (sección 12) ✅.

Qué cubren los tests:

| Test | Qué demuestra |
|---|---|
| `storetest.Run` (×4 adaptadores, +2 en Postgres) | roundtrip con los 6 plurales, upsert, lote con duplicados, validación atómica, locale canónico, filtros/orden/paginación, tenants, versión, Unicode/HTML/barras |
| `manager_test` | carga y plurales, recarga publica bundle **nuevo**, recarga fallida conserva el viejo, tenant sobrescribe global, Pool, Watch solo recarga si cambió, concurrencia (`-race`) |
| `export_test` | go-i18n **carga de verdad** los archivos exportados, ida y vuelta archivo→BD→archivo, no reescribe si no cambió, carpeta por tenant y Prune, importación aplana claves anidadas, `Overwrite`, validaciones |
| codecs YAML/TOML | ida y vuelta con el parser real de go-i18n, incluidas claves con puntos y claves reservadas (`other`, `one`) |
| `httpapi` y Gin | CRUD, 401/400/404/501, el tenant sale de la auth y no del body, 500 sin detalles |

---

## 17. Cómo publicarlo

### 17.1 Nombre y repositorio

- Crea el repo en GitHub (p. ej. `github.com/<tu-usuario>/habla`; el nombre es libre, revisa que no choque en pkg.go.dev). Sustituye el placeholder (sección 5).
- Descripción corta: *"Database-backed translations for go-i18n v2: store, hot reload, HTTP API and locale-file export."* Topics: `go`, `golang`, `i18n`, `l10n`, `go-i18n`, `gorm`, `gin`.

### 17.2 README

El borrador completo (inglés) está en `README.md`. Esquema:

1. Una línea + aviso "no es un fork".
2. Diagrama del flujo.
3. Features.
4. Install (`go get`).
5. Quick start (30 líneas, copy-paste).
6. Tabla de endpoints.
7. Formato de archivos.
8. Comparación con alternativas (honesta, con enlaces).
9. Estado y limitaciones.
10. Desarrollo/tests, licencia.

Añade además: `CHANGELOG.md` (Keep a Changelog), `CONTRIBUTING.md` (cómo correr tests y el Postgres de integración) y `SECURITY.md` (cómo reportar vulnerabilidades — importante porque es una API de administración).

### 17.3 Licencia: MIT (recomendada) o Apache-2.0

- go-i18n usa **MIT** (el `LICENSE` de v2.7.0 que descargué lleva el texto de permiso estándar de MIT, con copyright de Nick Snyder). Con MIT tu librería encaja sin fricción en el ecosistema y es lo más común en Go.
- Apache-2.0 añade una concesión explícita de patentes y cláusula de marca; útil si esperas contribuciones de empresas. Para una librería pequeña, MIT es suficiente.
- Ya incluí `LICENSE` (MIT) con el nombre como **placeholder**: pon el titular real. pkg.go.dev solo muestra la documentación de módulos con licencia redistribuible reconocida, así que el archivo debe llamarse `LICENSE` y llevar el texto estándar sin editar.

### 17.4 Versionado (semver) y tags

```bash
git init && git add . && git commit -m "feat: initial release"
git tag v0.1.0
git push origin main --tags
```

- **`v0.x`** mientras la API pueda cambiar (rompe cuando quieras, avisa en el CHANGELOG). Pasa a **`v1.0.0`** cuando `Store`, `Message`, `Manager` y la API HTTP estén estables; después, un cambio incompatible exige `v2` con ruta `/v2`.
- Tags con prefijo `v` (`v0.1.0`). Pre-releases: `v0.2.0-rc.1`.
- **Un solo módulo (lo actual)** → un tag sirve para todo. Si luego separas los adaptadores en módulos propios (roadmap), los tags llevan el subdirectorio: `store/gorm/v0.1.0`.
- No fuerces `go 1.27` en el `go.mod` (ver sección 5).

### 17.5 pkg.go.dev

No hay que "registrar" nada: pkg.go.dev indexa módulos públicos cuando alguien los pide al proxy. Tras subir el tag:

```bash
GOPROXY=https://proxy.golang.org go list -m github.com/<tu-usuario>/habla@v0.1.0
```

o visita `https://pkg.go.dev/github.com/<tu-usuario>/habla@v0.1.0` y pulsa "Request". ⚠️ No lo pude probar porque el repo aún no existe. Para que la página salga bien: comentario de paquete en `doc.go` (ya está), `Example` ejecutable (`example_test.go`, ya está) y licencia reconocida.

### 17.6 GitHub Actions (CI)

Ya está en `.github/workflows/ci.yml`: build, vet, formato, tests con `-race` y tests contra un servicio Postgres 17.

**`.github/workflows/ci.yml`**

```yaml
name: CI

on:
  push:
    branches: [main]
  pull_request:

jobs:
  test:
    runs-on: ubuntu-latest
    strategy:
      matrix:
        go: ["1.26", "stable"]
    services:
      postgres:
        image: postgres:17
        env:
          POSTGRES_PASSWORD: postgres
        ports: ["5432:5432"]
        options: >-
          --health-cmd "pg_isready -U postgres"
          --health-interval 5s --health-timeout 5s --health-retries 10
    env:
      HABLA_PG_DSN: postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: ${{ matrix.go }}
      - run: go build ./...
      - run: go vet ./...
      - name: Format
        run: test -z "$(gofmt -l .)"
      - name: Tests (SQLite + race)
        run: go test -race -count=1 ./...
      - name: Tests against PostgreSQL
        run: go test -tags integration -count=1 ./store/...
```

⚠️ **No he ejecutado este workflow** (no hay repo en GitHub aún). La matriz usa Go `1.26` y `stable`; yo solo probé con Go 1.27.3, así que la fila `1.26` es una suposición razonable (go-i18n exige 1.26) pero sin verificar. Añade después `golangci-lint` y Dependabot (`.github/dependabot.yml` para `gomod` y `github-actions`).

### 17.7 Checklist antes del primer tag

- [ ] Reemplazar el módulo placeholder y el titular del LICENSE.
- [ ] Repetir la búsqueda de prior art (sección 2).
- [ ] `go mod tidy` y comprobar `go 1.26.0` en `go.mod`.
- [ ] CI en verde en GitHub.
- [ ] README final + `CHANGELOG.md` + `SECURITY.md`.
- [ ] Abrir el issue/discussion de la sección 18 (mejor **después** de tener el repo público para poder enlazarlo).
- [ ] Tag `v0.1.0` y solicitar indexación en pkg.go.dev.

---

## 18. Borrador de issue/discussion para go-i18n (en inglés)

> Va en **Discussions → Show and tell / Ideas** (o un issue si no hay Discussions). **No lo he publicado**: es un borrador para que lo revises. Publícalo cuando el repo sea público.

**Title:** Companion library for database-backed messages (with hot reload and file export) — feedback welcome

**Body:**

```markdown
Hi Nick, and thanks for go-i18n — it's the library we use in production.

I'm building a small companion library (not a fork) for a use case that comes up often in
multi-tenant / CMS-style apps: keeping messages in a database, letting non-developers edit
them through an API, and still producing the plain go-i18n message files
(es.json / es.yaml / es.toml).

Repo: https://github.com/<user>/habla   (pre-1.0)

What it does:
- A Store interface (list/get/upsert/delete) with GORM, database/sql, file and in-memory adapters.
  Messages keep all CLDR plural forms plus description and hash.
- A Manager that builds a **new** *i18n.Bundle from the store and publishes it with an
  atomic pointer swap, so readers never see a bundle being modified.
- An exporter that writes locales/{lang}.{json,yaml,toml} atomically, and an importer that
  uses i18n.ParseMessageFileBytes, so nested keys are flattened exactly as go-i18n does.
- Optional net/http and Gin handlers for CRUD, export and reload.

It only uses the public API: NewBundle, Bundle.AddMessages, ParseMessageFileBytes,
NewLocalizer, and i18n.Message.

Questions:
1. Is building a fresh bundle and swapping it the pattern you'd recommend for reloading
   messages at runtime? The docs say a Bundle isn't safe to modify while Localizers read it
   (I also noticed #54 and #188 about concurrency). A short note in the README on the
   recommended approach would help people avoid races.
2. To write a message back to a file I had to re-implement the "string vs. object" shape that
   the parser accepts (a plain string when only "other" is set; an object otherwise, and always
   an object for keys that collide with reserved words such as "other" or "one"). Would you be
   open to exposing a helper for that (e.g. a marshal-friendly representation of i18n.Message),
   or do you prefer that tools implement it themselves?
3. Would you be open to listing third-party integrations like this one in the README
   (e.g. a "Related projects" section) once it has a stable release? No problem at all if not.

I searched GitHub and pkg.go.dev before starting. The closest projects I found were
arthurkushman/intl (DB-backed translations rendered with go-i18n, last published 2022) and
standalone translation-management servers such as parrot and glossa. If I missed something that
already covers this, I'd much rather contribute there.

Thanks!
```

(Antes de publicarlo comprueba que #54 y #188 siguen siendo relevantes: yo solo vi sus títulos en resultados de búsqueda, no su contenido.)

---

## 19. Roadmap

**v0.1 (lo que hay ahora)** — núcleo, 4 adaptadores, JSON/YAML/TOML, API net/http + Gin, multi-tenant, ejemplo hexagonal.

**v0.2**
- Separar adaptadores en **módulos propios** (`store/gorm/go.mod`, `httpapi/gin/go.mod`…) para que el `go.mod` del usuario no liste GORM/Gin si no los usa.
- `Store` compuesto: **BD primaria + archivos de respaldo** (arrancar aunque la BD no responda).
- Notificación entre réplicas por `LISTEN/NOTIFY` de Postgres (en vez de polling).
- Persistir `LeftDelim`/`RightDelim`.
- Importar/exportar con el layout `locales/{lang}/translation.json` usando `Bundle.ParseMessageBytes` (v2.7.0).

**v0.3**
- Adaptador MySQL/MariaDB para `store/sql` (upsert `ON DUPLICATE KEY`).
- Historial de cambios por mensaje (quién/cuándo) y *soft delete*.
- Estado de traducción (`draft`/`reviewed`/`published`) y exportar solo lo publicado.
- Detección de **traducciones faltantes** por locale respecto al idioma base, y verificación de variables de plantilla (`{{.Name}}` presentes en todos los idiomas).

**v0.4+**
- Panel web mínimo (embebido con `embed`) y comando CLI `habla` para import/export/diff.
- Métricas y trazas (OpenTelemetry) en Reload/Export.
- Hook opcional de traducción automática (Gemini/DeepL).

**v1.0** cuando `Store`, `Message`, `Manager` y la API HTTP lleven un tiempo sin cambios incompatibles y haya usuarios reales.

---

## 20. Limitaciones y lo que NO verifiqué

**Verificado en esta caja** ✅: compilación, vet, gofmt, 79 tests con `-race` (SQLite en Go puro), contrato contra PostgreSQL 17.12, ejemplo hexagonal con curl, carga real de los archivos exportados con `LoadMessageFile` de go-i18n v2.7.0, firmas de la API de go-i18n leídas del código fuente de v2.7.0.

**No verificado ⚠️**

- **GitHub Actions** (no ejecutado) y **Go 1.26.x** (solo probé con 1.27.3).
- **pkg.go.dev**: el flujo de indexación es el documentado, pero no lo probé (no hay repo).
- **MySQL/MariaDB/SQL Server**: no soportados por `store/sql`; con GORM no lo probé.
- **Windows/macOS**: tests solo en Linux. `AtomicWriteFile` usa `os.Rename` sobre un archivo existente; en Windows puede fallar si otro proceso tiene el archivo abierto.
- **Prior art**: búsqueda web, no exhaustiva. No verifiqué el mantenimiento de qor/i18n ni lo que hacen parrot/glossa/go-translation-api más allá de su descripción.
- Los issues #54 y #188 de go-i18n: solo vi sus títulos.
- **Rendimiento**: no medí. `Reload` lee **todos** los mensajes del tenant (cientos de miles de filas serían lentos); para catálogos enormes habría que cargar por demanda.

**Limitaciones de diseño**

- Plantillas con delimitadores propios (`LeftDelim`/`RightDelim`) no se guardan.
- `Version()` es una heurística (filas + último `updated_at`), no un checksum.
- La búsqueda `q=` en SQLite solo ignora mayúsculas en ASCII.
- `store/file`: un único proceso escribe; si falla el disco tras guardar en memoria, hay que llamar a `Refresh`.
- Todo está en un módulo: aunque compilas solo lo que importas, el `go.mod` lista GORM, Gin y drivers.
- `ImportBytes` no limita el tamaño del archivo (lo decide quien lo llama; la API HTTP no expone importación a propósito).
- Una clave que se llame como un campo reservado (`other`, `id`…) funciona al exportar (se escribe como objeto), pero otros programas que lean esos archivos a mano deben saberlo.

---

## 21. Apéndice: código de los tests

<details><summary>manager_test.go</summary>

**`manager_test.go`**

```go
package habla_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"

	habla "github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

var ctx = context.Background()

func seed(t *testing.T, st habla.Store, msgs ...habla.Message) {
	t.Helper()
	if err := st.Upsert(ctx, msgs...); err != nil {
		t.Fatal(err)
	}
}

func tr(t *testing.T, m *habla.Manager, lang, id string, count any) string {
	t.Helper()
	got, err := m.Localize([]string{lang}, &i18n.LocalizeConfig{
		MessageID: id, PluralCount: count, TemplateData: map[string]any{"Name": "Luis", "Count": count},
	})
	if err != nil {
		t.Fatalf("localize %s/%s: %v", lang, id, err)
	}
	return got
}

func TestManagerLoadsMessagesAndPlurals(t *testing.T) {
	st := memstore.New()
	seed(t, st,
		habla.Message{Locale: "es", Key: "hello", Other: "Hola, {{.Name}}"},
		habla.Message{Locale: "es", Key: "items", One: "{{.Count}} ítem", Other: "{{.Count}} ítems"},
	)
	m, err := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	if err != nil {
		t.Fatal(err)
	}
	if got := tr(t, m, "es", "hello", nil); got != "Hola, Luis" {
		t.Errorf("hello = %q", got)
	}
	if got := tr(t, m, "es", "items", 1); got != "1 ítem" {
		t.Errorf("items(1) = %q", got)
	}
	if got := tr(t, m, "es", "items", 3); got != "3 ítems" {
		t.Errorf("items(3) = %q", got)
	}
	if info := m.Info(); info.Messages != 2 || len(info.Locales) != 1 || info.Locales[0] != "es" {
		t.Errorf("info = %+v", info)
	}
}

func TestReloadPicksUpChanges(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola"})
	m, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	old := m.Bundle()

	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Buenas"})
	if got := tr(t, m, "es", "hello", nil); got != "Hola" {
		t.Fatalf("before Reload it must still serve the old bundle, got %q", got)
	}
	if err := m.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := tr(t, m, "es", "hello", nil); got != "Buenas" {
		t.Errorf("after Reload = %q", got)
	}
	if m.Bundle() == old {
		t.Error("Reload must publish a NEW bundle, not mutate the old one")
	}
}

type flakyStore struct {
	*memstore.Store
	fail atomic.Bool
}

func (f *flakyStore) List(c context.Context, fl habla.Filter) ([]habla.Message, error) {
	if f.fail.Load() {
		return nil, errors.New("db down")
	}
	return f.Store.List(c, fl)
}

func TestFailedReloadKeepsPreviousBundle(t *testing.T) {
	st := &flakyStore{Store: memstore.New()}
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola"})
	m, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	st.fail.Store(true)
	if err := m.Reload(ctx); err == nil {
		t.Fatal("expected error")
	}
	if got := tr(t, m, "es", "hello", nil); got != "Hola" {
		t.Errorf("must keep serving old bundle, got %q", got)
	}
}

func TestTenantOverridesGlobal(t *testing.T) {
	st := memstore.New()
	seed(t, st,
		habla.Message{Locale: "es", Key: "welcome", Other: "Bienvenido"},
		habla.Message{Locale: "es", Key: "bye", Other: "Adiós"},
		habla.Message{Tenant: "acme", Locale: "es", Key: "welcome", Other: "Bienvenido a Acme"},
	)
	global, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	acme, err := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish, Tenant: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if got := tr(t, global, "es", "welcome", nil); got != "Bienvenido" {
		t.Errorf("global = %q", got)
	}
	if got := tr(t, acme, "es", "welcome", nil); got != "Bienvenido a Acme" {
		t.Errorf("acme override = %q", got)
	}
	if got := tr(t, acme, "es", "bye", nil); got != "Adiós" {
		t.Errorf("acme must inherit global keys, got %q", got)
	}
}

func TestPoolReloadGlobalRefreshesTenants(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "bye", Other: "Adiós"})
	p := habla.NewPool(habla.Options{Store: st, DefaultLanguage: language.Spanish})
	acme, err := p.For(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	seed(t, st, habla.Message{Locale: "es", Key: "bye", Other: "Chao"})
	if err := p.Reload(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if got := tr(t, acme, "es", "bye", nil); got != "Chao" {
		t.Errorf("tenant manager should see the new global text, got %q", got)
	}
}

type countingStore struct {
	*memstore.Store
	lists atomic.Int64
}

func (c *countingStore) List(cx context.Context, f habla.Filter) ([]habla.Message, error) {
	c.lists.Add(1)
	return c.Store.List(cx, f)
}

func TestWatchReloadsOnlyWhenVersionChanges(t *testing.T) {
	st := &countingStore{Store: memstore.New()}
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola"})
	m, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	base := st.lists.Load()

	c, cancel := context.WithCancel(ctx)
	defer cancel()
	go m.Watch(c, 5*time.Millisecond, func(err error) { t.Errorf("watch: %v", err) })

	time.Sleep(60 * time.Millisecond)
	if n := st.lists.Load(); n != base {
		t.Errorf("no changes => no reloads, but List was called %d extra times", n-base)
	}
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Buenas"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if tr(t, m, "es", "hello", nil) == "Buenas" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("Watch did not reload after a change")
}

func TestConcurrentReloadAndLocalize(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola"})
	m, _ := habla.NewManager(ctx, habla.Options{Store: st, DefaultLanguage: language.Spanish})
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					if _, err := m.Localizer("es").Localize(&i18n.LocalizeConfig{MessageID: "hello"}); err != nil {
						t.Error(err)
						return
					}
				}
			}
		}()
	}
	for i := 0; i < 50; i++ {
		seed(t, st, habla.Message{Locale: "es", Key: "hello", Other: "Hola " + string(rune('a'+i%26))})
		if err := m.Reload(ctx); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
}
```

</details>

<details><summary>export_test.go</summary>

**`export_test.go`**

```go
package habla_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"

	habla "github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestJSONCodecRoundTripWithRealGoI18nParser(t *testing.T) {
	storetest.CodecRoundTrip(t, habla.JSON)
}

func TestExportWritesFilesThatGoI18nLoads(t *testing.T) {
	st := memstore.New()
	seed(t, st, storetest.SampleMessages()...)
	seed(t, st, habla.Message{Locale: "en", Key: "hello", Other: "Hello, {{.Name}}"})
	dir := t.TempDir()
	ex := &habla.Exporter{Store: st, Dir: dir}
	files, err := ex.Export(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %+v", files)
	}
	b := i18n.NewBundle(language.Spanish)
	for _, f := range files {
		if _, err := b.LoadMessageFile(f.Path); err != nil {
			t.Fatalf("go-i18n cannot load %s: %v", f.Path, err)
		}
	}
	loc := i18n.NewLocalizer(b, "es-CO")
	got, err := loc.Localize(&i18n.LocalizeConfig{MessageID: "cart.items", PluralCount: 1, TemplateData: map[string]any{"Count": 1}})
	if err != nil || got != "1 ítem" {
		t.Errorf("plural from file = %q, %v", got, err)
	}
	got, _ = i18n.NewLocalizer(b, "en").Localize(&i18n.LocalizeConfig{MessageID: "hello", TemplateData: map[string]string{"Name": "Luis"}})
	if got != "Hello, Luis" {
		t.Errorf("en = %q", got)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "es-CO.json"))
	if strings.Contains(string(raw), "\\u003c") {
		t.Errorf("HTML must not be escaped in the file:\n%s", raw)
	}
}

func TestExportImportRoundTripThroughFiles(t *testing.T) {
	src := memstore.New()
	seed(t, src, storetest.SampleMessages()...)
	dir := t.TempDir()
	if _, err := (&habla.Exporter{Store: src, Dir: dir}).Export(ctx, ""); err != nil {
		t.Fatal(err)
	}
	dst := memstore.New()
	res, err := habla.ImportDir(ctx, dst, dir, "", habla.ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 1 || res.Created != len(storetest.SampleMessages()) {
		t.Errorf("result = %+v", res)
	}
	a, _ := src.List(ctx, habla.Filter{})
	b, _ := dst.List(ctx, habla.Filter{})
	for i := range a {
		a[i].UpdatedAt = time.Time{}
	}
	for i := range b {
		b[i].UpdatedAt = time.Time{}
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("mismatch\n%+v\n%+v", a, b)
	}
}

func TestExportDoesNotRewriteUnchangedFiles(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "a", Other: "A"})
	dir := t.TempDir()
	ex := &habla.Exporter{Store: st, Dir: dir}
	f1, _ := ex.Export(ctx, "")
	if !f1[0].Changed {
		t.Error("first export must write")
	}
	f2, _ := ex.Export(ctx, "")
	if f2[0].Changed {
		t.Error("second export must be a no-op")
	}
	seed(t, st, habla.Message{Locale: "es", Key: "a", Other: "B"})
	f3, _ := ex.Export(ctx, "")
	if !f3[0].Changed {
		t.Error("changed data must be rewritten")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("no temp files should be left behind: %v", entries)
	}
}

func TestExportTenantDirAndPrune(t *testing.T) {
	st := memstore.New()
	seed(t, st,
		habla.Message{Locale: "es", Key: "a", Other: "A"},
		habla.Message{Tenant: "acme", Locale: "es", Key: "a", Other: "A acme"},
		habla.Message{Tenant: "acme", Locale: "en", Key: "a", Other: "A acme en"},
	)
	dir := t.TempDir()
	ex := &habla.Exporter{Store: st, Dir: dir, Prune: true}
	if _, err := ex.ExportAll(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"es.json", "acme/es.json", "acme/en.json"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "acme", "notes.json"), []byte("{}"), 0o644) // no es un locale: no se toca
	if err := st.Delete(ctx, habla.Ref{Tenant: "acme", Locale: "en", Key: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ex.Export(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "acme", "en.json")); !os.IsNotExist(err) {
		t.Error("stale locale file should be pruned")
	}
	if _, err := os.Stat(filepath.Join(dir, "acme", "notes.json")); err != nil {
		t.Error("non-locale files must not be pruned")
	}
}

func TestImportFlattensNestedKeysAndHonorsOverwrite(t *testing.T) {
	st := memstore.New()
	seed(t, st, habla.Message{Locale: "es", Key: "auth.login", Other: "Editado en la base"})
	nested := []byte(`{"auth": {"login": "Iniciar sesión", "logout": "Salir"}}`)

	res, err := habla.ImportBytes(ctx, st, "", "es.json", nested, habla.ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 1 || res.Skipped != 1 {
		t.Errorf("no-overwrite result = %+v", res)
	}
	if m, _ := st.Get(ctx, habla.Ref{Locale: "es", Key: "auth.login"}); m.Other != "Editado en la base" {
		t.Errorf("must keep the DB edit, got %q", m.Other)
	}
	res, _ = habla.ImportBytes(ctx, st, "", "es.json", nested, habla.ImportOptions{Overwrite: true})
	if res.Updated != 2 || res.Created != 0 { // logout ya se creó en la primera importación
		t.Errorf("overwrite result = %+v", res)
	}
	if m, _ := st.Get(ctx, habla.Ref{Locale: "es", Key: "auth.login"}); m.Other != "Iniciar sesión" {
		t.Errorf("overwrite failed, got %q", m.Other)
	}
}

func TestImportRejectsBadInput(t *testing.T) {
	st := memstore.New()
	if _, err := habla.ImportBytes(ctx, st, "../x", "es.json", []byte("{}"), habla.ImportOptions{}); err == nil {
		t.Error("bad tenant must fail")
	}
	if _, err := habla.ImportBytes(ctx, st, "", "es.json", []byte("{not json"), habla.ImportOptions{}); err == nil {
		t.Error("bad json must fail")
	}
	if _, err := habla.ImportBytes(ctx, st, "", "zz-invalid-xx.json", []byte(`{"a":"b"}`), habla.ImportOptions{}); err == nil {
		t.Error("unparseable locale must fail")
	}
}

func TestValidation(t *testing.T) {
	for _, bad := range []string{"", "a/b", "..", "a b", strings.Repeat("x", 65), ".hidden"} {
		if bad != "" && habla.ValidateTenant(bad) == nil {
			t.Errorf("tenant %q should be invalid", bad)
		}
	}
	if err := habla.ValidateKey(" lead"); err == nil {
		t.Error("key with leading space is invalid")
	}
	if l, err := habla.CanonicalLocale("es_co"); err != nil || l != "es-CO" {
		t.Errorf("CanonicalLocale = %q, %v", l, err)
	}
	m := habla.Message{Locale: "es", Key: "k", Other: "{{.Name"}
	if err := m.CheckTemplates(nil); err == nil {
		t.Error("broken template must be reported")
	}
}
```

</details>

<details><summary>example_test.go</summary>

**`example_test.go`**

```go
package habla_test

import (
	"context"
	"fmt"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"

	habla "github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

func Example() {
	ctx := context.Background()
	store := memstore.New() // en producción: gormstore.New(db) o sqlstore.New(...)
	_ = store.Upsert(ctx, habla.Message{Locale: "es", Key: "hello", Other: "Hola, {{.Name}}"})

	mgr, _ := habla.NewManager(ctx, habla.Options{Store: store, DefaultLanguage: language.Spanish})
	out, _ := mgr.Localize([]string{"es"}, &i18n.LocalizeConfig{
		MessageID:    "hello",
		TemplateData: map[string]string{"Name": "Luis"},
	})
	fmt.Println(out)

	// Alguien edita la traducción (por API, panel, script...) y se recarga en caliente:
	_ = store.Upsert(ctx, habla.Message{Locale: "es", Key: "hello", Other: "¡Buenas, {{.Name}}!"})
	_ = mgr.Reload(ctx)
	out, _ = mgr.Localize([]string{"es"}, &i18n.LocalizeConfig{
		MessageID:    "hello",
		TemplateData: map[string]string{"Name": "Luis"},
	})
	fmt.Println(out)

	// Output:
	// Hola, Luis
	// ¡Buenas, Luis!
}
```

</details>

<details><summary>store/gorm/gorm_test.go y postgres_integration_test.go</summary>

**`store/gorm/gorm_test.go`**

```go
package gormstore_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite" // SQLite en Go puro, sin CGO
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	habla "github.com/lfcifuentes/habla"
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
```

**`store/gorm/postgres_integration_test.go`**

```go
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

	habla "github.com/lfcifuentes/habla"
	gormstore "github.com/lfcifuentes/habla/store/gorm"
	"github.com/lfcifuentes/habla/store/storetest"
)

// Ejecuta la misma batería de contrato contra PostgreSQL real:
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
```

</details>

<details><summary>store/sql/sql_test.go y postgres_integration_test.go</summary>

**`store/sql/sql_test.go`**

```go
package sqlstore_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/glebarez/go-sqlite" // registra el driver "sqlite" (Go puro)

	habla "github.com/lfcifuentes/habla"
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
```

**`store/sql/postgres_integration_test.go`**

```go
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

	habla "github.com/lfcifuentes/habla"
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
```

</details>

<details><summary>store/file, store/memory, codecs</summary>

**`store/file/file_test.go`**

```go
package filestore_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	habla "github.com/lfcifuentes/habla"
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
	// otro proceso (o una persona) abre la misma carpeta
	s2, err := filestore.New(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s2.Get(ctx, habla.Ref{Tenant: "acme", Locale: "es", Key: "a"})
	if err != nil || m.Other != "A acme" {
		t.Fatalf("reopened: %+v %v", m, err)
	}
	// edición manual + Refresh
	if err := os.WriteFile(filepath.Join(dir, "es.json"), []byte(`{"a": "A editado a mano", "b": "B"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s2.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if m, _ := s2.Get(ctx, habla.Ref{Locale: "es", Key: "b"}); m.Other != "B" {
		t.Errorf("Refresh did not pick up manual edit: %+v", m)
	}
	// borrar todo un locale elimina el archivo
	_ = s2.Delete(ctx, habla.Ref{Tenant: "acme", Locale: "es", Key: "a"})
	if _, err := os.Stat(filepath.Join(dir, "acme", "es.json")); !os.IsNotExist(err) {
		t.Error("empty locale file should be removed")
	}
}
```

**`store/memory/memory_test.go`**

```go
package memstore_test

import (
	"testing"

	habla "github.com/lfcifuentes/habla"
	memstore "github.com/lfcifuentes/habla/store/memory"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) habla.Store { return memstore.New() })
}
```

**`codec/yaml/yaml_test.go`**

```go
package yamlcodec_test

import (
	"testing"

	yamlcodec "github.com/lfcifuentes/habla/codec/yaml"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestRoundTrip(t *testing.T) { storetest.CodecRoundTrip(t, yamlcodec.Codec) }
```

**`codec/toml/toml_test.go`**

```go
package tomlcodec_test

import (
	"testing"

	tomlcodec "github.com/lfcifuentes/habla/codec/toml"
	"github.com/lfcifuentes/habla/store/storetest"
)

func TestRoundTrip(t *testing.T) { storetest.CodecRoundTrip(t, tomlcodec.Codec) }
```

</details>

<details><summary>httpapi (net/http y Gin)</summary>

**`httpapi/handler_test.go`**

```go
package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/language"

	habla "github.com/lfcifuentes/habla"
	"github.com/lfcifuentes/habla/httpapi"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

type env struct {
	srv   *httptest.Server
	store *memstore.Store
	pool  *habla.Pool
	dir   string
}

// el tenant sale de una cabecera que simula tu middleware de autenticación
func tenantFromAuth(r *http.Request) (string, error) {
	switch r.Header.Get("X-Test-User") {
	case "":
		return "", httpapi.ErrUnauthorized
	case "acme-admin":
		return "acme", nil
	default:
		return "", nil
	}
}

func setup(t *testing.T) *env {
	t.Helper()
	st := memstore.New()
	pool := habla.NewPool(habla.Options{Store: st, DefaultLanguage: language.Spanish})
	dir := t.TempDir()
	svc := httpapi.NewService(httpapi.Config{
		Store:      st,
		Reload:     pool.Reload,
		Exporter:   &habla.Exporter{Store: st, Dir: dir},
		AutoReload: true,
	})
	mux := http.NewServeMux()
	mux.Handle("/api/i18n/", http.StripPrefix("/api/i18n", httpapi.NewHandler(svc, tenantFromAuth)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &env{srv: srv, store: st, pool: pool, dir: dir}
}

func (e *env) do(t *testing.T, user, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+"/api/i18n"+path, strings.NewReader(body))
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return res.StatusCode, sb.String()
}

func TestCRUDExportReload(t *testing.T) {
	e := setup(t)
	if code, _ := e.do(t, "", "GET", "/messages", ""); code != 401 {
		t.Errorf("no auth => 401, got %d", code)
	}
	code, body := e.do(t, "admin", "PUT", "/locales/es/messages/cart.items",
		`{"description":"ítems","one":"{{.Count}} ítem","other":"{{.Count}} ítems"}`)
	if code != 200 {
		t.Fatalf("PUT = %d %s", code, body)
	}
	code, body = e.do(t, "admin", "GET", "/locales/es/messages/cart.items", "")
	if code != 200 || !strings.Contains(body, "{{.Count}} ítem") {
		t.Fatalf("GET = %d %s", code, body)
	}
	code, body = e.do(t, "admin", "GET", "/messages?locale=es&prefix=cart.&limit=10", "")
	var list struct{ Data []habla.Message }
	_ = json.Unmarshal([]byte(body), &list)
	if code != 200 || len(list.Data) != 1 {
		t.Fatalf("list = %d %s", code, body)
	}
	// el PUT con AutoReload ya dejó el bundle al día
	m, _ := e.pool.For(context.Background(), "")
	if got := m.Localizer("es").MustLocalize(localizeCfg("cart.items", 1)); got != "1 ítem" {
		t.Errorf("hot reload = %q", got)
	}
	// vista previa del archivo, sin escribir
	code, body = e.do(t, "admin", "GET", "/files/es.json", "")
	if code != 200 || !strings.Contains(body, "cart.items") {
		t.Errorf("file preview = %d %s", code, body)
	}
	// export a disco
	code, body = e.do(t, "admin", "POST", "/export", "")
	if code != 200 {
		t.Fatalf("export = %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "es.json")); err != nil {
		t.Errorf("exported file missing: %v", err)
	}
	if code, _ := e.do(t, "admin", "POST", "/reload", ""); code != 200 {
		t.Errorf("reload = %d", code)
	}
	if code, _ := e.do(t, "admin", "DELETE", "/locales/es/messages/cart.items", ""); code != 204 {
		t.Errorf("delete = %d", code)
	}
	if code, _ := e.do(t, "admin", "GET", "/locales/es/messages/cart.items", ""); code != 404 {
		t.Errorf("after delete GET = %d", code)
	}
}

func TestValidationErrors(t *testing.T) {
	e := setup(t)
	cases := []struct{ name, method, path, body string }{
		{"bad locale", "PUT", "/locales/not_a_locale!/messages/k", `{"other":"x"}`},
		{"missing other", "PUT", "/locales/es/messages/k", `{"one":"x"}`},
		{"unknown field", "PUT", "/locales/es/messages/k", `{"other":"x","tenant":"acme"}`},
		{"broken template", "PUT", "/locales/es/messages/k", `{"other":"{{.Name"}`},
		{"bad json", "PUT", "/locales/es/messages/k", "{"},
		{"empty bulk", "PUT", "/messages", "[]"},
	}
	for _, c := range cases {
		if code, body := e.do(t, "admin", c.method, c.path, c.body); code != 400 {
			t.Errorf("%s: got %d %s", c.name, code, body)
		}
	}
	if code, _ := e.do(t, "admin", "GET", "/files/es.xml", ""); code != 400 {
		t.Errorf("unsupported format should be 400, got %d", code)
	}
}

func TestTenantComesFromAuthNeverFromTheBody(t *testing.T) {
	e := setup(t)
	// Un admin de acme intenta escribir en el tenant global y en otro tenant desde el lote.
	body := `[{"tenant":"","locale":"es","key":"k","other":"pwned global"},{"tenant":"rival","locale":"es","key":"k","other":"pwned rival"}]`
	if code, resp := e.do(t, "acme-admin", "PUT", "/messages", body); code != 200 {
		t.Fatalf("bulk = %d %s", code, resp)
	}
	all, _ := e.store.List(context.Background(), habla.Filter{Tenant: "acme"})
	if len(all) != 1 {
		t.Errorf("both messages must land in acme (last wins), got %d", len(all))
	}
	for _, tn := range []string{"", "rival"} {
		if l, _ := e.store.List(context.Background(), habla.Filter{Tenant: tn}); len(l) != 0 {
			t.Errorf("tenant %q must be untouched", tn)
		}
	}
	// y un admin global no ve lo de acme
	if _, b := e.do(t, "admin", "GET", "/messages", ""); strings.Contains(b, "pwned") {
		t.Errorf("tenant leak: %s", b)
	}
}

func TestInternalErrorsAreNotLeaked(t *testing.T) {
	if got := httpapi.PublicMessage(os.ErrPermission); got != "internal error" {
		t.Errorf("got %q", got)
	}
}
```

**`httpapi/helpers_test.go`**

```go
package httpapi_test

import "github.com/nicksnyder/go-i18n/v2/i18n"

func localizeCfg(id string, count int) *i18n.LocalizeConfig {
	return &i18n.LocalizeConfig{MessageID: id, PluralCount: count, TemplateData: map[string]any{"Count": count}}
}
```

**`httpapi/gin/gin_test.go`**

```go
package ginapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/lfcifuentes/habla/httpapi"
	ginapi "github.com/lfcifuentes/habla/httpapi/gin"
	memstore "github.com/lfcifuentes/habla/store/memory"
)

func TestGinRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := memstore.New()
	svc := httpapi.NewService(httpapi.Config{Store: st})
	r := gin.New()
	auth := func(c *gin.Context) {
		if c.GetHeader("X-User") == "" {
			c.AbortWithStatusJSON(401, gin.H{"error": "unauthorized"})
		}
	}
	ginapi.Register(r.Group("/api/i18n", auth), svc, func(c *gin.Context) (string, error) {
		return c.GetHeader("X-Tenant"), nil
	})
	do := func(method, path, body, tenant string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-User", "u")
		req.Header.Set("X-Tenant", tenant)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	if code, _ := do("PUT", "/api/i18n/locales/es/messages/auth.login", `{"other":"Entrar"}`, "acme"); code != 200 {
		t.Fatalf("PUT = %d", code)
	}
	if code, body := do("GET", "/api/i18n/locales/es/messages/auth.login", "", "acme"); code != 200 || !strings.Contains(body, "Entrar") {
		t.Fatalf("GET = %d %s", code, body)
	}
	if code, _ := do("GET", "/api/i18n/locales/es/messages/auth.login", "", ""); code != http.StatusNotFound {
		t.Errorf("another tenant must not see it, got %d", code)
	}
	if code, body := do("GET", "/api/i18n/messages?q=entr", "", "acme"); code != 200 || !strings.Contains(body, "auth.login") {
		t.Errorf("list = %d %s", code, body)
	}
	if code, body := do("GET", "/api/i18n/files/es.json", "", "acme"); code != 200 || !strings.Contains(body, "Entrar") {
		t.Errorf("file = %d %s", code, body)
	}
	if code, _ := do("POST", "/api/i18n/reload", "", "acme"); code != http.StatusNotImplemented {
		t.Errorf("unconfigured reload should be 501, got %d", code)
	}
	if code, _ := do("PUT", "/api/i18n/locales/xx_bad!/messages/k", `{"other":"x"}`, "acme"); code != 400 {
		t.Errorf("bad locale = %d", code)
	}
	if code, _ := do("DELETE", "/api/i18n/locales/es/messages/auth.login", "", "acme"); code != 204 {
		t.Errorf("delete = %d", code)
	}
	req := httptest.NewRequest("GET", "/api/i18n/messages", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Errorf("auth middleware must guard the group, got %d", w.Code)
	}
}
```

</details>

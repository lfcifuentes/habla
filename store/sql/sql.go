// Package sqlstore implements habla.Store on database/sql, without an ORM.
// Dialects: PostgreSQL (pgx, lib/pq) and SQLite. It uses INSERT ... ON CONFLICT.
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

	"github.com/lfcifuentes/habla"
)

// Dialect picks the placeholders and the DDL types.
type Dialect int

const (
	Postgres Dialect = iota // $1, $2...
	SQLite                  // ?
)

// DefaultTable is the default table.
const DefaultTable = "i18n_messages"

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

// Store is the database/sql adapter.
type Store struct {
	db    *sql.DB
	d     Dialect
	table string
}

var (
	_ habla.Store     = (*Store)(nil)
	_ habla.Versioner = (*Store)(nil)
)

// Option configures the Store.
type Option func(*Store)

// WithTable changes the table. The name is interpolated into SQL, so New
// validates it against [A-Za-z_][A-Za-z0-9_]*.
func WithTable(name string) Option { return func(s *Store) { s.table = name } }

// New creates the Store. It does not migrate: call Migrate or apply the DDL yourself.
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

// DDL returns the CREATE TABLE for the dialect.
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

// Migrate runs the DDL (idempotent).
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
		q.WriteString(" LIMIT -1") // SQLite does not allow OFFSET without LIMIT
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

// Upsert runs the whole batch inside a transaction.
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

// Version: row count plus the tenant's latest updated_at.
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

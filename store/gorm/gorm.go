// Package gormstore implements habla.Store on GORM v2. Tested with
// SQLite (glebarez/sqlite, in the tests); the schema and the upsert are
// standard PostgreSQL SQL.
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

	"github.com/lfcifuentes/habla"
)

// DefaultTable is the default table name.
const DefaultTable = "i18n_messages"

// Row is the GORM model. The primary key is (tenant, locale, msg_key), the
// same one store/sql and the guide's SQL migration use: you can switch
// adapters without migrating data. The column is named msg_key (not key) to
// avoid reserved words on other engines.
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

// TableName is the default name (change it with WithTable).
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

// Store is the GORM adapter.
type Store struct {
	db    *gorm.DB
	table string
}

var (
	_ habla.Store     = (*Store)(nil)
	_ habla.Versioner = (*Store)(nil)
)

// Option configures the Store.
type Option func(*Store)

// WithTable changes the table name.
func WithTable(name string) Option { return func(s *Store) { s.table = name } }

// New creates the Store. It migrates nothing: call AutoMigrate or use your own migration.
func New(db *gorm.DB, opts ...Option) *Store {
	s := &Store{db: db, table: DefaultTable}
	for _, o := range opts {
		o(s)
	}
	return s
}

// AutoMigrate creates or updates the table. In production prefer a
// versioned migration (the guide includes the SQL).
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
		// substr is portable and case-sensitive (LIKE on SQLite is not).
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

// Upsert inserts or updates the whole batch in a single transaction.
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

// Version combines the row count and the tenant's latest updated_at.
// It detects inserts, updates, and nearly all deletes; it is not a
// cryptographic guarantee (see the notes in the guide).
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

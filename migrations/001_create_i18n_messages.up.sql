-- PostgreSQL. Same schema that store/gorm (AutoMigrate) and store/sql (Migrate) create.
CREATE TABLE IF NOT EXISTS i18n_messages (
  tenant      VARCHAR(64)  NOT NULL DEFAULT '',   -- '' = global; leave it that way without multi-tenancy
  locale      VARCHAR(35)  NOT NULL,              -- BCP 47: es, es-CO, pt-BR
  msg_key     VARCHAR(255) NOT NULL,              -- "auth.login", "cart.items"
  description TEXT         NOT NULL DEFAULT '',   -- context for translators
  hash        VARCHAR(64)  NOT NULL DEFAULT '',   -- optional: hash of the source text (goi18n merge)
  zero        TEXT         NOT NULL DEFAULT '',
  one         TEXT         NOT NULL DEFAULT '',
  two         TEXT         NOT NULL DEFAULT '',
  few         TEXT         NOT NULL DEFAULT '',
  many        TEXT         NOT NULL DEFAULT '',
  other       TEXT         NOT NULL,              -- required form (go-i18n fallback)
  created_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant, locale, msg_key)
);

-- Optional: speeds up text search on a large admin panel.
-- CREATE EXTENSION IF NOT EXISTS pg_trgm;
-- CREATE INDEX i18n_messages_other_trgm ON i18n_messages USING gin (lower(other) gin_trgm_ops);

package store

import "context"

const ddl = `
CREATE TABLE IF NOT EXISTS users (
  id          text PRIMARY KEY,
  name        text NOT NULL,
  dept        text NOT NULL,
  roles       text[] NOT NULL DEFAULT '{}',
  clearance   int  NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS assets (
  id               uuid PRIMARY KEY,
  title            text NOT NULL,
  knowledge_domain text NOT NULL,
  security_level   int  NOT NULL,
  owner_id         text NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS asset_versions (
  id            uuid PRIMARY KEY,
  asset_id      uuid NOT NULL REFERENCES assets(id),
  version_no    int  NOT NULL,
  file_name     text NOT NULL,
  object_key    text NOT NULL,
  status        text NOT NULL,
  fail_reason   text,
  index_build_id uuid NOT NULL,
  effective     daterange,
  replace_version_id uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  published_at  timestamptz,
  UNIQUE(asset_id, version_no)
);

CREATE TABLE IF NOT EXISTS doc_grants (
  id           bigserial PRIMARY KEY,
  asset_id     uuid NOT NULL REFERENCES assets(id),
  subject_type text NOT NULL,
  subject_id   text NOT NULL DEFAULT '',
  effect       text NOT NULL DEFAULT 'allow',
  UNIQUE(asset_id, subject_type, subject_id, effect)
);

CREATE TABLE IF NOT EXISTS chunks (
  id           uuid PRIMARY KEY,
  version_id   uuid NOT NULL REFERENCES asset_versions(id),
  seq          int  NOT NULL,
  heading_path text NOT NULL DEFAULT '',
  content      text NOT NULL,
  page_no      int,
  char_start   int  NOT NULL,
  char_end     int  NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_chunks_version ON chunks(version_id);

CREATE TABLE IF NOT EXISTS term_dict (
  term    text PRIMARY KEY,
  term_id bigint NOT NULL UNIQUE,
  df      int NOT NULL DEFAULT 0
);
CREATE SEQUENCE IF NOT EXISTS term_dict_id_seq;

CREATE TABLE IF NOT EXISTS jobs (
  id         bigserial PRIMARY KEY,
  type       text NOT NULL,
  payload    jsonb NOT NULL,
  dedupe_key text NOT NULL,
  status     text NOT NULL DEFAULT 'pending',
  created_at timestamptz NOT NULL DEFAULT now(),
  dispatched_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_jobs_pending ON jobs(status) WHERE status='pending';

CREATE TABLE IF NOT EXISTS wiki_pages (
  id               uuid PRIMARY KEY,
  knowledge_domain text NOT NULL,
  reader_scope_key text NOT NULL,
  security_level   int  NOT NULL,
  current_revision_id uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE(knowledge_domain, reader_scope_key)
);

CREATE TABLE IF NOT EXISTS wiki_revisions (
  id                 uuid PRIMARY KEY,
  page_id            uuid NOT NULL REFERENCES wiki_pages(id),
  rev_no             int  NOT NULL,
  title              text NOT NULL,
  aliases            text[] NOT NULL DEFAULT '{}',
  summary            text NOT NULL DEFAULT '',
  body_md            text NOT NULL,
  source_version_ids uuid[] NOT NULL,
  grants_hash        text NOT NULL,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE(page_id, rev_no)
);

CREATE TABLE IF NOT EXISTS qa_logs (
  id            bigserial PRIMARY KEY,
  request_id    uuid NOT NULL,
  user_id       text NOT NULL,
  mode          text NOT NULL,
  question      text NOT NULL,
  business_date date,
  result        text NOT NULL,
  meta          jsonb NOT NULL DEFAULT '{}',
  created_at    timestamptz NOT NULL DEFAULT now()
);
`

// Migrate 建表(IF NOT EXISTS,可重复执行)。
func (db *DB) Migrate(ctx context.Context) error {
	_, err := db.Pool.Exec(ctx, ddl)
	return err
}

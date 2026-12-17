-- +goose Up
CREATE TABLE users (
    id            BIGSERIAL PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    is_admin      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash BYTEA PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_idx ON sessions(user_id);

CREATE TABLE settings (
    id                BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    registration_open BOOLEAN NOT NULL DEFAULT TRUE
);
INSERT INTO settings DEFAULT VALUES;

CREATE TABLE collections (
    id          BIGSERIAL PRIMARY KEY,
    owner_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    type        TEXT NOT NULL CHECK (type IN ('book','movie','game','custom')),
    visibility  TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('public','private')),
    field_defs  JSONB NOT NULL DEFAULT '[]',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (owner_id, slug)
);

CREATE TABLE items (
    id            BIGSERIAL PRIMARY KEY,
    collection_id BIGINT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    title         TEXT NOT NULL,
    year          INT,
    creator       TEXT NOT NULL DEFAULT '',
    cover_path    TEXT,
    external_ids  JSONB NOT NULL DEFAULT '{}',
    metadata      JSONB NOT NULL DEFAULT '{}',
    notes         TEXT NOT NULL DEFAULT '',
    -- Rating in half-star units: 2..10 represents 1.0..5.0 stars. NULL = unrated.
    rating        SMALLINT CHECK (rating BETWEEN 2 AND 10),
    visibility    TEXT NOT NULL DEFAULT 'inherit' CHECK (visibility IN ('inherit','public','private')),
    added_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX items_collection_idx ON items(collection_id);

-- Single source of truth for whether an item is publicly visible.
CREATE VIEW item_effective_visibility AS
SELECT i.id AS item_id,
       i.collection_id,
       c.owner_id,
       CASE WHEN i.visibility = 'inherit' THEN c.visibility ELSE i.visibility END AS effective
FROM items i
JOIN collections c ON c.id = i.collection_id;

-- +goose Down
DROP VIEW item_effective_visibility;
DROP TABLE items;
DROP TABLE collections;
DROP TABLE settings;
DROP TABLE sessions;
DROP TABLE users;

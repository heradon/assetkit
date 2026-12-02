-- AssetKit initial schema.

CREATE TABLE users (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL COLLATE NOCASE UNIQUE,
    display_name  TEXT NOT NULL DEFAULT '',
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('admin', 'editor', 'viewer')),
    active        INTEGER NOT NULL DEFAULT 1,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    last_login_at TEXT
);

CREATE TABLE sessions (
    token_hash   TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    csrf_token   TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    expires_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    user_agent   TEXT NOT NULL DEFAULT '',
    ip           TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_sessions_user ON sessions (user_id);
CREATE INDEX idx_sessions_expires ON sessions (expires_at);

CREATE TABLE api_tokens (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    user_id      TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   TEXT NOT NULL UNIQUE,
    token_prefix TEXT NOT NULL,
    scope        TEXT NOT NULL CHECK (scope IN ('read', 'write', 'admin')),
    created_at   TEXT NOT NULL,
    expires_at   TEXT,
    last_used_at TEXT,
    active       INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX idx_tokens_user ON api_tokens (user_id);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE asset_types (
    id          TEXT PRIMARY KEY,
    key         TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    icon        TEXT NOT NULL DEFAULT '',
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE custom_fields (
    id              TEXT PRIMARY KEY,
    key             TEXT NOT NULL UNIQUE,
    label           TEXT NOT NULL,
    type            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    help_text       TEXT NOT NULL DEFAULT '',
    default_value   TEXT,
    unit            TEXT NOT NULL DEFAULT '',
    validation      TEXT NOT NULL DEFAULT '{}',
    table_columns   TEXT NOT NULL DEFAULT '[]',
    history_enabled INTEGER NOT NULL DEFAULT 1,
    position        INTEGER NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE asset_type_fields (
    asset_type_id TEXT NOT NULL REFERENCES asset_types (id) ON DELETE CASCADE,
    field_id      TEXT NOT NULL REFERENCES custom_fields (id) ON DELETE CASCADE,
    required      INTEGER NOT NULL DEFAULT 0,
    position      INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (asset_type_id, field_id)
);

CREATE INDEX idx_atf_field ON asset_type_fields (field_id);

CREATE TABLE assets (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    asset_type_id    TEXT NOT NULL REFERENCES asset_types (id) ON DELETE RESTRICT,
    description      TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'in_use',
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    last_inventory_at TEXT,
    inventory_source TEXT
);

CREATE INDEX idx_assets_type ON assets (asset_type_id);
CREATE INDEX idx_assets_updated ON assets (updated_at);
CREATE INDEX idx_assets_name ON assets (name COLLATE NOCASE);

CREATE TABLE asset_values (
    asset_id   TEXT NOT NULL REFERENCES assets (id) ON DELETE CASCADE,
    field_id   TEXT NOT NULL REFERENCES custom_fields (id) ON DELETE CASCADE,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (asset_id, field_id)
);

CREATE INDEX idx_values_field ON asset_values (field_id);

CREATE TABLE tags (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL COLLATE NOCASE UNIQUE,
    created_at TEXT NOT NULL
);

CREATE TABLE asset_tags (
    asset_id TEXT NOT NULL REFERENCES assets (id) ON DELETE CASCADE,
    tag_id   TEXT NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    PRIMARY KEY (asset_id, tag_id)
);

CREATE INDEX idx_asset_tags_tag ON asset_tags (tag_id);

CREATE TABLE external_identifiers (
    id          TEXT PRIMARY KEY,
    asset_id    TEXT NOT NULL REFERENCES assets (id) ON DELETE CASCADE,
    source      TEXT NOT NULL,
    external_id TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    UNIQUE (source, external_id)
);

CREATE INDEX idx_extid_asset ON external_identifiers (asset_id);

CREATE TABLE history (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    asset_id    TEXT NOT NULL REFERENCES assets (id) ON DELETE CASCADE,
    field_key   TEXT NOT NULL,
    field_label TEXT NOT NULL,
    old_value   TEXT,
    new_value   TEXT,
    changed_at  TEXT NOT NULL,
    actor_id    TEXT,
    actor_name  TEXT NOT NULL DEFAULT '',
    actor_type  TEXT NOT NULL DEFAULT 'user',
    source      TEXT NOT NULL DEFAULT '',
    change_type TEXT NOT NULL DEFAULT 'update'
);

CREATE INDEX idx_history_asset ON history (asset_id, changed_at);
CREATE INDEX idx_history_changed ON history (changed_at);

CREATE TABLE attachments (
    id           TEXT PRIMARY KEY,
    asset_id     TEXT NOT NULL REFERENCES assets (id) ON DELETE CASCADE,
    field_id     TEXT REFERENCES custom_fields (id) ON DELETE SET NULL,
    filename     TEXT NOT NULL,
    stored_name  TEXT NOT NULL UNIQUE,
    size         INTEGER NOT NULL,
    mime         TEXT NOT NULL DEFAULT 'application/octet-stream',
    created_at   TEXT NOT NULL,
    created_by   TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_attachments_asset ON attachments (asset_id);

CREATE TABLE saved_views (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    config     TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_views_user ON saved_views (user_id);

CREATE TABLE templates (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    author         TEXT NOT NULL DEFAULT '',
    version        TEXT NOT NULL DEFAULT '',
    format_version INTEGER NOT NULL DEFAULT 1,
    content        TEXT NOT NULL,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);

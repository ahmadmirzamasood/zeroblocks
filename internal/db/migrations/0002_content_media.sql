-- ZeroBlocks Phase 2 schema: content engine, revisions, taxonomies, menus, media, and redirects.
-- Compatible with SQLite (WAL) and PostgreSQL.

CREATE TABLE IF NOT EXISTS media (
    id TEXT PRIMARY KEY,
    filename TEXT NOT NULL,
    storage_key TEXT NOT NULL UNIQUE,
    storage_driver TEXT NOT NULL DEFAULT 'local',
    mime_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL DEFAULT 0,
    width INTEGER NOT NULL DEFAULT 0,
    height INTEGER NOT NULL DEFAULT 0,
    alt_text TEXT NOT NULL DEFAULT '',
    variants_json TEXT NOT NULL DEFAULT '{}',
    uploader_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_media_uploader_id ON media(uploader_id);
CREATE INDEX IF NOT EXISTS idx_media_mime_type ON media(mime_type);
CREATE INDEX IF NOT EXISTS idx_media_created_at ON media(created_at);

CREATE TABLE IF NOT EXISTS contents (
    id TEXT PRIMARY KEY,
    type TEXT NOT NULL,
    slug TEXT NOT NULL,
    title TEXT NOT NULL,
    excerpt TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'draft',
    author_id TEXT NOT NULL DEFAULT '',
    editor_mode TEXT NOT NULL DEFAULT 'document',
    layout_json TEXT NOT NULL DEFAULT '{}',
    html_cache TEXT NOT NULL DEFAULT '',
    seo_json TEXT NOT NULL DEFAULT '{}',
    featured_media_id TEXT NOT NULL DEFAULT '',
    published_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(type, slug)
);

CREATE INDEX IF NOT EXISTS idx_contents_type_status ON contents(type, status);
CREATE INDEX IF NOT EXISTS idx_contents_author_id ON contents(author_id);
CREATE INDEX IF NOT EXISTS idx_contents_status_published_at ON contents(status, published_at);
CREATE INDEX IF NOT EXISTS idx_contents_updated_at ON contents(updated_at);

CREATE TABLE IF NOT EXISTS content_revisions (
    id TEXT PRIMARY KEY,
    content_id TEXT NOT NULL REFERENCES contents(id) ON DELETE CASCADE,
    author_id TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    excerpt TEXT NOT NULL DEFAULT '',
    layout_json TEXT NOT NULL DEFAULT '{}',
    seo_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_content_revisions_content_id ON content_revisions(content_id, created_at);

CREATE TABLE IF NOT EXISTS terms (
    id TEXT PRIMARY KEY,
    taxonomy TEXT NOT NULL,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    parent_id TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(taxonomy, slug)
);

CREATE INDEX IF NOT EXISTS idx_terms_taxonomy ON terms(taxonomy);
CREATE INDEX IF NOT EXISTS idx_terms_parent_id ON terms(parent_id);

CREATE TABLE IF NOT EXISTS content_terms (
    content_id TEXT NOT NULL REFERENCES contents(id) ON DELETE CASCADE,
    term_id TEXT NOT NULL REFERENCES terms(id) ON DELETE CASCADE,
    PRIMARY KEY (content_id, term_id)
);

CREATE INDEX IF NOT EXISTS idx_content_terms_term_id ON content_terms(term_id);

CREATE TABLE IF NOT EXISTS menus (
    id TEXT PRIMARY KEY,
    location TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    items_json TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS redirects (
    id TEXT PRIMARY KEY,
    source_path TEXT NOT NULL UNIQUE,
    target_url TEXT NOT NULL,
    status_code INTEGER NOT NULL DEFAULT 301,
    hit_count INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_redirects_source_path ON redirects(source_path);

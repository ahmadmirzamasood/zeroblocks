-- ZeroBlocks Phase 3 schema: global layout templates for theme slots.
-- Compatible with SQLite (WAL) and PostgreSQL.

CREATE TABLE IF NOT EXISTS templates (
    id TEXT PRIMARY KEY,
    theme_slug TEXT NOT NULL,
    slot TEXT NOT NULL,
    name TEXT NOT NULL,
    layout_json TEXT NOT NULL DEFAULT '{}',
    rules_json TEXT NOT NULL DEFAULT '{}',
    is_active INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(theme_slug, slot)
);

CREATE INDEX IF NOT EXISTS idx_templates_theme_slug ON templates(theme_slug);
CREATE INDEX IF NOT EXISTS idx_templates_slot ON templates(slot);

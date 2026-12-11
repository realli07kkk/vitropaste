CREATE TABLE link_previews (
    url_hash TEXT PRIMARY KEY NOT NULL,
    url TEXT NOT NULL,
    title TEXT NOT NULL,
    site_name TEXT NOT NULL,
    description TEXT NOT NULL,
    icon_file TEXT NOT NULL,
    image_file TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('ready', 'failed')),
    fetched_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);

CREATE TABLE link_preview_items (
    item_id TEXT PRIMARY KEY NOT NULL REFERENCES clipboard_items(id) ON DELETE CASCADE,
    url_hash TEXT NOT NULL REFERENCES link_previews(url_hash) ON DELETE CASCADE
);
CREATE INDEX idx_link_preview_items_hash ON link_preview_items(url_hash);

CREATE TRIGGER link_preview_unreferenced AFTER DELETE ON link_preview_items BEGIN
    DELETE FROM link_previews WHERE url_hash=OLD.url_hash
        AND NOT EXISTS (SELECT 1 FROM link_preview_items WHERE url_hash=OLD.url_hash);
END;

CREATE TRIGGER link_preview_sensitive AFTER UPDATE OF is_sensitive ON clipboard_items
WHEN NEW.is_sensitive <> 0 BEGIN
    DELETE FROM link_preview_items WHERE item_id=NEW.id;
END;

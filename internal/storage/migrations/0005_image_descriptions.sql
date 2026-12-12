CREATE TABLE image_descriptions (
    item_id      TEXT NOT NULL REFERENCES clipboard_items(id) ON DELETE CASCADE,
    file_index   INTEGER NOT NULL CHECK(file_index >= 0),
    source_hash  TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    model_id     TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    PRIMARY KEY(item_id, file_index)
);
CREATE INDEX image_descriptions_source ON image_descriptions(source_hash);
CREATE TRIGGER image_description_sensitive AFTER UPDATE OF is_sensitive ON clipboard_items
WHEN NEW.is_sensitive <> 0 BEGIN
    DELETE FROM image_descriptions WHERE item_id = NEW.id;
END;

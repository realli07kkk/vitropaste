-- 拼音别名搜索：为 clipboard_items 增加派生别名列，并让别名进入 FTS5 索引。
-- 历史行别名为 NULL、版本为 0（= 尚未计算），由回填任务补齐；'rebuild' 只重建索引。

ALTER TABLE clipboard_items ADD COLUMN search_pinyin TEXT;
ALTER TABLE clipboard_items ADD COLUMN search_pinyin_initials TEXT;
ALTER TABLE clipboard_items ADD COLUMN search_pinyin_version INTEGER NOT NULL DEFAULT 0;

DROP TRIGGER clipboard_items_ai;
DROP TRIGGER clipboard_items_ad;
DROP TRIGGER clipboard_items_au;
DROP TABLE clipboard_items_fts;

CREATE VIRTUAL TABLE clipboard_items_fts USING fts5(
    search_text, note, search_pinyin, search_pinyin_initials,
    content='clipboard_items', content_rowid='rowid', tokenize='trigram');

CREATE TRIGGER clipboard_items_ai AFTER INSERT ON clipboard_items BEGIN
    INSERT INTO clipboard_items_fts(rowid, search_text, note, search_pinyin, search_pinyin_initials)
    VALUES (new.rowid, new.search_text, new.note, new.search_pinyin, new.search_pinyin_initials);
END;

CREATE TRIGGER clipboard_items_ad AFTER DELETE ON clipboard_items BEGIN
    INSERT INTO clipboard_items_fts(clipboard_items_fts, rowid, search_text, note, search_pinyin, search_pinyin_initials)
    VALUES ('delete', old.rowid, old.search_text, old.note, old.search_pinyin, old.search_pinyin_initials);
END;

CREATE TRIGGER clipboard_items_au AFTER UPDATE ON clipboard_items BEGIN
    INSERT INTO clipboard_items_fts(clipboard_items_fts, rowid, search_text, note, search_pinyin, search_pinyin_initials)
    VALUES ('delete', old.rowid, old.search_text, old.note, old.search_pinyin, old.search_pinyin_initials);
    INSERT INTO clipboard_items_fts(rowid, search_text, note, search_pinyin, search_pinyin_initials)
    VALUES (new.rowid, new.search_text, new.note, new.search_pinyin, new.search_pinyin_initials);
END;

INSERT INTO clipboard_items_fts(clipboard_items_fts) VALUES('rebuild');

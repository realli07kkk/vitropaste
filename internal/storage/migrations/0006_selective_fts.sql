-- 排序、收藏和使用次数等元数据变化不影响全文索引。
DROP TRIGGER clipboard_items_au;
CREATE TRIGGER clipboard_items_au AFTER UPDATE OF search_text, note, search_pinyin, search_pinyin_initials ON clipboard_items
WHEN old.search_text IS NOT new.search_text OR old.note IS NOT new.note
    OR old.search_pinyin IS NOT new.search_pinyin OR old.search_pinyin_initials IS NOT new.search_pinyin_initials
BEGIN
    INSERT INTO clipboard_items_fts(clipboard_items_fts, rowid, search_text, note, search_pinyin, search_pinyin_initials)
    VALUES ('delete', old.rowid, old.search_text, old.note, old.search_pinyin, old.search_pinyin_initials);
    INSERT INTO clipboard_items_fts(rowid, search_text, note, search_pinyin, search_pinyin_initials)
    VALUES (new.rowid, new.search_text, new.note, new.search_pinyin, new.search_pinyin_initials);
END;

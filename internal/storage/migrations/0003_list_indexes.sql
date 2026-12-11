CREATE INDEX idx_clipboard_items_pin_updated ON clipboard_items (is_pinned DESC, updated_at DESC, created_at DESC);
CREATE INDEX idx_clipboard_items_pin_created ON clipboard_items (is_pinned DESC, created_at DESC);
CREATE INDEX idx_clipboard_items_pin_used ON clipboard_items (is_pinned DESC, use_count DESC, created_at DESC);
CREATE INDEX idx_clipboard_items_group_id ON clipboard_items (group_id);

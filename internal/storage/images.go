package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
)

// ImageResources 只记录数据库实际引用的托管图片，外部文件列表不参与备份。
type ImageResources map[string]bool

func (s *Store) ImageResources(ctx context.Context) (ImageResources, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT content FROM clipboard_items WHERE kind='image'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := ImageResources{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		for _, thumb := range []bool{false, true} {
			rel, err := clipboard.ImagePath(".", name, thumb)
			if err != nil {
				return nil, err
			}
			refs[filepath.ToSlash(rel)] = true
		}
	}
	return refs, rows.Err()
}

func (refs ImageResources) Includes(rel string) bool {
	rel = filepath.ToSlash(rel)
	return !strings.HasPrefix(rel, "clipboard-images/") || refs[rel]
}

// 缩略图可重建。原图缺失时禁止发布不完整的快照或替换现用库。
func (refs ImageResources) CheckOriginals(root string) error {
	missing := 0
	for rel := range refs {
		if !strings.HasPrefix(rel, "clipboard-images/origin/") {
			continue
		}
		st, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			missing++
		}
	}
	if missing != 0 {
		return fmt.Errorf("有 %d 张剪贴板原图缺失或不可读，已取消操作", missing)
	}
	return nil
}

func (s *Store) ImageReferenced(ctx context.Context, name string) (bool, error) {
	var ref bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM clipboard_items WHERE kind='image' AND content=? LIMIT 1)", name).Scan(&ref)
	return ref, err
}

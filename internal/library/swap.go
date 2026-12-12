package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

// 替换事务只操作已知的应用文件。提交前中断，下次打开时恢复完整的上一版。
const journalName = ".vitropaste-swap.json"

var dataParts = []string{"db", "resources", "config", "state", "native"}

type swapJournal struct {
	Work     string
	Existing map[string]bool
}

func prepareSwap(root, work string, parts []string) (swapJournal, error) {
	j := swapJournal{Work: filepath.Base(work), Existing: map[string]bool{}}
	for _, p := range parts {
		_, err := os.Lstat(filepath.Join(root, p))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return j, err
		}
		j.Existing[p] = err == nil
	}
	if err := os.Mkdir(filepath.Join(work, "old"), 0700); err != nil {
		return j, err
	}
	err := atomicfile.Write(filepath.Join(root, journalName), func(w io.Writer) error { return json.NewEncoder(w).Encode(j) })
	return j, err
}
func install(root string, j swapJournal) error {
	work := filepath.Join(root, j.Work)
	for _, p := range dataParts {
		existed, ok := j.Existing[p]
		if !ok {
			continue
		}
		live := filepath.Join(root, p)
		if existed {
			if err := os.Rename(live, filepath.Join(work, "old", p)); err != nil {
				return err
			}
		}
		if err := os.Rename(filepath.Join(work, "next", p), live); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
func recoverSwap(root string) error {
	file := filepath.Join(root, journalName)
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var j swapJournal
	if json.Unmarshal(data, &j) != nil || filepath.Base(j.Work) != j.Work || !strings.HasPrefix(j.Work, ".vitropaste-swap-") {
		return errors.New("invalid storage recovery journal")
	}
	work := filepath.Join(root, j.Work)
	st, err := os.Lstat(work)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New("invalid storage recovery workspace")
	}
	for _, p := range dataParts {
		existed, ok := j.Existing[p]
		if !ok {
			continue
		}
		old := filepath.Join(work, "old", p)
		active := filepath.Join(root, p)
		if existed {
			if _, err := os.Lstat(old); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
		}
		if err := os.RemoveAll(active); err != nil {
			return err
		}
		if existed {
			if err := os.Rename(old, active); err != nil {
				return err
			}
		}
	}
	if err = os.Remove(file); err != nil {
		return err
	}
	return os.RemoveAll(work)
}

type copyOptions struct {
	merge, link bool
	images      storage.ImageResources
}

func copySelected(src, dst string, opts copyOptions) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if path == src && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		// 合并只保留本机可重建的网页缓存，其余资源仍按原规则补齐。
		if opts.merge && d.IsDir() && (rel == "link-icons" || rel == "link-thumbs") {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		if opts.images != nil && !opts.images.Includes(rel) {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unexpected special file %q", path)
		}
		if opts.merge {
			if _, err = os.Lstat(target); err == nil {
				return nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		// 合并只链接本库或私有暂存区内不会原地修改的图片。跨盘或不支持硬链接时回退到复制。
		if opts.link && strings.HasPrefix(filepath.ToSlash(rel), "clipboard-images/") && os.Link(path, target) == nil {
			return nil
		}
		return atomicfile.Write(target, func(w io.Writer) error {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(w, f)
			return err
		})
	})
}

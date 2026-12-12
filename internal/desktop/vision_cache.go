package desktop

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/vision"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform/fileimage"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/zeebo/blake3"
)

type imageTarget struct {
	generation uint64
	id         string
	index      int
}
type imageSource struct {
	path, cache string
	maxBytes    int64
}

var errSource = errors.New("图片已更改、无法读取或超过采集上限，请检查原文件")

// 所有文件均按库中的原始顺序定位，不接受 WebView 传入文件路径。
func imagePath(d *library.Data, item storage.Item, index int) (string, error) {
	if item.Sensitive || index < 0 {
		return "", errSource
	}
	if item.Kind == clipboard.Image && index == 0 {
		return clipboard.ImagePath(d.Layout.Resources(), item.Content, false)
	}
	if item.Kind != clipboard.Files || (item.Platform == "windows") != (runtime.GOOS == "windows") {
		return "", errSource
	}
	paths := clipboard.FilePaths(item.Content)
	if index >= len(paths) || !clipboard.ImageFileCandidate(paths[index]) {
		return "", errSource
	}
	if item.FileTypes != nil {
		types := strings.Split(*item.FileTypes, ",")
		if index < len(types) && types[index] == "d" {
			return "", errSource
		}
	}
	return paths[index], nil
}

func lookupImage(ctx context.Context, d *library.Data, t imageTarget) (imageSource, error) {
	if t.generation != d.Generation {
		return imageSource{}, sql.ErrNoRows
	}
	item, err := d.Store.Item(ctx, t.id)
	if err != nil {
		return imageSource{}, err
	}
	path, err := imagePath(d, item, t.index)
	if err != nil {
		return imageSource{}, err
	}
	return imageSource{path, filepath.Join(d.Layout.Anchor, "cache", "ai-images"), int64(d.Settings.Snapshot().Clipboard.Capture.MaxImageMB) << 20}, nil
}

func (src imageSource) hash() (string, error) {
	info, err := os.Lstat(src.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || (src.maxBytes > 0 && info.Size() > src.maxBytes) {
		return "", errSource
	}
	f, err := os.Open(src.path)
	if err != nil {
		return "", errSource
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !os.SameFile(info, stat) {
		return "", errSource
	}
	h := blake3.New()
	if n, err := io.Copy(h, io.LimitReader(f, info.Size()+1)); err != nil || n != info.Size() {
		return "", errSource
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (e *Engine) prepareImages(d *library.Data, id string, entry clipboard.Entry) {
	if entry.Kind != clipboard.Image && entry.Kind != clipboard.Files {
		return
	}
	if !vision.Load(d.Layout.Anchor).Ready() {
		return
	}
	gen := d.Generation
	var targets []imageTarget
	if entry.Kind == clipboard.Image {
		targets = append(targets, imageTarget{gen, id, 0})
	} else {
		for i, path := range clipboard.FilePaths(entry.Content) {
			if clipboard.ImageFileCandidate(path) {
				targets = append(targets, imageTarget{gen, id, i})
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	q := &e.vision
	q.mu.Lock()
	defer q.mu.Unlock()
	// 多文件也只运行两个本地任务，优先处理刚复制的记录。
	q.queue = append(targets, slices.DeleteFunc(q.queue, func(t imageTarget) bool { return t.id == id })...)
	for q.workers < 2 && q.workers < len(q.queue) {
		q.workers++
		go e.imageWorker()
	}
}
func (e *Engine) imageWorker() {
	q := &e.vision
	for {
		q.mu.Lock()
		if len(q.queue) == 0 {
			q.workers--
			q.mu.Unlock()
			return
		}
		t := q.queue[0]
		q.queue = q.queue[1:]
		q.mu.Unlock()
		// 预热失败不影响原记录。用户点击时再尝试一次并反馈错误。
		_, _, _, _ = e.thumbnail(context.Background(), t)
	}
}

func (e *Engine) thumbnail(ctx context.Context, t imageTarget) (imageSource, string, []byte, error) {
	var src imageSource
	err := e.Library.With(func(d *library.Data) error {
		var err error
		if !vision.Load(d.Layout.Anchor).Ready() {
			return context.Canceled
		}
		src, err = lookupImage(ctx, d, t)
		return err
	})
	if err != nil {
		return src, "", nil, err
	}
	hash, err := src.hash()
	if err != nil {
		return src, "", nil, err
	}
	path := filepath.Join(src.cache, hash+".thumb")
	var data []byte
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Size() <= 3_000_000 {
		data, _ = os.ReadFile(path)
	}
	create := !vision.Valid(data)
	if create {
		raw := fileimage.ScaledPNG(ctx, src.path, vision.Edge, src.maxBytes)
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return src, "", nil, errSource
		}
		data, err = vision.Thumbnail(ctx, img)
		if err != nil {
			return src, "", nil, err
		}
		if after, err := src.hash(); err != nil || after != hash {
			return src, "", nil, errSource
		}
	}
	err = e.Library.With(func(d *library.Data) error {
		e.vision.files.Lock()
		defer e.vision.files.Unlock()
		current, err := lookupImage(ctx, d, t)
		if err != nil || src != current || !vision.Load(d.Layout.Anchor).Ready() {
			return errSource
		}
		old, err := d.Store.TrackedImage(ctx, t.id, t.index)
		if err != nil {
			return err
		}
		if err = d.Store.TrackImage(ctx, t.id, t.index, hash); err != nil {
			return err
		}
		if old != "" && old != hash {
			e.removed.Store(true)
			if err = discardThumbnails(ctx, d, []string{old}); err != nil {
				return err
			}
		}
		if create {
			e.cacheDirty.Store(true)
			return atomicfile.Write(path, func(w io.Writer) error { _, err := w.Write(data); return err })
		}
		return nil
	})
	return src, hash, data, err
}

// 文件预览运行在后台。仅核对已有说明的文件，内容被替换后及时撤掉旧说明。
func (e *Engine) CheckFileDescription(ctx context.Context, gen uint64, id string, index int, expected string) {
	t := imageTarget{gen, id, index}
	var src imageSource
	if err := e.Library.With(func(d *library.Data) error {
		var err error
		src, err = lookupImage(ctx, d, t)
		return err
	}); err != nil {
		return
	}
	if hash, err := src.hash(); err != nil || hash == expected {
		return
	}
	_ = e.Library.With(func(d *library.Data) error {
		if gen != d.Generation {
			return nil
		}
		err := d.Store.SaveDescription(ctx, id, storage.ImageDescription{Index: index, Hash: expected})
		if err == nil {
			e.vision.mu.Lock()
			e.vision.events = append(e.vision.events, VisionEvent{Label: shell.Clipboard, ID: id})
			e.vision.mu.Unlock()
		}
		return err
	})
}

// 调用者持有 vision.files。哈希来自历史库，先校验文件名，再检查跨记录共享。
func discardThumbnails(ctx context.Context, d *library.Data, keys []string) error {
	for _, key := range keys {
		if len(key) != 64 {
			continue
		}
		if _, err := hex.DecodeString(key); err != nil {
			continue
		}
		used, err := d.Store.ImageKeyReferenced(ctx, key)
		if err != nil {
			return err
		}
		if !used {
			err = os.Remove(filepath.Join(d.Layout.Anchor, "cache", "ai-images", key+".thumb"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
func (e *Engine) cleanVision(ctx context.Context, d *library.Data) error {
	e.vision.files.Lock()
	defer e.vision.files.Unlock()
	dir := filepath.Join(d.Layout.Anchor, "cache", "ai-images")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	keep, err := d.Store.ImageCacheKeys(ctx)
	if err != nil {
		return err
	}
	var total int64
	var live []os.FileInfo
	for _, entry := range entries {
		key, ok := strings.CutSuffix(entry.Name(), ".thumb")
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		if !keep[key] {
			if err = os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else if info, err := entry.Info(); err == nil {
			live = append(live, info)
			total += info.Size()
		}
	}
	// 仅淘汰可重建的缩略图，保留哈希、用户编辑的描述和原图。
	const budget = 256 << 20
	if total > budget {
		slices.SortFunc(live, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
		for _, info := range live {
			if total <= budget {
				break
			}
			if err = os.Remove(filepath.Join(dir, info.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			total -= info.Size()
		}
	}
	return nil
}

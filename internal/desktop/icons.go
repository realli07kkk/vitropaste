package desktop

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/zeebo/blake3"
	"golang.org/x/image/draw"
)

type iconReader interface{ Icon(string, bool) []byte }

func storeIcon(root, dir string, data []byte) (string, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	if img.Bounds().Dx() > 64 || img.Bounds().Dy() > 64 {
		small := image.NewNRGBA(image.Rect(0, 0, 64, 64))
		draw.CatmullRom.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if err = png.Encode(&buf, small); err != nil {
			return "", err
		}
		data = buf.Bytes()
	}
	hash := blake3.Sum256(data)
	name := hex.EncodeToString(hash[:]) + ".png"
	path := filepath.Join(root, dir, name)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err = atomicfile.Write(path, func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	return name, nil
}
func cacheIcons(ctx context.Context, d *library.Data, b platform.Board, p platform.Payload, origin storage.Origin) {
	r, ok := b.(iconReader)
	if !ok {
		return
	}
	if app := origin.App; app != nil {
		file, err := d.Store.AppIcon(ctx, app.ID)
		if err == nil && file != nil && filepath.IsLocal(*file) {
			if _, err := os.Stat(filepath.Join(d.Layout.Resources(), "app-icons", *file)); err == nil {
				app.IconFile = file
			}
		}
		if app.IconFile == nil {
			if data := r.Icon(app.ID, true); len(data) > 0 {
				if name, err := storeIcon(d.Layout.Resources(), "app-icons", data); err == nil {
					app.IconFile = &name
				}
			}
		}
	}
	for _, f := range p.Files {
		key := strings.ToLower(filepath.Ext(f.Path))
		if f.Directory {
			key = "directory"
		} else if key == "" {
			key = "file"
		}
		if _, err := d.Store.FileIcon(ctx, key, origin.Platform); !errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if clipboard.NetworkPath(f.Path) {
			continue
		}
		data := r.Icon(f.Path, false)
		if len(data) == 0 {
			continue
		}
		if name, err := storeIcon(d.Layout.Resources(), "file-icons", data); err == nil {
			d.Store.SetFileIcon(ctx, storage.FileIcon{Key: key, Platform: origin.Platform, File: name})
		}
	}
}

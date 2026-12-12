package clipboard

import (
	"bytes"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/zeebo/blake3"
	"golang.org/x/image/draw"
)

// ImageFileCandidate 仅筛选可尝试预览的本机文件。实际格式由解码器确认。
func ImageFileCandidate(path string) bool {
	if !filepath.IsAbs(path) || NetworkPath(path) || strings.ContainsAny(path, "\x00\r\n") {
		return false
	}
	if runtime.GOOS == "windows" && strings.Contains(path[len(filepath.VolumeName(path)):], ":") {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".heic", ".heif", ".avif", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return true
	}
	return false
}

func ImagePath(resources, name string, thumb bool) (string, error) {
	hash, ok := strings.CutSuffix(name, ".png")
	if !ok || len(hash) != 64 {
		return "", errors.New("invalid image name")
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return "", errors.New("invalid image digest")
	}
	dir := "origin"
	if thumb {
		dir = "thumbnails"
	}
	return filepath.Join(resources, "clipboard-images", dir, hash[:2], name), nil
}
func PNGName(data []byte) string {
	sum := blake3.Sum256(data)
	return hex.EncodeToString(sum[:]) + ".png"
}

func StorePNG(resources string, data []byte) (Entry, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Entry{}, err
	}
	name := PNGName(data)
	dst, _ := ImagePath(resources, name, false)
	if _, err = os.Stat(dst); errors.Is(err, os.ErrNotExist) {
		err = atomicfile.Write(dst, func(w io.Writer) error { _, err := w.Write(data); return err })
	}
	if err != nil {
		return Entry{}, err
	}
	width, height, size := int64(cfg.Width), int64(cfg.Height), int64(len(data))
	return Entry{Kind: Image, Content: name, Width: &width, Height: &height, Size: &size}, nil
}
func Thumbnail(resources, name string) (string, error) {
	dst, err := ImagePath(resources, name, true)
	if err != nil {
		return "", err
	}
	if _, err = os.Stat(dst); err == nil {
		return dst, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	data, err := RenderThumbnail(resources, name)
	if err != nil {
		return "", err
	}
	return dst, atomicfile.Write(dst, func(w io.Writer) error { _, err := w.Write(data); return err })
}

// RenderThumbnail 仅解码和缩放，磁盘发布前由调用方重新核对历史记录。
func RenderThumbnail(resources, name string) ([]byte, error) {
	src, err := ImagePath(resources, name, false)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	b := im.Bounds()
	long := max(b.Dx(), b.Dy())
	var out image.Image = im
	if long > 300 {
		small := image.NewNRGBA(image.Rect(0, 0, max(1, b.Dx()*300/long), max(1, b.Dy()*300/long)))
		draw.CatmullRom.Scale(small, small.Bounds(), im, b, draw.Src, nil)
		out = small
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, out)
	return buf.Bytes(), err
}

//go:build !darwin

package fileimage

import (
	"bytes"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"

	"golang.org/x/image/draw"
)

var systemThumbnail func(string, int) []byte

func render(path string, edge int) []byte {
	if systemThumbnail != nil {
		if data := systemThumbnail(path, edge); len(data) != 0 {
			return data
		}
	}
	// 未提供系统缩略图时仍可处理 PNG 和 JPEG。限制完整解码的像素总量。
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil || (format != "png" && format != "jpeg") || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 24_000_000/cfg.Height {
		return nil
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	if longest := max(cfg.Width, cfg.Height); longest > edge {
		small := image.NewNRGBA(image.Rect(0, 0, max(1, cfg.Width*edge/longest), max(1, cfg.Height*edge/longest)))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = small
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil {
		return nil
	}
	return out.Bytes()
}

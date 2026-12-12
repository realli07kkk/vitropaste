package vision

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

const Edge = 2048

// 为最长提示词的 JSON 转义、模型名和 Base64 头预留空间。
const maxImage = 2_160_000

func Valid(data []byte) bool {
	if len(data) == 0 || len(data) > maxImage {
		return false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && (format == "png" || format == "jpeg") && max(cfg.Width, cfg.Height) <= Edge
}

// Thumbnail 总是重新编码，优先保留完整画面、文本锐度和透明度。
func Thumbnail(ctx context.Context, src image.Image) ([]byte, error) {
	b := src.Bounds()
	long := max(b.Dx(), b.Dy())
	if b.Empty() {
		return nil, errors.New("空图片")
	}
	for edge := min(Edge, long); edge > 0; edge = edge * 3 / 4 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		img := src
		if edge < long {
			scaled := image.NewNRGBA(image.Rect(0, 0, max(1, b.Dx()*edge/long), max(1, b.Dy()*edge/long)))
			draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), src, b, draw.Src, nil)
			img = scaled
		}
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(&buf, img); err != nil {
			return nil, err
		}
		if buf.Len() <= maxImage {
			return buf.Bytes(), nil
		}
		flat := image.NewRGBA(img.Bounds())
		draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
		for _, quality := range []int{90, 80, 70} {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			buf.Reset()
			if err := jpeg.Encode(&buf, flat, &jpeg.Options{Quality: quality}); err != nil {
				return nil, err
			}
			if buf.Len() <= maxImage {
				return buf.Bytes(), nil
			}
		}
	}
	return nil, errors.New("无法将缩略图压缩到 3 MB 内")
}

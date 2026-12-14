package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"strconv"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

// 预览和写回绑定同一代历史库、同一份 PNG。导入备份后即使 ID 相同也需重新预览。
func MarkupSource(generation uint64, name string) string {
	return strconv.FormatUint(generation, 10) + ":" + name
}

func prepareMarkup(ctx context.Context, d *library.Data, item storage.Item, m shell.Message, w *PreparedWrite) error {
	if m.Mode != "annotated" || m.Markup == nil || (m.Action != "copy" && m.Action != "paste") ||
		item.Kind != clipboard.Image || item.Sensitive || m.Markup.Source != MarkupSource(d.Generation, item.Content) {
		return errSource
	}
	p, err := payloadFor(d, item, false)
	if err != nil || clipboard.PNGName(p.PNG) != item.Content {
		return errSource
	}
	// 还原后沿用已校验的原始 PNG。无效图层绝不能自动回退到原图。
	name := item.Content
	if m.Markup.Original {
		if m.Markup.Layer != "" || len(m.Markup.Mosaics) != 0 {
			return errMarkup
		}
	} else {
		p.PNG, err = composeMarkup(ctx, p.PNG, m.Markup)
		if err != nil {
			return err
		}
		name = clipboard.PNGName(p.PNG)
	}
	// 复用次数记在原记录，监听防重使用实际写入的 PNG。
	w.Payload = p
	w.original = clipboard.PrepareWriteback(clipboard.Image, name)
	return nil
}

var errMarkup = errors.New("标注图层无效或尺寸与原图不符，请重新标注")

// 上限与 WebView 一致。先验证尺寸再解码，避免压缩后很小的图片耗尽内存。
func composeMarkup(ctx context.Context, src []byte, edit *shell.ImageMarkup) ([]byte, error) {
	if len(edit.Layer) == 0 || len(edit.Layer) > base64.StdEncoding.EncodedLen(8<<20) || len(edit.Mosaics) > 128 {
		return nil, errMarkup
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(src))
	if err != nil || max(cfg.Width, cfg.Height) > 16384 || cfg.Width*cfg.Height > 32<<20 {
		return nil, errSource
	}
	layer, err := base64.StdEncoding.DecodeString(edit.Layer)
	if err != nil {
		return nil, errMarkup
	}
	size, err := png.DecodeConfig(bytes.NewReader(layer))
	if err != nil || size.Width != cfg.Width || size.Height != cfg.Height {
		return nil, errMarkup
	}
	bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
	budget := 4 * cfg.Width * cfg.Height
	for _, r := range edit.Mosaics {
		if r.Empty() || !r.In(bounds) {
			return nil, errMarkup
		}
		budget -= r.Dx() * r.Dy()
		if budget < 0 {
			return nil, errMarkup
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	base, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, errSource
	}
	// 原图解码后只用于这次写回。彩色 PNG 直接复用像素缓冲，灰度和索引色才需转为真彩色。
	var dst draw.Image
	switch im := base.(type) {
	case *image.RGBA:
		dst = im
	case *image.NRGBA:
		dst = im
	case *image.RGBA64:
		dst = im
	case *image.NRGBA64:
		dst = im
	default:
		dst = image.NewNRGBA(bounds)
		draw.Draw(dst, bounds, im, image.Point{}, draw.Src)
	}
	for _, r := range edit.Mosaics {
		pixelate(dst, r)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	overlay, err := png.Decode(bytes.NewReader(layer))
	if err != nil {
		return nil, errMarkup
	}
	draw.Draw(dst, bounds, overlay, image.Point{}, draw.Over)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err = encoder.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), ctx.Err()
}

// 在原图坐标上固定采样网格，重叠的马赛克区域共用同一块的颜色。
func pixelate(dst draw.Image, r image.Rectangle) {
	b := dst.Bounds()
	step := max(8, (max(b.Dx(), b.Dy())+99)/100)
	for y := r.Min.Y / step * step; y < r.Max.Y; y += step {
		for x := r.Min.X / step * step; x < r.Max.X; x += step {
			tile := image.Rect(x, y, x+step, y+step).Intersect(b)
			c := dst.At(x+tile.Dx()/2, y+tile.Dy()/2)
			draw.Draw(dst, tile.Intersect(r), image.NewUniform(c), image.Point{}, draw.Src)
		}
	}
}

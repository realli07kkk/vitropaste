package linkpreview

import (
	"bytes"
	"encoding/binary"
	"image"
)

func iconThumbnail(data []byte, edge int) []byte {
	if len(data) < 6 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(data[4:6]))
	if n > (len(data)-6)/16 {
		return nil
	}
	for i := range n {
		entry := data[6+i*16:]
		size := int64(binary.LittleEndian.Uint32(entry[8:12]))
		offset := int64(binary.LittleEndian.Uint32(entry[12:16]))
		if offset < int64(6+n*16) || offset+size > int64(len(data)) {
			continue
		}
		frame := data[offset : offset+size]
		if bytes.HasPrefix(frame, []byte("\x89PNG\r\n\x1a\n")) {
			if icon := rasterThumbnail(frame, edge); icon != nil {
				return icon
			}
		} else if img := dibIcon(frame); img != nil {
			return encodeThumbnail(img, edge)
		}
	}
	return nil
}

// 常见的 32 位 ICO 在 BITMAPINFOHEADER 后以自下而上的顺序存放 BGRA 像素及一位透明遮罩。
func dibIcon(frame []byte) *image.NRGBA {
	le := binary.LittleEndian
	if len(frame) < 40 || le.Uint32(frame) != 40 || le.Uint16(frame[12:]) != 1 ||
		le.Uint16(frame[14:]) != 32 || le.Uint32(frame[16:]) != 0 || le.Uint32(frame[32:]) != 0 {
		return nil
	}
	width, doubledHeight := int(le.Uint32(frame[4:])), int(le.Uint32(frame[8:]))
	if width < 1 || width > 256 || doubledHeight < 2 || doubledHeight > 512 || doubledHeight%2 != 0 {
		return nil
	}
	height := doubledHeight / 2
	pixelEnd := 40 + width*height*4
	if pixelEnd > len(frame) {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	hasAlpha := false
	for y := 0; y < height; y++ {
		src := frame[40+(height-1-y)*img.Stride:]
		dst := img.Pix[y*img.Stride:]
		for i := 0; i < img.Stride; i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], src[i+3]
			hasAlpha = hasAlpha || src[i+3] != 0
		}
	}
	if !hasAlpha {
		mask := frame[pixelEnd:]
		stride := (width + 31) / 32 * 4
		if len(mask) < stride*height {
			return nil
		}
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				if mask[(height-1-y)*stride+x/8]&(0x80>>(x%8)) == 0 {
					img.Pix[img.PixOffset(x, y)+3] = 255
				}
			}
		}
	}
	return img
}

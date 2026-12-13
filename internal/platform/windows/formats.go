package windows

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"strconv"
	"strings"

	"golang.org/x/image/bmp"
)

func htmlBytes(fragment string) []byte {
	const template = "Version:1.0\r\nStartHTML:%010d\r\nEndHTML:%010d\r\nStartFragment:%010d\r\nEndFragment:%010d\r\n"
	const open = "<html><body><!--StartFragment-->"
	const close = "<!--EndFragment--></body></html>"
	start := len(fmt.Sprintf(template, 0, 0, 0, 0))
	frag := start + len(open)
	end := frag + len(fragment)
	return []byte(fmt.Sprintf(template, start, end+len(close), frag, end) + open + fragment + close + "\x00")
}
func parseHTML(data []byte) string {
	data = bytes.TrimRight(data, "\x00")
	offset := func(key string) int {
		for _, line := range strings.SplitN(string(data[:min(2048, len(data))]), "\n", 32) {
			if n, ok := strings.CutPrefix(line, key+":"); ok {
				v, err := strconv.Atoi(strings.TrimSpace(n))
				if err == nil {
					return v
				}
			}
		}
		return -1
	}
	a, z := offset("StartFragment"), offset("EndFragment")
	if a >= 0 && a <= z && z <= len(data) {
		return string(data[a:z])
	}
	open, close := []byte("<!--StartFragment-->"), []byte("<!--EndFragment-->")
	if a = bytes.Index(data, open); a >= 0 {
		tail := data[a+len(open):]
		if z = bytes.Index(tail, close); z >= 0 {
			return string(tail[:z])
		}
	}
	a, z = offset("StartHTML"), offset("EndHTML")
	if a >= 0 && a < z && z <= len(data) {
		return string(data[a:z])
	}
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		return string(data)
	}
	return ""
}

// DIB 没有 BMP 的 14 字节文件头。恢复像素偏移后用 Go 解码。
func dibPNG(dib []byte) ([]byte, error) {
	if len(dib) < 40 {
		return nil, errors.New("short bitmap")
	}
	le := binary.LittleEndian
	header := int(le.Uint32(dib))
	bits := int(le.Uint16(dib[14:]))
	palette := int(le.Uint32(dib[32:]))
	if header < 40 || header > len(dib) {
		return nil, errors.New("invalid bitmap header")
	}
	if palette == 0 && bits <= 8 {
		palette = 1 << bits
	}
	offset := header + 4*palette
	if header == 40 && le.Uint32(dib[16:]) == 3 {
		offset += 12
	}
	if offset > len(dib) {
		return nil, errors.New("invalid bitmap palette")
	}
	// BI_BITFIELDS 的标准 BGRX 掩码可无损表示为 40 字节的 BI_RGB。
	if bits == 32 && le.Uint32(dib[16:]) == 3 && len(dib) >= 52 && le.Uint32(dib[40:]) == 0xff0000 && le.Uint32(dib[44:]) == 0xff00 && le.Uint32(dib[48:]) == 0xff && (header < 56 || le.Uint32(dib[52:]) == 0) {
		normalized := make([]byte, 40, 40+len(dib)-offset)
		copy(normalized, dib[:40])
		le.PutUint32(normalized, 40)
		le.PutUint32(normalized[16:], 0)
		le.PutUint32(normalized[32:], 0)
		dib = append(normalized, dib[offset:]...)
		offset = 40
	}
	width, height := int64(int32(le.Uint32(dib[4:]))), int64(int32(le.Uint32(dib[8:])))
	if height < 0 {
		height = -height
	}
	stride := (width*int64(bits) + 31) / 32 * 4
	if width <= 0 || height <= 0 || stride <= 0 || height > int64(len(dib)-offset)/stride {
		return nil, errors.New("invalid bitmap dimensions")
	}
	file := make([]byte, 14+len(dib))
	copy(file, "BM")
	le.PutUint32(file[2:], uint32(14+len(dib)))
	le.PutUint32(file[10:], uint32(offset+14))
	copy(file[14:], dib)
	im, err := bmp.Decode(bytes.NewReader(file))
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	err = enc.Encode(&b, im)
	return b.Bytes(), err
}
func pngDIB(data []byte) ([]byte, error) {
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	stride := (w*3 + 3) &^ 3
	buf := make([]byte, 40+stride*h)
	le := binary.LittleEndian
	le.PutUint32(buf, 40)
	le.PutUint32(buf[4:], uint32(w))
	le.PutUint32(buf[8:], uint32(h))
	le.PutUint16(buf[12:], 1)
	le.PutUint16(buf[14:], 24)
	le.PutUint32(buf[20:], uint32(h*stride))
	var pix []byte
	var srcStride int
	switch src := im.(type) {
	case *image.RGBA:
		if src.Opaque() {
			pix, srcStride = src.Pix, src.Stride
		}
	case *image.NRGBA:
		if src.Opaque() {
			pix, srcStride = src.Pix, src.Stride
		}
	}
	if pix == nil {
		opaque := image.NewRGBA(b)
		draw.Draw(opaque, b, image.White, image.Point{}, draw.Src)
		draw.Draw(opaque, b, im, b.Min, draw.Over)
		pix, srcStride = opaque.Pix, opaque.Stride
	}
	for y := 0; y < h; y++ {
		row := buf[40+(h-y-1)*stride:]
		srcRow := pix[y*srcStride:]
		for x := 0; x < w; x++ {
			i := x * 4
			row[3*x], row[3*x+1], row[3*x+2] = srcRow[i+2], srcRow[i+1], srcRow[i]
		}
	}
	return buf, nil
}

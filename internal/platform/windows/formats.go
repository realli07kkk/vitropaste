package windows

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image/color"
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
	file := make([]byte, 14)
	copy(file, "BM")
	le.PutUint32(file[2:], uint32(14+len(dib)))
	le.PutUint32(file[10:], uint32(offset+14))
	im, err := bmp.Decode(bytes.NewReader(append(file, dib...)))
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = png.Encode(&b, im)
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
	for y := 0; y < h; y++ {
		row := buf[40+(h-y-1)*stride:]
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(im.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			copy(row[x*3:], []byte{c.B, c.G, c.R})
		}
	}
	return buf, nil
}

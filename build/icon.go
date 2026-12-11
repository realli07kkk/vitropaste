//go:build ignore

// 生成发布图标：半透明叠页和 V 形刻线，全部采用中性灰。
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func rounded(x, y, cx, cy, w, h, r float64) float64 {
	dx, dy := math.Abs(x-cx)-w/2+r, math.Abs(y-cy)-h/2+r
	return math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
}
func line(x, y, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := max(0., min(1., ((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(x-ax-t*dx, y-ay-t*dy)
}
func pixel(x, y float64) (float64, float64) {
	if rounded(x, y, .50, .50, .87, .87, .204) > 0 {
		return 0, 0
	}
	g := 238 - 37*y - 14*x
	if d := rounded(x, y, .50, .50, .87, .87, .204); d > -.009 {
		g = 207 + 38*(1-y)
	}
	if d := rounded(x, y, .44, .45, .44, .54, .065); d < 0 {
		g = 130 + 25*(1-y)
		if d > -.012 {
			g = 198
		}
	}
	if d := rounded(x, y, .54, .54, .45, .54, .065); d < 0 {
		g = 246 - 17*y
		if d > -.012 {
			g = 214 - 25*y
		}
	}
	if min(line(x, y, .414, .47, .505, .62), line(x, y, .505, .62, .658, .423)) < .025 {
		g = 53 + 24*y
	}
	return g, 1
}
func raster(n int) []byte {
	im := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var sum, a float64
			for sy := 0; sy < 4; sy++ {
				for sx := 0; sx < 4; sx++ {
					g, k := pixel((float64(x)+(float64(sx)+.5)/4)/float64(n), (float64(y)+(float64(sy)+.5)/4)/float64(n))
					sum += g * k
					a += k
				}
			}
			if a > 0 {
				g := uint8(sum/a + .5)
				im.SetNRGBA(x, y, color.NRGBA{g, g, g, uint8(255*a/16 + .5)})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
func main() {
	root := os.Args[1]
	if err := os.MkdirAll(root, 0755); err != nil {
		panic(err)
	}
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(root, name), data, 0644); err != nil {
			panic(err)
		}
	}
	write("icon.png", raster(1024))
	sizes := []int{16, 32, 48, 64, 128, 256}
	ico := make([]byte, 6+len(sizes)*16)
	le := binary.LittleEndian
	le.PutUint16(ico[2:], 1)
	le.PutUint16(ico[4:], uint16(len(sizes)))
	for i, n := range sizes {
		img := raster(n)
		entry := ico[6+i*16:]
		entry[0], entry[1] = byte(n), byte(n)
		le.PutUint16(entry[4:], 1)
		le.PutUint16(entry[6:], 32)
		le.PutUint32(entry[8:], uint32(len(img)))
		le.PutUint32(entry[12:], uint32(len(ico)))
		ico = append(ico, img...)
	}
	write("icon.ico", ico)
}

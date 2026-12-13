package windows

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestRichClipboardWireFormats(t *testing.T) {
	const html = "<p>重庆🙂</p>"
	if got := parseHTML(htmlBytes(html)); got != html {
		t.Fatal(got)
	}
	im := image.NewRGBA(image.Rect(0, 0, 3, 2))
	im.Set(1, 0, color.RGBA{R: 127, B: 200, A: 255})
	var buf bytes.Buffer
	png.Encode(&buf, im)
	dib, err := pngDIB(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	wire, err := dibPNG(dib)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	if color.NRGBAModel.Convert(decoded.At(0, 0)) != (color.NRGBA{255, 255, 255, 255}) {
		t.Fatal("transparent pixel not composited on white")
	}
	if color.NRGBAModel.Convert(decoded.At(1, 0)) != (color.NRGBA{R: 127, B: 200, A: 255}) {
		t.Fatal("bitmap changed")
	}

	// 不透明 RGBA/NRGBA 走零二次分配快路径，结果仍须像素级准确。
	opaque := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			opaque.SetNRGBA(x, y, color.NRGBA{R: uint8(20 * x), G: uint8(40 * y), B: 180, A: 255})
		}
	}
	var obuf bytes.Buffer
	if err := png.Encode(&obuf, opaque); err != nil {
		t.Fatal(err)
	}
	odib, err := pngDIB(obuf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	owire, err := dibPNG(odib)
	if err != nil {
		t.Fatal(err)
	}
	odec, err := png.Decode(bytes.NewReader(owire))
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			want := opaque.NRGBAAt(x, y)
			if got := color.NRGBAModel.Convert(odec.At(x, y)); got != want {
				t.Fatalf("opaque pixel (%d,%d) = %v, want %v", x, y, got, want)
			}
		}
	}
}

func TestDIBPreservesPNGIdentity(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 128, 96))
	for y := range 96 {
		for x := range 128 {
			im.SetRGBA(x, y, color.RGBA{R: byte(x), G: byte(y), B: 80, A: 255})
		}
	}
	var original bytes.Buffer
	if err := png.Encode(&original, im); err != nil {
		t.Fatal(err)
	}
	bitmap, err := pngDIB(original.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := dibPNG(bitmap)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original.Bytes(), encoded) {
		t.Fatal("DIB re-encoding changed the legacy PNG fingerprint")
	}
}

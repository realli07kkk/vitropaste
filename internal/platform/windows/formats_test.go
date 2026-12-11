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
}

//go:build !cgo

package windows

import (
	"bytes"
	"github.com/zzl/go-win32api/v2/win32"
	"image"
	"image/png"
	"unsafe"
)

func (b *Board) Icon(path string, application bool) []byte {
	var info win32.SHFILEINFOW
	if win32.SHGetFileInfoW(win32.StrToPwstr(path), 0, &info, uint32(unsafe.Sizeof(info)), win32.SHGFI_ICON|win32.SHGFI_LARGEICON) == 0 || info.HIcon == 0 {
		return nil
	}
	defer win32.DestroyIcon(info.HIcon)
	dc := win32.CreateCompatibleDC(0)
	if dc == 0 {
		return nil
	}
	defer win32.DeleteDC(dc)
	const size = 32
	var data unsafe.Pointer
	bi := win32.BITMAPINFO{BmiHeader: win32.BITMAPINFOHEADER{BiSize: uint32(unsafe.Sizeof(win32.BITMAPINFOHEADER{})), BiWidth: size, BiHeight: -size, BiPlanes: 1, BiBitCount: 32}}
	bitmap, _ := win32.CreateDIBSection(dc, &bi, win32.DIB_RGB_COLORS, unsafe.Pointer(&data), 0, 0)
	if bitmap == 0 || data == nil {
		return nil
	}
	defer win32.DeleteObject(bitmap)
	prev := win32.SelectObject(dc, bitmap)
	defer win32.SelectObject(dc, prev)
	if ok, _ := win32.DrawIconEx(dc, 0, 0, info.HIcon, size, size, 0, 0, win32.DI_NORMAL); ok == 0 {
		return nil
	}
	win32.GdiFlush()
	src := unsafe.Slice((*byte)(data), size*size*4)
	im := image.NewRGBA(image.Rect(0, 0, size, size))
	for i := 0; i < len(src); i += 4 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = src[i+2], src[i+1], src[i], src[i+3]
	}
	var out bytes.Buffer
	if png.Encode(&out, im) != nil {
		return nil
	}
	return out.Bytes()
}

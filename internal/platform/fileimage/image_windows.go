package fileimage

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
)

func init() { systemThumbnail = shellThumbnail }

func shellThumbnail(path string, edge int) []byte {
	// 使用系统图像处理器（包括已安装的 HEIF 扩展），禁止回退到文件图标。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if win32.CoInitializeEx(nil, win32.COINIT_APARTMENTTHREADED) < 0 {
		return nil
	}
	defer win32.CoUninitialize()
	var factory *win32.IShellItemImageFactory
	if win32.SHCreateItemFromParsingName(win32.StrToPwstr(filepath.Clean(path)), nil, &win32.IID_IShellItemImageFactory, unsafe.Pointer(&factory)) < 0 {
		return nil
	}
	defer factory.Release()
	var bitmap win32.HBITMAP
	size := win32.SIZE{Cx: int32(edge), Cy: int32(edge)}
	if factory.GetImage(size, win32.SIIGBF_THUMBNAILONLY, &bitmap) < 0 || bitmap == 0 {
		return nil
	}
	defer win32.DeleteObject(bitmap)
	var bm win32.BITMAP
	if win32.GetObjectW(bitmap, int32(unsafe.Sizeof(bm)), unsafe.Pointer(&bm)) == 0 {
		return nil
	}
	w, h := bm.BmWidth, bm.BmHeight
	if w <= 0 || h <= 0 || max(w, h) > int32(edge) {
		return nil
	}
	dc := win32.CreateCompatibleDC(0)
	if dc == 0 {
		return nil
	}
	defer win32.DeleteDC(dc)
	info := win32.BITMAPINFO{BmiHeader: win32.BITMAPINFOHEADER{
		BiSize: uint32(unsafe.Sizeof(win32.BITMAPINFOHEADER{})), BiWidth: w, BiHeight: -h, BiPlanes: 1, BiBitCount: 32,
	}}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	if win32.GetDIBits(dc, bitmap, 0, uint32(h), unsafe.Pointer(&img.Pix[0]), &info, win32.DIB_RGB_COLORS) != h {
		return nil
	}
	// BI_RGB 也可能返回不含 alpha 的 BGRX，保留有效的透明度。
	var alpha byte
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
		alpha |= img.Pix[i+3]
	}
	if alpha == 0 {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil {
		return nil
	}
	return out.Bytes()
}

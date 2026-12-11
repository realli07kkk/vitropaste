//go:build !cgo

package windows

import (
	"fmt"
	"unsafe"

	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/zzl/go-win32api/v2/win32"
)

// Drag uses a Shell data object so targets can request text, rich text and file lists independently.
func (b *Board) Drag(p platform.Payload) error {
	formats, err := b.wireFormats(p)
	if err != nil {
		return err
	}
	if hr := win32.OleInitialize(nil); hr < 0 {
		return fmt.Errorf("OLE: 0x%x", uint32(hr))
	}
	defer win32.OleUninitialize()
	var obj *win32.IDataObject
	hr := win32.SHCreateDataObject(nil, 0, nil, nil, &win32.IID_IDataObject, unsafe.Pointer(&obj))
	if hr < 0 {
		return fmt.Errorf("drag object: 0x%x", uint32(hr))
	}
	defer obj.Release()
	for _, f := range formats {
		h, err := win32.GlobalAlloc(win32.GMEM_MOVEABLE, uintptr(len(f.data)))
		if h == 0 {
			return err
		}
		mem, err := win32.GlobalLock(h)
		if mem == nil {
			win32.GlobalFree(h)
			return err
		}
		copy(unsafe.Slice((*byte)(mem), len(f.data)), f.data)
		win32.GlobalUnlock(h)
		format := win32.FORMATETC{CfFormat: uint16(f.id), DwAspect: uint32(win32.DVASPECT_CONTENT), Lindex: -1, Tymed: uint32(win32.TYMED_HGLOBAL)}
		medium := win32.STGMEDIUM{Tymed: win32.TYMED_HGLOBAL}
		*medium.HGlobal() = h
		if hr := obj.SetData(&format, &medium, 1); hr < 0 {
			win32.GlobalFree(h)
			return fmt.Errorf("drag format: 0x%x", uint32(hr))
		}
	}
	var helper *win32.IDragSourceHelper
	if win32.CoCreateInstance(&win32.CLSID_DragDropHelper, nil, win32.CLSCTX_INPROC_SERVER, &win32.IID_IDragSourceHelper, unsafe.Pointer(&helper)) >= 0 {
		defer helper.Release()
		const w, h = 80, 40
		var pixels [w * h]uint32
		for y := 2; y < h-2; y++ {
			for x := 2; x < w-2; x++ {
				pixels[y*w+x] = 0xe0b0b0b0
				if x > 12 && x < 64 && (y == 13 || y == 19 || y == 25) {
					pixels[y*w+x] = 0xff454545
				}
			}
		}
		bitmap := win32.CreateBitmap(w, h, 1, 32, unsafe.Pointer(&pixels[0]))
		if bitmap != 0 {
			image := win32.SHDRAGIMAGE{SizeDragImage: win32.SIZE{Cx: w, Cy: h}, PtOffset: win32.POINT{X: 12, Y: 10}, HbmpDragImage: bitmap, CrColorKey: 0xffffffff}
			if helper.InitializeFromBitmap(&image, obj) < 0 {
				win32.DeleteObject(bitmap)
			}
		}
	}
	var effect win32.DROPEFFECT
	if hr = win32.SHDoDragDrop(b.owner, obj, nil, win32.DROPEFFECT_COPY, &effect); hr < 0 {
		return fmt.Errorf("drag: 0x%x", uint32(hr))
	}
	return nil
}

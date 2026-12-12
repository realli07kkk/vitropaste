package fileimage

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/go-macos/objc"
)

type id = objc.ID

type imageIO struct {
	source                          func(id, id) id
	fileType                        func(id) id
	primary                         func(id) uintptr
	thumbnail                       func(id, uintptr, id) id
	release                         func(id)
	always, transform, maxPixelSize id
}

var loadImageIO = sync.OnceValue(func() *imageIO {
	h, err := objc.Open("/System/Library/Frameworks/ImageIO.framework/ImageIO")
	if err != nil || objc.Load(objc.AppKit) != nil {
		return nil
	}
	// ImageIO 导出的选项是 CFStringRef 常量，符号地址指向常量本身。
	var symbol func(uintptr, string) *id
	purego.RegisterLibFunc(&symbol, purego.RTLD_DEFAULT, "dlsym")
	always := symbol(h, "kCGImageSourceCreateThumbnailFromImageAlways")
	transform := symbol(h, "kCGImageSourceCreateThumbnailWithTransform")
	maxPixelSize := symbol(h, "kCGImageSourceThumbnailMaxPixelSize")
	if always == nil || transform == nil || maxPixelSize == nil {
		return nil
	}
	api := &imageIO{always: *always, transform: *transform, maxPixelSize: *maxPixelSize}
	purego.RegisterLibFunc(&api.source, h, "CGImageSourceCreateWithURL")
	purego.RegisterLibFunc(&api.fileType, h, "CGImageSourceGetType")
	purego.RegisterLibFunc(&api.primary, h, "CGImageSourceGetPrimaryImageIndex")
	purego.RegisterLibFunc(&api.thumbnail, h, "CGImageSourceCreateThumbnailAtIndex")
	purego.RegisterLibFunc(&api.release, purego.RTLD_DEFAULT, "CFRelease")
	return api
})

func render(path string, edge int) (out []byte) {
	api := loadImageIO()
	if api == nil {
		return nil
	}
	objc.AutoreleasePool(func() {
		url := objc.ClassID("NSURL").Send(objc.Sel("fileURLWithPath:"), objc.NSString(path))
		src := api.source(url, 0)
		if src == 0 {
			return
		}
		defer api.release(src)
		switch objc.GoString(api.fileType(src)) {
		case "public.jpeg", "public.png", "public.heic", "public.heif", "public.avif", "com.compuserve.gif", "org.webmproject.webp", "com.microsoft.bmp", "public.tiff":
		default:
			return
		}
		// 直接按目标边长解码主图，并应用照片的方向信息。
		opts := objc.ClassID("NSMutableDictionary").Send(objc.Sel("dictionary"))
		yes := objc.ClassID("NSNumber").Send(objc.Sel("numberWithBool:"), true)
		size := objc.ClassID("NSNumber").Send(objc.Sel("numberWithInt:"), int32(edge))
		set := objc.Sel("setObject:forKey:")
		opts.Send(set, yes, api.always)
		opts.Send(set, yes, api.transform)
		opts.Send(set, size, api.maxPixelSize)
		img := api.thumbnail(src, api.primary(src), opts)
		if img == 0 {
			return
		}
		defer api.release(img)
		rep := objc.ClassID("NSBitmapImageRep").Send(objc.Sel("alloc")).Send(objc.Sel("initWithCGImage:"), img)
		defer rep.Send(objc.Sel("release"))
		data := rep.Send(objc.Sel("representationUsingType:properties:"), uintptr(4), objc.ClassID("NSDictionary").Send(objc.Sel("dictionary")))
		n := data.Send(objc.Sel("length"))
		if n > 0 {
			out = make([]byte, n)
			data.Send(objc.Sel("getBytes:length:"), unsafe.Pointer(&out[0]), n)
		}
	})
	return out
}

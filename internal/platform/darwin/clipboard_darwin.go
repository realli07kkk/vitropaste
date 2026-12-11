//go:build !cgo

package darwin

import (
	"errors"
	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"os"
	"unsafe"
)

type id = objc.ID

func send(o id, selector string, args ...any) id { return o.Send(objc.Sel(selector), args...) }
func class(name string) id                       { return objc.ClassID(name) }

type Board struct{ pb id }

func General() (*Board, error) {
	if err := objc.Load(objc.AppKit); err != nil {
		return nil, err
	}
	pb := send(class("NSPasteboard"), "generalPasteboard")
	if pb == 0 {
		return nil, errors.New("system pasteboard unavailable")
	}
	return &Board{pb}, nil
}
func (b *Board) Sequence() uint64                                  { return objc.Send[uint64](b.pb, objc.Sel("changeCount")) }
func (b *Board) Read(c settings.Capture) (platform.Payload, error) { return platform.Select(c, b) }
func typeName(kind string) string {
	switch kind {
	case "html":
		return "public.html"
	case "rtf":
		return "public.rtf"
	case "text":
		return "public.utf8-plain-text"
	case "image":
		return "public.png"
	}
	return ""
}
func dataBytes(data id, limit uint64) []byte {
	n := objc.Send[uint64](data, objc.Sel("length"))
	if n == 0 || (limit > 0 && n > limit) {
		return nil
	}
	out := make([]byte, n)
	send(data, "getBytes:length:", unsafe.Pointer(&out[0]), uintptr(n))
	return out
}
func makeData(bytes []byte) id {
	return send(class("NSData"), "dataWithBytes:length:", unsafe.Pointer(unsafe.SliceData(bytes)), uintptr(len(bytes)))
}
func (b *Board) Text(format string, limit uint64) (string, error) {
	data := send(b.pb, "dataForType:", objc.NSString(typeName(format)))
	return string(dataBytes(data, limit)), nil
}
func (b *Board) Image(limit uint64) ([]byte, error) {
	png := send(b.pb, "dataForType:", objc.NSString("public.png"))
	if png == 0 {
		tiff := send(b.pb, "dataForType:", objc.NSString("public.tiff"))
		if tiff == 0 {
			return nil, nil
		}
		rep := send(class("NSBitmapImageRep"), "imageRepWithData:", tiff)
		png = send(rep, "representationUsingType:properties:", uintptr(4), send(class("NSDictionary"), "dictionary"))
	}
	return dataBytes(png, limit), nil
}
func (b *Board) Files() ([]clipboard.File, error) {
	classes := send(class("NSArray"), "arrayWithObject:", class("NSURL"))
	options := send(class("NSDictionary"), "dictionaryWithObject:forKey:", send(class("NSNumber"), "numberWithBool:", true), objc.NSString("NSPasteboardURLReadingFileURLsOnlyKey"))
	urls := send(b.pb, "readObjectsForClasses:options:", classes, options)
	var files []clipboard.File
	for i := 0; i < int(send(urls, "count")); i++ {
		url := send(urls, "objectAtIndex:", i)
		if !objc.Send[bool](url, objc.Sel("isFileURL")) {
			continue
		}
		path := objc.GoString(send(url, "path"))
		if path == "" {
			continue
		}
		st, err := os.Stat(path)
		files = append(files, clipboard.File{Path: path, Directory: err == nil && st.IsDir()})
	}
	return files, nil
}
func (b *Board) Write(p platform.Payload) error {
	items := send(class("NSMutableArray"), "array")
	if p.Kind == clipboard.Files {
		for _, f := range p.Files {
			url := send(class("NSURL"), "fileURLWithPath:", objc.NSString(f.Path))
			if url == 0 {
				return errors.New("invalid file URL")
			}
			send(items, "addObject:", url)
		}
	} else {
		item := send(class("NSPasteboardItem"), "new")
		defer send(item, "release")
		set := func(kind string, data []byte) bool {
			return objc.Send[bool](item, objc.Sel("setData:forType:"), makeData(data), objc.NSString(typeName(kind)))
		}
		switch p.Kind {
		case clipboard.Text:
			if !set("text", []byte(p.Text.Plain)) || (p.Text.HTML != "" && !set("html", []byte(p.Text.HTML))) || (p.Text.RTF != "" && !set("rtf", []byte(p.Text.RTF))) {
				return errors.New("cannot prepare text")
			}
		case clipboard.Image:
			if !set("image", p.PNG) {
				return errors.New("cannot prepare image")
			}
		default:
			return errors.New("invalid pasteboard payload")
		}
		send(items, "addObject:", item)
	}
	if send(items, "count") == 0 {
		return errors.New("nothing to copy")
	}
	send(b.pb, "clearContents")
	if !objc.Send[bool](b.pb, objc.Sel("writeObjects:"), items) {
		return errors.New("pasteboard write failed")
	}
	return nil
}
func (b *Board) Foreground() storage.Origin {
	app := send(send(class("NSWorkspace"), "sharedWorkspace"), "frontmostApplication")
	o := storage.Origin{Platform: "macos"}
	ident := objc.GoString(send(app, "bundleIdentifier"))
	if ident != "" {
		o.App = &storage.SourceApp{ID: ident, Name: objc.GoString(send(app, "localizedName"))}
	}
	return o
}

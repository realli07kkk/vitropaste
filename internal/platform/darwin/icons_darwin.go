//go:build !cgo

package darwin

import "github.com/go-macos/objc"

func (b *Board) Icon(identifier string, application bool) []byte {
	workspace := send(class("NSWorkspace"), "sharedWorkspace")
	path := objc.NSString(identifier)
	if application {
		url := send(workspace, "URLForApplicationWithBundleIdentifier:", path)
		if url == 0 {
			return nil
		}
		path = send(url, "path")
	}
	icon := send(workspace, "iconForFile:", path)
	rep := send(class("NSBitmapImageRep"), "imageRepWithData:", send(icon, "TIFFRepresentation"))
	return dataBytes(send(rep, "representationUsingType:properties:", uintptr(4), send(class("NSDictionary"), "dictionary")), 0)
}

//go:build !cgo

package darwin

import (
	"github.com/go-macos/objc"
	"path/filepath"
)

func Choose(mode string) string {
	var panel id
	if mode == "save" || mode == "saveImage" {
		panel = send(class("NSSavePanel"), "savePanel")
		name := "VitroPaste.vitropastebak"
		if mode == "saveImage" {
			name = "Image.png"
		}
		send(panel, "setNameFieldStringValue:", objc.NSString(name))
	} else {
		panel = send(class("NSOpenPanel"), "openPanel")
		send(panel, "setCanChooseDirectories:", mode == "folder")
		send(panel, "setCanChooseFiles:", mode != "folder")
	}
	if send(panel, "runModal") != 1 {
		return ""
	}
	return objc.GoString(send(send(panel, "URL"), "path"))
}

func OpenTarget(target string, reveal bool) bool {
	ws := send(class("NSWorkspace"), "sharedWorkspace")
	if reveal {
		return objc.Send[bool](ws, objc.Sel("selectFile:inFileViewerRootedAtPath:"), objc.NSString(target), objc.NSString(""))
	}
	var u id
	if filepath.IsAbs(target) {
		u = send(class("NSURL"), "fileURLWithPath:", objc.NSString(target))
	} else {
		u = send(class("NSURL"), "URLWithString:", objc.NSString(target))
	}
	return u != 0 && objc.Send[bool](ws, objc.Sel("openURL:"), u)
}

func StartupError(err error) {
	if objc.Load(objc.AppKit) != nil {
		return
	}
	objc.AutoreleasePool(func() {
		app := objc.App()
		send(app, "activateIgnoringOtherApps:", true)
		alert := send(class("NSAlert"), "new")
		defer send(alert, "release")
		send(alert, "setMessageText:", objc.NSString("VitroPaste"))
		send(alert, "setInformativeText:", objc.NSString(err.Error()))
		send(alert, "runModal")
	})
}

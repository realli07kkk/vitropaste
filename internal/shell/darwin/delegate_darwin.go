//go:build !cgo

package darwin

import (
	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/backup"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

func (a *app) installDelegate() error {
	c, err := objc.RegisterClass("VitroPasteApplicationDelegate", objc.GetClass("NSObject"), []objc.MethodDef{
		{Cmd: sel("applicationShouldHandleReopen:hasVisibleWindows:"), Fn: func(_ id, _ objc.SEL, _ id, _ bool) bool { a.show(shell.Clipboard); return true }},
		{Cmd: sel("application:openURLs:"), Fn: func(_ id, _ objc.SEL, _ id, urls id) {
			for i := 0; i < int(msg(urls, "count")); i++ {
				u := msg(urls, "objectAtIndex:", i)
				if !objc.Send[bool](u, sel("isFileURL")) {
					continue
				}
				path := objc.GoString(msg(u, "path"))
				if backup.Accepts(path) {
					a.session.SetPendingBackup(path)
					a.show(shell.Preference)
					break
				}
			}
		}},
	})
	if err != nil {
		return err
	}
	a.delegate = msg(id(c), "new")
	msg(objc.App(), "setDelegate:", a.delegate)
	return nil
}

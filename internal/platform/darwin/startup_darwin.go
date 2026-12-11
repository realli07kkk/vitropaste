//go:build !cgo

package darwin

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

func Locale() string {
	if objc.Load(objc.Foundation) != nil {
		return ""
	}
	var tag string
	objc.AutoreleasePool(func() {
		langs := send(class("NSLocale"), "preferredLanguages")
		tag = objc.GoString(send(langs, "firstObject"))
	})
	return tag
}
func SetAutoStart(enabled bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, "Library", "LaunchAgents", shell.AppID+".plist")
	if !enabled {
		if err = os.Remove(path); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return atomicfile.Write(path, func(w io.Writer) error {
		if _, err := io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>`+shell.AppID+`</string><key>ProgramArguments</key><array><string>`); err != nil {
			return err
		}
		if err := xml.EscapeText(w, []byte(exe)); err != nil {
			return err
		}
		_, err := io.WriteString(w, `</string><string>--auto-launch</string></array><key>RunAtLoad</key><true/></dict></plist>`)
		return err
	})
}

//go:build !cgo

package darwin

import (
	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"time"
)

func (a *app) position(w *window) {
	cursor := objc.Send[objc.NSPoint](objc.ClassID("NSEvent"), sel("mouseLocation"))
	screen := msg(objc.ClassID("NSScreen"), "mainScreen")
	screens := msg(objc.ClassID("NSScreen"), "screens")
	for i := 0; i < int(msg(screens, "count")); i++ {
		s := msg(screens, "objectAtIndex:", i)
		f := objc.Send[objc.NSRect](s, sel("frame"))
		if cursor.X >= f.Origin.X && cursor.X < f.Origin.X+f.Size.Width && cursor.Y >= f.Origin.Y && cursor.Y < f.Origin.Y+f.Size.Height {
			screen = s
			break
		}
	}
	frame := objc.Send[objc.NSRect](w.panel, sel("frame"))
	area := objc.Send[objc.NSRect](screen, sel("visibleFrame"))
	switch w.label {
	case shell.Clipboard:
		mode := a.session.Settings().Clipboard.Window.Position
		switch mode {
		case "followCursor":
			frame.Origin = objc.NSPoint{X: cursor.X + 8, Y: cursor.Y - frame.Size.Height}
		case "remember":
			if r := a.session.Geometry(w.label); r.Valid() {
				frame = objc.NSRect{Origin: objc.NSPoint{X: r.X, Y: r.Y}, Size: objc.NSSize{Width: r.Width, Height: r.Height}}
			}
		default:
			frame.Origin = objc.NSPoint{X: area.Origin.X + (area.Size.Width-frame.Size.Width)/2, Y: area.Origin.Y + (area.Size.Height-frame.Size.Height)/2}
		}
	case shell.ContextMenu, shell.ContextSubmenu:
		frame.Origin = objc.NSPoint{X: cursor.X + 2, Y: cursor.Y - frame.Size.Height}
	case shell.Preview:
		main := objc.Send[objc.NSRect](a.windows[shell.Clipboard].panel, sel("frame"))
		frame.Origin = objc.NSPoint{X: main.Origin.X + main.Size.Width - 14, Y: main.Origin.Y + main.Size.Height - frame.Size.Height}
		if frame.Origin.X+frame.Size.Width > area.Origin.X+area.Size.Width {
			frame.Origin.X = main.Origin.X - frame.Size.Width + 14
		}
	default:
		return
	}
	frame.Size.Width = min(frame.Size.Width, area.Size.Width)
	frame.Size.Height = min(frame.Size.Height, area.Size.Height)
	frame.Origin.X = max(area.Origin.X, min(frame.Origin.X, area.Origin.X+area.Size.Width-frame.Size.Width))
	frame.Origin.Y = max(area.Origin.Y, min(frame.Origin.Y, area.Origin.Y+area.Size.Height-frame.Size.Height))
	msg(w.panel, "setFrame:display:", frame, true)
}
func (a *app) hide(w *window) {
	w.opening.Cancel()
	if w.label == shell.Clipboard {
		a.outside.stop()
		for _, label := range []shell.WindowLabel{shell.ContextSubmenu, shell.ContextMenu, shell.Preview} {
			if child := a.windows[label]; child != nil && objc.Send[bool](child.panel, sel("isVisible")) {
				a.hide(child)
			}
		}
		r := objc.Send[objc.NSRect](w.panel, sel("frame"))
		a.session.Remember(w.label, shell.Rect{X: r.Origin.X, Y: r.Origin.Y, Width: r.Size.Width, Height: r.Size.Height})
	}
	if (w.label == shell.Preference || w.label == shell.Onboarding) && a.recording {
		a.setShortcutRecording(false, nil)
	}
	msg(w.panel, "orderOut:", id(0))
	w.Emit(w.label, "hidden", nil)
	w.hiddenAt = time.Now()
}
func (a *app) releaseIdle() {
	cfg := a.session.Settings().Clipboard.Window
	if !cfg.LightweightMode {
		return
	}
	for label, w := range a.windows {
		if a.session.TransferActive(label) || label == shell.Clipboard || objc.Send[bool](w.panel, sel("isVisible")) {
			w.hiddenAt = time.Time{}
			continue
		}
		if w.hiddenAt.IsZero() {
			w.hiddenAt = time.Now()
			continue
		}
		if time.Since(w.hiddenAt) >= time.Duration(max(5, cfg.IdleDestroySeconds))*time.Second {
			delete(a.windows, label)
			msg(w.panel, "close")
			msg(w.panel, "release")
		}
	}
}

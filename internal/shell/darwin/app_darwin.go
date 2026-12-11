//go:build !cgo

package darwin

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	native "github.com/realli07kkk/vitropaste/internal/platform/darwin"
	"log/slog"
	"net/http"
	"os"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

type id = objc.ID

var sel = objc.Sel
var str = objc.NSString

func msg(o id, selector string, args ...any) id { return o.Send(sel(selector), args...) }
func alloc(class string) id                     { return msg(objc.ClassID(class), "alloc") }

var _ shell.Window = (*window)(nil)

type window struct {
	panel, view, glass id
	label              shell.WindowLabel
}
type app struct {
	delegate id
	windows  map[shell.WindowLabel]*window
	handler  id
	router   http.Handler
	dark     *bool
	session  *desktop.Session
	board    *native.Board
	input    *native.Input
	keys     *native.Hotkeys
	status   id
	target   int32
	last     uint64
}

func Run(start desktop.Startup) error {
	if err := objc.Load(objc.AppKit, objc.WebKit); err != nil {
		return err
	}
	a := &app{windows: make(map[shell.WindowLabel]*window)}
	var err error
	objc.AutoreleasePool(func() {
		app := objc.App()
		msg(app, "setActivationPolicy:", 1)
		if err = a.register(); err != nil {
			return
		}
		a.session, a.router, err = start()
		if err != nil {
			return
		}
		a.board, err = native.General()
		if err != nil {
			return
		}
		a.input, err = native.NewInput()
		if err != nil {
			return
		}
		for _, label := range []shell.WindowLabel{shell.Clipboard, shell.Preview} {
			w, e := a.makeWindow(label)
			if e != nil {
				err = e
				return
			}
			a.windows[label] = w
		}
		if err = a.installSystem(); err != nil {
			return
		}
		defer a.keys.Close()
		if err = a.installDelegate(); err != nil {
			return
		}
		block := objc.NewBlock(func(_ objc.Block, _ id) { a.tick() })
		timer := msg(objc.ClassID("NSTimer"), "scheduledTimerWithTimeInterval:repeats:block:", 0.15, true, block)
		block.Release()
		defer msg(timer, "invalidate")
		if !a.session.Launch.AutoLaunch {
			if !a.session.Settings().Onboarding.Completed {
				a.show(shell.Onboarding)
			} else {
				a.show(shell.Clipboard)
			}
		}
		msg(app, "run")
	})
	return err
}
func (a *app) makeWindow(label shell.WindowLabel) (*window, error) {
	spec, ok := shell.Spec(label)
	if !ok {
		return nil, errors.New("unknown window")
	}
	size := objc.NSSize{Width: float64(spec.Width), Height: float64(spec.Height)}
	path := spec.Path
	frame := objc.NSRect{Size: size}
	w := &window{label: label}
	style := uintptr(1 << 7)
	if spec.Focusable {
		style = 1 | 2 | 4 | 8
	}
	w.panel = msg(alloc("NSPanel"), "initWithContentRect:styleMask:backing:defer:", frame, style, uintptr(2), false)
	if w.panel == 0 {
		return nil, errors.New("NSPanel initialization failed")
	}
	msg(w.panel, "setFloatingPanel:", true)
	msg(w.panel, "setBecomesKeyOnlyIfNeeded:", true)
	msg(w.panel, "setTitle:", str(shell.Name))
	msg(w.panel, "setReleasedWhenClosed:", false)
	msg(w.panel, "setHidesOnDeactivate:", false)
	if !spec.Focusable {
		msg(w.panel, "setLevel:", 3)
	}
	msg(w.panel, "setOpaque:", false)
	msg(w.panel, "setHasShadow:", label == shell.Clipboard)
	msg(w.panel, "setBackgroundColor:", msg(objc.ClassID("NSColor"), "clearColor"))
	host := msg(w.panel, "contentView")
	cfg := msg(alloc("WKWebViewConfiguration"), "init")
	msg(cfg, "setWebsiteDataStore:", msg(objc.ClassID("WKWebsiteDataStore"), "nonPersistentDataStore"))
	msg(cfg, "setURLSchemeHandler:forURLScheme:", a.handler, str("vitropaste"))
	msg(msg(cfg, "userContentController"), "addScriptMessageHandler:name:", a.handler, str("vitropaste"))
	w.view = msg(alloc("WKWebView"), "initWithFrame:configuration:", frame, cfg)
	msg(cfg, "release")
	if w.view == 0 {
		return nil, errors.New("WKWebView initialization failed")
	}
	msg(w.view, "setValue:forKey:", msg(objc.ClassID("NSNumber"), "numberWithBool:", false), str("drawsBackground"))
	msg(w.view, "setAutoresizingMask:", 18)
	msg(host, "addSubview:", w.view)
	w.attachGlass(host, frame)
	msg(w.view, "release")
	msg(w.panel, "center")
	if label == shell.Preview {
		f := objc.Send[objc.NSRect](w.panel, sel("frame"))
		f.Origin.X += 180
		msg(w.panel, "setFrameOrigin:", f.Origin)
	}
	url := msg(objc.ClassID("NSURL"), "URLWithString:", str(shell.MacOrigin+path))
	msg(w.view, "loadRequest:", msg(objc.ClassID("NSURLRequest"), "requestWithURL:", url))
	return w, nil
}
func (w *window) attachGlass(host id, frame objc.NSRect) {
	glass := objc.ClassID("NSGlassEffectView")
	if glass != 0 {
		w.glass = msg(msg(glass, "alloc"), "initWithFrame:", frame)
		msg(w.glass, "setStyle:", 0)
	} else {
		w.glass = msg(alloc("NSVisualEffectView"), "initWithFrame:", frame)
		msg(w.glass, "setBlendingMode:", 0)
		msg(w.glass, "setState:", 1)
	}
	if w.label != shell.Preview {
		radius := float64(shell.PanelRadius)
		if w.label == shell.ContextMenu || w.label == shell.ContextSubmenu {
			radius = 12
		}
		w.radius(radius)
		msg(w.glass, "setAutoresizingMask:", 18)
		clip(host, radius)
		clip(w.view, radius)
	} else {
		msg(w.glass, "setIdentifier:", str("vitropaste.preview.glass"))
		msg(w.glass, "setHidden:", true)
	}
	msg(host, "addSubview:positioned:relativeTo:", w.glass, -1, w.view)
	msg(w.glass, "release")
	if w.label == shell.Clipboard {
		msg(w.panel, "invalidateShadow")
	}
}
func clip(view id, radius float64) {
	msg(view, "setWantsLayer:", true)
	layer := msg(view, "layer")
	msg(layer, "setCornerRadius:", radius)
	msg(layer, "setCornerCurve:", str("continuous"))
	msg(layer, "setMasksToBounds:", true)
}
func (w *window) radius(radius float64) {
	if objc.GetClass("NSGlassEffectView") != 0 {
		msg(w.glass, "setCornerRadius:", radius)
	} else {
		clip(w.glass, radius)
	}
}
func (w *window) SyncPreviewGlass(r shell.Rect, radius float64) {
	if w.label != shell.Preview {
		return
	}
	if !r.Valid() {
		msg(w.glass, "setHidden:", true)
		return
	}
	bounds := objc.Send[objc.NSRect](msg(w.panel, "contentView"), sel("bounds"))
	f := objc.NSRect{Origin: objc.NSPoint{X: r.X, Y: bounds.Size.Height - r.Y - r.Height}, Size: objc.NSSize{Width: r.Width, Height: r.Height}}
	w.radius(radius)
	msg(w.glass, "setFrame:", f)
	msg(w.glass, "setHidden:", false)
}
func (w *window) Emit(label shell.WindowLabel, name string, data json.RawMessage) error {
	if label != w.label {
		return errors.New("unknown window")
	}
	b, err := shell.Event(name, data)
	if err != nil {
		return err
	}
	msg(w.view, "evaluateJavaScript:completionHandler:", str("window.dispatchEvent(new CustomEvent('vitropaste',{detail:"+string(b)+"}))"), id(0))
	return nil
}
func (a *app) command(w *window, m shell.Message) {
	switch m.Action {
	case "drag":
		p, err := a.session.DragPayload(context.Background(), m.ID)
		if err == nil {
			err = native.Drag(w.panel, p)
		}
		if err != nil {
			a.report(w, err)
		}
	case "copy", "paste":
		plain := m.Plain
		cfg := a.session.Settings().Clipboard.Content
		if m.Action == "paste" {
			if err := a.input.CheckPaste(a.target); err != nil {
				a.report(w, err)
				return
			}
			plain = plain || cfg.PastePlain
		} else {
			plain = plain || cfg.CopyPlain
		}
		err := a.session.Write(context.Background(), a.board, m.ID, plain)
		if err == nil {
			if m.Action == "paste" {
				err = a.input.Paste(a.target, a.windows[shell.Clipboard].panel)
			} else if cfg.CopyThenHideWindow {
				msg(a.windows[shell.Clipboard].panel, "orderOut:", id(0))
			}
		}
		if err != nil {
			a.report(w, err)
		} else {
			a.changed()
		}
	case "permission":
		a.input.RequestPermission()
	case "quit":
		a.quit()
	case "theme":
		a.dark = &m.Dark
		for _, target := range a.windows {
			a.applyTheme(target)
		}
	case "ready":
		a.applyTheme(w)
	case "geometry":
		w.SyncPreviewGlass(m.Rect, shell.PreviewRadius)
	case "preview":
		a.show(shell.Preview)
	case "window":
		if _, ok := shell.Spec(m.Window); ok {
			a.show(m.Window)
		}
	case "editBegin":
		if w.label == shell.Clipboard {
			msg(w.panel, "makeKeyWindow")
		}
	case "editEnd":
		if w.label == shell.Clipboard {
			msg(w.panel, "resignKeyWindow")
		}
	case "close":
		if w.label == shell.Clipboard {
			msg(w.panel, "orderOut:", id(0))
		} else {
			msg(w.panel, "orderOut:", id(0))
		}
	}
}
func (a *app) applyTheme(w *window) {
	if a.dark == nil {
		return
	}
	appearance := "NSAppearanceNameAqua"
	if *a.dark {
		appearance = "NSAppearanceNameDarkAqua"
	}
	msg(w.panel, "setAppearance:", msg(objc.ClassID("NSAppearance"), "appearanceNamed:", str(appearance)))
	data, _ := json.Marshal(*a.dark)
	w.Emit(w.label, "appearance", data)
}

func (a *app) quit() {
	app := objc.App()
	msg(app, "stop:", id(0))
	event := msg(objc.ClassID("NSEvent"), "otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:", uintptr(15), objc.NSPoint{}, uintptr(0), float64(0), 0, id(0), int16(0), 0, 0)
	if event != 0 {
		msg(app, "postEvent:atStart:", event, true)
	}
}
func (a *app) show(label shell.WindowLabel) {
	w := a.windows[label]
	if w == nil {
		var err error
		w, err = a.makeWindow(label)
		if err != nil {
			slog.Error("create window", "error", err)
			return
		}
		a.windows[label] = w
	}
	{
		if pid := native.FrontPID(); pid > 0 && pid != int32(os.Getpid()) {
			a.target = pid
		}
		spec, _ := shell.Spec(label)
		if spec.Focusable {
			msg(objc.App(), "activateIgnoringOtherApps:", true)
			msg(w.panel, "makeKeyAndOrderFront:", id(0))
		} else {
			msg(w.panel, "orderFrontRegardless")
		}
		w.Emit(label, "visible", json.RawMessage("true"))
	}
}
func (a *app) toggle() {
	p := a.windows[shell.Clipboard].panel
	if objc.Send[bool](p, sel("isVisible")) {
		msg(p, "orderOut:", id(0))
	} else {
		a.show(shell.Clipboard)
	}
}
func (a *app) changed() {
	w := a.windows[shell.Clipboard]
	w.Emit(shell.Clipboard, "historyChanged", json.RawMessage("null"))
}
func (a *app) report(w *window, err error) {
	slog.Warn("desktop action", "error", err)
	data, _ := json.Marshal(err.Error())
	w.Emit(w.label, "notice", data)
}
func (a *app) tick() {
	a.session.Tick(func(r instance.Request) {
		if r.Backup != "" {
			a.show(shell.Preference)
		} else {
			a.show(shell.Clipboard)
		}
	})
	if seq := a.board.Sequence(); seq != a.last {
		a.last = seq
		result, err := a.session.Capture(context.Background(), a.board)
		if err != nil {
			slog.Warn("clipboard read", "error", err)
		} else if result.ID != "" {
			a.changed()
		}
	}
}

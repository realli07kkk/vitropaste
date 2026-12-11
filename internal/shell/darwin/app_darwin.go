//go:build !cgo

package darwin

import (
	"encoding/json"
	"errors"
	"net/http"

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
	windows map[shell.WindowLabel]*window
	handler id
	router  http.Handler
	dark    *bool
}

func Run(router http.Handler) error {
	if err := objc.Load(objc.AppKit, objc.WebKit); err != nil {
		return err
	}
	a := &app{windows: make(map[shell.WindowLabel]*window), router: router}
	var err error
	objc.AutoreleasePool(func() {
		app := objc.App()
		msg(app, "setActivationPolicy:", 1)
		if err = a.register(); err != nil {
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
		msg(a.windows[shell.Clipboard].panel, "orderFrontRegardless")
		msg(app, "run")
	})
	return err
}
func (a *app) makeWindow(label shell.WindowLabel) (*window, error) {
	size := objc.NSSize{Width: 420, Height: 540}
	path := "/"
	if label == shell.Preview {
		size = objc.NSSize{Width: 360, Height: 310}
		path = "/preview"
	}
	frame := objc.NSRect{Size: size}
	w := &window{label: label}
	w.panel = msg(alloc("NSPanel"), "initWithContentRect:styleMask:backing:defer:", frame, uintptr(1<<7), uintptr(2), false)
	if w.panel == 0 {
		return nil, errors.New("NSPanel initialization failed")
	}
	msg(w.panel, "setFloatingPanel:", true)
	msg(w.panel, "setBecomesKeyOnlyIfNeeded:", true)
	msg(w.panel, "setTitle:", str(shell.Name))
	msg(w.panel, "setReleasedWhenClosed:", false)
	msg(w.panel, "setHidesOnDeactivate:", false)
	msg(w.panel, "setLevel:", 3)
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
	if w.label == shell.Clipboard {
		w.radius(shell.PanelRadius)
		msg(w.glass, "setAutoresizingMask:", 18)
		clip(host, shell.PanelRadius)
		clip(w.view, shell.PanelRadius)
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
		msg(a.windows[shell.Preview].panel, "orderFrontRegardless")
	case "close":
		if w.label == shell.Clipboard {
			msg(objc.App(), "terminate:", id(0))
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

//go:build !cgo

package darwin

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	native "github.com/realli07kkk/vitropaste/internal/platform/darwin"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

type id = objc.ID

var sel = objc.Sel
var str = objc.NSString

func msg(o id, selector string, args ...any) id { return o.Send(sel(selector), args...) }
func alloc(class string) id                     { return msg(objc.ClassID(class), "alloc") }

var _ shell.Window = (*window)(nil)

type window struct {
	opening            shell.Opening
	ready              bool
	hiddenAt           time.Time
	panel, view, glass id
	label              shell.WindowLabel
	liquid, forcedMain bool
	look               glassLook
}
type app struct {
	shortcuts       desktop.ShortcutBindings
	outside         outsideClicks
	pasteGranted    *bool
	lastIdleCheck   time.Time
	recording       bool
	delegate        id
	windows         map[shell.WindowLabel]*window
	handler         id
	router          http.Handler
	appearance      settings.Appearance
	session         *desktop.Session
	board           *native.Board
	input           *native.Input
	keys            *native.Hotkeys
	status          id
	target          int32
	preparingMarkup bool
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
		a.session.StartClipboard(a.board)
		a.input, err = native.NewInput()
		if err != nil {
			return
		}
		a.recordPermission(a.input.Permitted())
		_, err = objc.RegisterClass("VitroPasteKeyPanel", objc.GetClass("NSPanel"), []objc.MethodDef{
			{Cmd: sel("canBecomeKeyWindow"), Fn: func(_ id, _ objc.SEL) bool { return true }},
		})
		if err != nil {
			return
		}
		a.appearance = a.session.Settings().Appearance
		clipboard, e := a.makeWindow(shell.Clipboard)
		if e != nil {
			err = e
			return
		}
		a.windows[shell.Clipboard] = clipboard
		if err = a.installSystem(); err != nil {
			return
		}
		defer a.keys.Close()
		defer a.outside.close()
		if err = a.installDelegate(); err != nil {
			return
		}
		block := objc.NewBlock(func(_ objc.Block, _ id) { a.tick() })
		timer := msg(objc.ClassID("NSTimer"), "scheduledTimerWithTimeInterval:repeats:block:", 0.15, true, block)
		block.Release()
		defer msg(timer, "invalidate")
		if !a.session.Launch.AutoLaunch {
			if a.session.PendingBackup() != "" {
				a.show(shell.Preference)
			} else if !a.session.Settings().Onboarding.Completed {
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
		style = 1 | 2 | 4 | 8 | (1 << 15)
	}
	panelType := "NSPanel"
	if label == shell.Clipboard || label == shell.ContextMenu {
		panelType = "VitroPasteKeyPanel"
	}
	if label == shell.Clipboard {
		style |= 8
	}
	w.panel = msg(alloc(panelType), "initWithContentRect:styleMask:backing:defer:", frame, style, uintptr(2), false)
	if w.panel == 0 {
		return nil, errors.New("NSPanel initialization failed")
	}
	if spec.Focusable {
		msg(w.panel, "setTitlebarAppearsTransparent:", true)
		msg(w.panel, "setTitleVisibility:", uintptr(1))
	}
	msg(w.panel, "setFloatingPanel:", !spec.Focusable)
	msg(w.panel, "setBecomesKeyOnlyIfNeeded:", true)
	msg(w.panel, "setTitle:", str(shell.Name))
	msg(w.panel, "setReleasedWhenClosed:", false)
	msg(w.panel, "setHidesOnDeactivate:", false)
	if !spec.Focusable {
		msg(w.panel, "setLevel:", 3)
	}
	msg(w.panel, "setOpaque:", false)
	msg(w.panel, "setHasShadow:", true)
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
	w.attachGlass(host, frame, a.appearance)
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
func (w *window) attachGlass(host id, frame objc.NSRect, appearance settings.Appearance) {
	glass := objc.ClassID("NSGlassEffectView")
	if glass != 0 {
		w.glass = msg(msg(glass, "alloc"), "initWithFrame:", frame)
	}
	w.liquid = w.glass != 0
	if w.liquid {
		w.setGlass(glassFor(appearance, appearance.Theme == "dark"))
	} else {
		w.glass = msg(alloc("NSVisualEffectView"), "initWithFrame:", frame)
		msg(w.glass, "setMaterial:", uintptr(13))
		msg(w.glass, "setBlendingMode:", 0)
		msg(w.glass, "setState:", 1)
	}
	if !w.label.FitsContent() {
		radius := float64(shell.PanelRadius)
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
	if w.liquid {
		msg(w.glass, "setCornerRadius:", radius)
	} else {
		clip(w.glass, radius)
	}
}
func (w *window) SyncPreviewGlass(r shell.Rect, radius float64) {
	if !w.label.FitsContent() {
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
	msg(w.panel, "invalidateShadow")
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
	if w.label.IsMenu() && m.Action != "ready" && m.Action != "glassTint" && !w.opening.AcceptMenu(m, a.session.Selected()) {
		return
	}
	if m.Action == "frameReady" || (m.OpenID != 0 && m.OpenID != w.opening.OpenID) {
		return
	}
	if m.ID != "" && (m.Action == "preview" || m.Action == "window") {
		a.session.SelectIn(m.ID, m.Mode)
	}
	switch m.Action {
	case "saveImage":
		if path := native.Choose("saveImage"); path != "" {
			if err := a.session.SaveImage(context.Background(), m.ID, path); err != nil {
				a.report(w, err)
			}
		}
	case "openLink", "sendEmail", "reveal":
		target, err := a.session.ExternalTarget(context.Background(), m.ID, m.Action)
		if err == nil && !native.OpenTarget(target, m.Action == "reveal") {
			err = errors.New("无法打开目标")
		}
		if err != nil {
			a.report(w, err)
		}
	case "drag":
		p, err := a.session.DragPayload(context.Background(), m.ID)
		if err == nil {
			err = native.Drag(w.panel, p)
		}
		if err != nil {
			a.report(w, err)
		}
	case "copy", "paste":
		if m.IsMarkup() {
			a.startMarkup(w, m)
			return
		}
		plain := m.Plain
		cfg := a.session.Settings().Clipboard.Content
		target := a.target
		if m.Action == "paste" {
			if err := a.input.CheckPaste(target); err != nil {
				a.report(w, err)
				return
			}
			plain = plain || cfg.PastePlain || (a.session.IsFile(context.Background(), m.ID) && cfg.PasteFilesAsPath)
		} else {
			plain = plain || cfg.CopyPlain
		}
		m.Plain = plain
		next, err := a.session.WriteAction(context.Background(), a.board, m)
		if err != nil {
			a.report(w, err)
		} else {
			a.finishWrite(m.Action, target, next, cfg.CopyThenHideWindow)
			m.NotifyReuse(a.windows[shell.Clipboard], cfg.CopyThenHideWindow)
		}
	case "installUpdate":
		if w.label == shell.Update {
			path, err := a.session.VerifiedInstaller()
			if err == nil && !native.OpenTarget(path, false) {
				err = errors.New("无法打开更新包")
			}
			if err != nil {
				a.report(w, err)
			}
		}
	case "choose":
		if path := native.Choose(m.Mode); path != "" {
			data, _ := json.Marshal(map[string]string{"field": m.Field, "path": path})
			w.Emit(w.label, "chosen", data)
		}
	case "permission":
		result := a.input.GuidePastePermission()
		a.recordPermission(result.Granted)
		a.emitPermission(w, "permissionResult", result)
	case "quit":
		a.quit()
	case "glassTint":
		// 跟随系统时由 WebKit 回报实际明暗，样式与强度始终来自已保存设置。
		if w.liquid && a.appearance.Theme == "auto" && w.look.dark != m.Dark {
			w.setGlass(glassFor(a.appearance, m.Dark))
		}
	case "previewGlassTint":
		w.previewGlassTint(m.Mode, m.Value)
	case "theme":
		a.appearance.Theme = "light"
		if m.Dark {
			a.appearance.Theme = "dark"
		}
		for _, target := range a.windows {
			a.applyTheme(target)
		}
	case "ready":
		w.ready = true
		if objc.Send[bool](w.panel, sel("isVisible")) {
			w.Emit(w.label, "visible", w.opening.Payload())
		} else {
			w.Emit(w.label, "hidden", nil)
		}
		a.shortcuts.Notify(w, w.label)
		a.permissionStatus(w)
		if w.label == shell.Update {
			v, _ := json.Marshal(a.session.UpdateStatus())
			w.Emit(w.label, "release", v)
		}
		a.appearance = a.session.Settings().Appearance
		a.applyTheme(w)
	case "geometry":
		w.SyncPreviewGlass(m.Rect, shell.PreviewRadius)
	case "selectPreview":
		a.session.Select(m.ID)
	case "preview":
		if w.label == shell.ContextMenu {
			a.hide(w)
		}
		data, _ := json.Marshal(m.ID)
		a.windows[shell.Clipboard].Emit(shell.Clipboard, "openPreview", data)
	case "window":
		if _, ok := shell.Spec(m.Window); ok {
			a.show(m.Window)
		}
	case "editBegin":
		if w.label == shell.Clipboard || w.label == shell.ContextMenu {
			msg(w.panel, "makeKeyWindow")
		}
	case "editEnd":
		// 离开搜索框后仍需跟踪列表悬停，隐藏面板时由 AppKit 交还键盘焦点。
		return
	case "saveShortcut":
		a.recording = false
		a.shortcuts.Save(a.session, w.label, m, a.bindKey)
		a.shortcuts.Notify(w, w.label)
	case "shortcutRecord":
		a.setShortcutRecording(m.Flag, w)
	case "close":
		a.hide(w)
	case "dragPanel":
		if ev := msg(objc.App(), "currentEvent"); ev != 0 {
			msg(w.panel, "performWindowDragWithEvent:", ev)
		}
	default:
		a.session.Dispatch(w, w.label, m, func(r desktop.Outcome, err error) {
			if desktop.VisionReply(w, w.label, m, err) {
				return
			}
			if err != nil {
				if m.Action == "settings" && w.label == shell.Preference {
					// 保存失败时撤回原生预览，并把表单复原到已保存的值。
					a.applyTheme(w)
					data, _ := json.Marshal(a.session.Settings())
					w.Emit(w.label, "preferencesChanged", data)
				}
				a.report(w, err)
				return
			}
			if m.Action == "pause" {
				a.syncPause()
			}
			if r.Plugins {
				a.syncHotkeys(w)
				a.syncPluginMenu()
				w.Emit(w.label, "pluginsChanged", json.RawMessage("null"))
			}
			if r.Settings {
				a.refreshPreferences(w)
			}
			if r.Changed {
				switch m.Action {
				case "createGroup", "updateGroup", "deleteGroup", "import", "move", "resetLocation":
					if clipboard := a.windows[shell.Clipboard]; clipboard != nil {
						clipboard.Emit(shell.Clipboard, "groupsChanged", nil)
					}
				}
				a.changed()
				w.Emit(w.label, "changed", json.RawMessage("null"))
			}
			if r.Choice != "" {
				v, _ := json.Marshal(map[string]string{"field": "legacyPath", "path": r.Choice})
				w.Emit(w.label, "chosen", v)
			}
			if r.Notice != "" {
				notice, _ := json.Marshal(r.Notice)
				w.Emit(w.label, "notice", notice)
			}
			if r.Close {
				a.hide(w)
			}
			if r.Show != "" {
				a.show(r.Show)
			}
		})
	}
}
func (a *app) applyTheme(w *window) {
	var appearance id
	var theme *bool
	dark := w.look.dark
	if a.appearance.Theme != "auto" {
		dark = a.appearance.Theme == "dark"
		theme = &dark
		name := "NSAppearanceNameAqua"
		if dark {
			name = "NSAppearanceNameDarkAqua"
		}
		appearance = msg(objc.ClassID("NSAppearance"), "appearanceNamed:", str(name))
	}
	msg(w.panel, "setAppearance:", appearance)
	// 隐藏窗口的脚本可能暂停，先同步原生层，避免下次打开时闪回旧样式。
	if w.liquid {
		w.setGlass(glassFor(a.appearance, dark))
	}
	data, _ := json.Marshal(theme)
	w.Emit(w.label, "appearance", data)
	// 旧系统返回空样式，页面保留 HUD 配色。
	style, _ := json.Marshal(w.look.style)
	w.Emit(w.label, "glassStyle", style)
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
	a.session.CancelCaption()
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
		if label == shell.ContextMenu {
			if child := a.windows[shell.ContextSubmenu]; child != nil {
				a.hide(child)
			}
		}
		w.opening.Begin(label, a.session.Selected())
		a.position(w)
		w.hiddenAt = time.Time{}
		spec, _ := shell.Spec(label)
		if spec.Focusable {
			// 置顶的剪贴板面板会遮住已获得焦点的普通窗口。
			a.dismissClipboard()
			msg(objc.App(), "activateIgnoringOtherApps:", true)
			msg(w.panel, "makeKeyAndOrderFront:", id(0))
		} else {
			msg(w.panel, "orderFrontRegardless")
		}
		if label == shell.Clipboard {
			// WebKit 仅在 key window 内跟踪鼠标移动；面板沿用 nonactivating 样式。
			msg(w.panel, "makeKeyWindow")
			if err := a.watchOutside(); err != nil {
				slog.Warn("outside click", "error", err)
			}
		}
		a.permissionStatus(w)
		if w.ready {
			w.Emit(label, "visible", w.opening.Payload())
		}
		if path := a.session.PendingBackup(); w.label == shell.Preference && path != "" {
			data, _ := json.Marshal(map[string]string{"field": "importPath", "path": path})
			w.Emit(label, "chosen", data)
		}
	}
}
func (a *app) toggle() {
	p := a.windows[shell.Clipboard].panel
	if objc.Send[bool](p, sel("isVisible")) {
		a.hide(a.windows[shell.Clipboard])
	} else {
		a.show(shell.Clipboard)
	}
}
func (a *app) changed() {
	w := a.windows[shell.Clipboard]
	w.Emit(shell.Clipboard, "historyChanged", json.RawMessage("null"))
}
func (a *app) report(w *window, err error) {
	if errors.Is(err, native.ErrPastePermission) {
		a.recordPermission(false)
		slog.Warn("targeted paste denied", "postEvent", false, "pid", os.Getpid(), "version", desktop.Version)
		a.emitPermission(w, "pasteDenied", native.PermissionResult{})
		return
	}
	slog.Warn("desktop action", "error", err)
	data, _ := json.Marshal(err.Error())
	w.Emit(w.label, "notice", data)
}
func (a *app) tick() {
	a.pollPlugin()
	for _, event := range a.session.PollVision() {
		if w := a.windows[event.Label]; w != nil {
			data, _ := json.Marshal(event)
			w.Emit(w.label, "visionChanged", data)
		}
	}
	if a.session.SearchUpdated() {
		a.changed()
	}
	if time.Since(a.lastIdleCheck) > time.Second {
		a.releaseIdle()
		a.refreshPermission()
		if a.recording && !a.shortcutWindowVisible() {
			a.setShortcutRecording(false, nil)
		}
		a.lastIdleCheck = time.Now()
	}
	a.session.Tick(func(r instance.Request) {
		if r.Backup != "" {
			a.show(shell.Preference)
		} else {
			a.show(shell.Clipboard)
		}
	})
	if u := a.session.PollUpdate(); u != nil {
		if u.Present {
			a.show(shell.Update)
		}
		w := a.windows[shell.Update]
		if w != nil {
			data, _ := json.Marshal(u)
			w.Emit(w.label, "release", data)
		}
	}
	if changed, _, err := a.session.PollClipboard(a.board, time.Now()); err != nil {
		slog.Warn("clipboard read", "error", err)
	} else if changed {
		a.changed()
	}
}

func (a *app) shortcutWindowVisible() bool {
	for _, label := range []shell.WindowLabel{shell.Preference, shell.Onboarding} {
		if w := a.windows[label]; w != nil && objc.Send[bool](w.panel, sel("isVisible")) {
			return true
		}
	}
	return false
}
func (a *app) syncHotkeys(notify *window) {
	a.shortcuts.Sync(a.session, a.bindKey)
	if notify != nil {
		a.shortcuts.Notify(notify, notify.label)
	}
}
func (a *app) setShortcutRecording(active bool, notify *window) {
	if active == a.recording {
		return
	}
	a.recording = active
	if active {
		a.shortcuts.Pause(a.bindKey)
		return
	}
	a.syncHotkeys(notify)
}
func (a *app) refreshPreferences(notify *window) {
	cfg := a.session.Settings()
	a.recording = false
	a.syncHotkeys(notify)
	a.appearance = cfg.Appearance
	data, _ := json.Marshal(cfg)
	for _, w := range a.windows {
		a.applyTheme(w)
		w.Emit(w.label, "preferencesChanged", data)
	}
	a.localizeMenu()
	msg(a.status, "setVisible:", cfg.General.TrayIcon)
	policy := 1
	if cfg.General.DockIcon {
		policy = 0
	}
	msg(objc.App(), "setActivationPolicy:", policy)
	if err := native.SetAutoStart(cfg.General.AutoStart); err != nil {
		a.report(a.windows[shell.Clipboard], err)
	}
}

func (a *app) recordPermission(granted bool) bool {
	if a.pasteGranted != nil && *a.pasteGranted == granted {
		return false
	}
	a.pasteGranted = &granted
	exe, _ := os.Executable()
	slog.Info("paste authorization", "postEvent", granted, "pid", os.Getpid(), "version", desktop.Version, "executable", exe)
	return true
}

func (a *app) emitPermission(w *window, event string, result native.PermissionResult) {
	lang := i18n.Language(a.session.Settings().Appearance.Language)
	data, _ := json.Marshal(struct {
		native.PermissionResult
		Pane       string `json:"pane"`
		BundlePath string `json:"bundlePath"`
	}{result, native.PastePrivacyPaneName(lang), objc.GoString(msg(msg(objc.ClassID("NSBundle"), "mainBundle"), "bundlePath"))})
	w.Emit(w.label, event, data)
}

func (a *app) permissionStatus(w *window) {
	if w.label == shell.Onboarding || w.label == shell.Preference {
		a.emitPermission(w, "pastePermission", native.PermissionResult{Granted: a.input.Permitted()})
	}
}

// 系统只读预检不弹窗。用户返回正在使用的权限页后，变化会同步到两个入口。
func (a *app) refreshPermission() {
	for _, label := range []shell.WindowLabel{shell.Preference, shell.Onboarding} {
		w := a.windows[label]
		if w == nil || !objc.Send[bool](w.panel, sel("isVisible")) {
			continue
		}
		granted := a.input.Permitted()
		if a.recordPermission(granted) {
			for _, l := range []shell.WindowLabel{shell.Preference, shell.Onboarding} {
				if target := a.windows[l]; target != nil {
					a.emitPermission(target, "pastePermission", native.PermissionResult{Granted: granted})
				}
			}
		}
		return
	}
}

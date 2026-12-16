//go:build !cgo

package windows

import (
	"encoding/json"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"github.com/realli07kkk/vitropaste/internal/plugins"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
	"log/slog"
	"strconv"
	"time"
	"unsafe"
)

// 与 NSIS 卸载器约定，走正常消息循环退出并关闭数据库。
const uninstallMessage = win32.WM_APP + 20
const trayMessage = win32.WM_APP + 17

func (a *app) byLabel(label shell.WindowLabel) *window {
	for _, w := range a.windows {
		if w.label == label {
			return w
		}
	}
	return nil
}
func (a *app) installSystem() error {
	a.initHooks()
	a.startClipboardWorker()
	h := a.clipboard.hwnd
	cfg := a.session.Settings()
	a.configureAppearance(cfg.Appearance)
	a.clipboard.appearance()
	if ok, err := win32.AddClipboardFormatListener(h); ok == 0 {
		return err
	}
	win32.SetTimer(h, 1, 500, 0)
	win32.PostMessage(h, win32.WM_CLIPBOARDUPDATE, 0, 0)
	a.syncHotkeys(nil)
	module, _ := win32.GetModuleHandle(nil)
	icon, _ := win32.LoadIcon(module, win32.MAKEINTRESOURCE(1))
	if icon == 0 {
		icon, _ = win32.LoadIcon(0, win32.IDI_APPLICATION)
	}
	a.tray = win32.NOTIFYICONDATAW{HWnd: h, UID: 1, UFlags: win32.NIF_ICON | win32.NIF_TIP | win32.NIF_MESSAGE, UCallbackMessage: trayMessage, HIcon: icon}
	a.tray.CbSize = uint32(unsafe.Sizeof(a.tray))
	tip, _ := windows.UTF16FromString(shell.Name)
	copy(a.tray.SzTip[:], tip)
	a.taskbar(cfg.General.DockIcon)
	if cfg.General.TrayIcon {
		win32.Shell_NotifyIconW(win32.NIM_ADD, &a.tray)
	}
	a.scheduleSystemSync(cfg.General.AutoStart, cfg.General.RunAsAdmin, false)
	return nil
}
func (a *app) removeSystem() {
	a.stopWrite()
	a.writeWG.Wait()
	a.cancelPaste()
	a.stopClipboardWorker()
	a.shortcuts.Pause(a.bindKey)
	a.hooks.close()
	h := a.clipboard.hwnd
	win32.RemoveClipboardFormatListener(h)
	win32.KillTimer(h, 1)
	win32.KillTimer(h, captionTimer)
	win32.KillTimer(h, pasteTimer)
	for i := int32(1); i <= 3; i++ {
		win32.UnregisterHotKey(h, i)
	}
	win32.Shell_NotifyIconW(win32.NIM_DELETE, &a.tray)
}
func (a *app) show(w *window) {
	a.stopWrite()
	a.cancelPaste()
	if a.session != nil {
		a.session.CancelCaption()
	}
	if w == nil {
		return
	}
	if (w == a.clipboard && !w.requested) || !native.ValidTarget(a.target) {
		if h := native.Target(); h != 0 {
			a.setTarget(h)
		}
	}
	spec, _ := shell.Spec(w.label)
	if spec.Focusable {
		a.hideClipboard(false)
	}
	if w.label == shell.ContextMenu {
		if child := a.byLabel(shell.ContextSubmenu); child != nil {
			child.hideAnimated(false)
		}
	}
	if w == a.clipboard {
		a.interactiveID.Store(0)
	}
	w.stopTransition()
	w.interrupting = w.hiding
	w.hiding = false
	w.wantEdit = false
	w.requested = true
	w.awaitingReady = true
	w.hiddenAt = time.Time{}
	w.opening.Begin(w.label, a.session.Selected())
	if traceMotion {
		w.traceStart, w.traceID = time.Now(), w.opening.OpenID
		w.trace("requested")
	}
	if w.label.IsMenu() {
		// 重用菜单 HWND 时，收到本轮有效几何前不能展示旧按钮或命中旧区域。
		w.rect = shell.Rect{}
		if win32.IsWindowVisible(w.hwnd) != 0 {
			win32.ShowWindow(w.hwnd, win32.SW_HIDE)
			w.interrupting = false
		}
	}
	if w.view == nil {
		if a.e3 != nil {
			w.initialize(a.env, a.e3)
		}
		return
	}
	w.prepareShow()
}

func (w *window) prepareShow() {
	if !w.requested || w.view == nil {
		return
	}
	if !w.interrupting {
		w.app.position(w)
	}
	w.app.animEnabled = systemAnimationsEnabled()
	if hr := w.controller.SetIsVisible(1); hr < 0 {
		slog.Warn("resume WebView", "window", w.label, "error", hr)
		w.hideAnimated(false)
		return
	}
	w.app.updateHitSnapshot()
	if w.ready {
		w.sendVisible()
	}
	// 不依赖隐藏 WebView 的 rAF 是否运行。菜单无有效几何时取消本轮，避免透明窗口挡住点击。
	delay := 200 * time.Millisecond
	if w.label.FitsContent() {
		delay = time.Second
	}
	w.afterTransition(delay, func() {
		if !w.awaitingReady || !w.requested {
			return
		}
		if !w.rect.Valid() {
			w.hideAnimated(false)
			return
		}
		w.trace("frame_timeout")
		w.present()
	})
}

func (w *window) sendVisible() {
	w.Emit(w.label, "visible", w.opening.Payload())
	if path := w.app.session.PendingBackup(); w.label == shell.Preference && path != "" {
		v, _ := json.Marshal(map[string]string{"field": "importPath", "path": path})
		w.Emit(w.label, "chosen", v)
	}
}

func (w *window) present() {
	if !w.awaitingReady || !w.requested || !w.rect.Valid() {
		return
	}
	w.stopTransition()
	w.awaitingReady = false
	w.restoreInput()
	a := w.app
	wasHidden := win32.IsWindowVisible(w.hwnd) == 0
	if wasHidden && a.animEnabled && !isRemoteSession() {
		w.scene.setRestState(0)
	}
	spec, _ := shell.Spec(w.label)
	if !spec.Focusable {
		ex, _ := win32.GetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE)
		if ex&uintptr(win32.WS_EX_NOACTIVATE) == 0 {
			win32.SetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE, ex|uintptr(win32.WS_EX_NOACTIVATE))
		}
		win32.SetWindowPos(w.hwnd, win32.HWND_TOPMOST, 0, 0, 0, 0, win32.SWP_NOSIZE|win32.SWP_NOMOVE|win32.SWP_NOACTIVATE|win32.SWP_SHOWWINDOW)
	} else {
		win32.ShowWindow(w.hwnd, win32.SW_SHOW)
		win32.SetForegroundWindow(w.hwnd)
	}
	w.syncShadowVisible(true, true)
	a.updateHitSnapshot()
	if w == a.clipboard {
		a.interactiveID.Store(w.opening.OpenID)
		a.hooks.set(true, false)
	}
	w.trace("interactive")
	if wasHidden || w.interrupting {
		w.revealNow(w.interrupting)
	} else {
		w.scene.setRestState(1)
	}
	w.interrupting = false
	if w.wantEdit {
		w.edit(true)
	}
}

func (w *window) closeWindow() {
	a := w.app
	if w == a.clipboard {
		a.hideClipboard(false)
		return
	}
	if (w.label == shell.Preference || w.label == shell.Onboarding) && a.recording {
		a.setShortcutRecording(false, nil)
	}
	w.hideAnimated(false)
}

func (a *app) hideClipboard(fast bool) {
	a.stopWrite()
	for _, label := range []shell.WindowLabel{shell.ContextSubmenu, shell.ContextMenu, shell.Preview, shell.Clipboard} {
		if w := a.byLabel(label); w != nil {
			w.hideAnimated(fast)
		}
	}
}
func (a *app) toggle() {
	if a.clipboard.requested {
		a.hideClipboard(false)
	} else {
		a.show(a.clipboard)
	}
}
func (a *app) report(w *window, err error) {
	slog.Warn("desktop action", "error", err)
	b, _ := json.Marshal(err.Error())
	w.Emit(w.label, "notice", b)
}
func (a *app) changed() {
	if a.clipboard.view != nil {
		a.clipboard.Emit(shell.Clipboard, "historyChanged", json.RawMessage("null"))
	}
}
func (a *app) trayEvent(m uint32) {
	switch m {
	case win32.WM_LBUTTONUP:
		a.toggle()
	case win32.WM_RBUTTONUP, win32.WM_CONTEXTMENU:
		menu, _ := win32.CreatePopupMenu()
		if menu == 0 {
			return
		}
		defer win32.DestroyMenu(menu)
		lang := i18n.Language(a.session.Settings().Appearance.Language)
		pause := lang.Text("暂停记录", "Pause recording")
		if a.session.Paused() {
			pause = lang.Text("恢复记录", "Resume recording")
		}
		for i, v := range []string{lang.Text("剪贴板", "Clipboard"), lang.Text("偏好设置", "Preferences"), pause, lang.Text("退出 VitroPaste", "Quit VitroPaste")} {
			win32.AppendMenuW(menu, win32.MF_STRING, uintptr(i+1), win32.StrToPwstr(v))
		}
		for i, act := range a.shortcuts.Actions {
			win32.AppendMenuW(menu, win32.MF_STRING, uintptr(plugins.FirstActionID+i), win32.StrToPwstr(act.Title))
		}
		var pt win32.POINT
		win32.GetCursorPos(&pt)
		if h := native.Target(); h != 0 {
			a.setTarget(h)
		}
		win32.SetForegroundWindow(a.clipboard.hwnd)
		id, _ := win32.TrackPopupMenu(menu, win32.TPM_RETURNCMD|win32.TPM_RIGHTBUTTON, pt.X, pt.Y, 0, a.clipboard.hwnd, nil)
		switch id {
		case 1:
			a.show(a.clipboard)
		case 2:
			a.show(a.ensureWindow(shell.Preference))
		case 3:
			a.session.Pause(!a.session.Paused())
			a.syncPause()
		case 4:
			win32.PostQuitMessage(0)
		default:
			a.runPlugin(int(id))
		}
	}
}

func (w *window) edit(on bool) {
	if !w.requested || w.hiding {
		return
	}
	w.wantEdit = on
	if w.awaitingReady {
		return
	}
	w.app.hooks.set(win32.IsWindowVisible(w.hwnd) != 0, on)
	ex, _ := win32.GetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE)
	if on {
		if ex&uintptr(win32.WS_EX_NOACTIVATE) == 0 {
			return
		}
		if h := native.Target(); h != 0 {
			w.app.setTarget(h)
		}
		win32.SetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE, ex&^uintptr(win32.WS_EX_NOACTIVATE))
		win32.SetForegroundWindow(w.hwnd)
		win32.SetFocus(w.hwnd)
		w.controller.MoveFocus(0)
	} else {
		win32.SetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE, ex|uintptr(win32.WS_EX_NOACTIVATE))
		if win32.GetForegroundWindow() == w.hwnd && w.app.target != 0 {
			win32.SetForegroundWindow(w.app.target)
		}
	}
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
func (a *app) configureAppearance(appearance settings.Appearance) {
	a.appearance = appearance
	if appearance.Theme == "auto" {
		a.dark = systemDark()
	} else {
		d := appearance.Theme == "dark"
		a.dark = &d
	}
}

func (a *app) refreshPreferences(notify *window) {
	cfg := a.session.Settings()
	a.configureAppearance(cfg.Appearance)
	data, _ := json.Marshal(cfg)
	for _, w := range a.windows {
		// 轻量模式可能只回收了 WebView，保留的原生窗口仍需同步材质。
		w.appearance()
		if w.view != nil && w.ready {
			w.Emit(w.label, "preferencesChanged", data)
		}
	}
	a.recording = false
	a.syncHotkeys(notify)
	a.taskbar(cfg.General.DockIcon)
	if cfg.General.TrayIcon {
		win32.Shell_NotifyIconW(win32.NIM_ADD, &a.tray)
	} else {
		win32.Shell_NotifyIconW(win32.NIM_DELETE, &a.tray)
	}
	a.scheduleSystemSync(cfg.General.AutoStart, cfg.General.RunAsAdmin, true)
}

func (a *app) scheduleSystemSync(autoStart, runAsAdmin, reportErrors bool) {
	a.sysMu.Lock()
	autoChanged := a.lastAutoStart == nil || *a.lastAutoStart != autoStart
	adminChanged := a.lastRunAsAdmin == nil || *a.lastRunAsAdmin != runAsAdmin
	if !autoChanged && !adminChanged {
		a.sysMu.Unlock()
		return
	}
	if autoChanged {
		v := autoStart
		a.lastAutoStart = &v
		a.sysWantAuto = &v
	}
	if adminChanged {
		v := runAsAdmin
		a.lastRunAsAdmin = &v
		a.sysWantAdmin = &v
	}
	a.sysReport = a.sysReport || reportErrors
	if a.sysSyncBusy {
		a.sysMu.Unlock()
		return
	}
	a.sysSyncBusy = true
	a.sysMu.Unlock()

	go func() {
		for {
			a.sysMu.Lock()
			wantAuto := a.sysWantAuto
			wantAdmin := a.sysWantAdmin
			report := a.sysReport
			a.sysWantAuto = nil
			a.sysWantAdmin = nil
			a.sysReport = false
			if wantAuto == nil && wantAdmin == nil {
				a.sysSyncBusy = false
				a.sysMu.Unlock()
				return
			}
			a.sysMu.Unlock()

			if wantAuto != nil {
				if err := native.SetAutoStart(*wantAuto); err != nil {
					if report {
						a.postUI(func() { a.report(a.clipboard, err) })
					} else {
						slog.Warn("autostart sync", "error", err)
					}
				}
			}
			if wantAdmin != nil {
				if err := native.SyncAdminTask(*wantAdmin); err != nil {
					if report {
						a.postUI(func() { a.report(a.clipboard, err) })
					} else {
						slog.Warn("admin task sync", "error", err)
					}
				}
			}
		}
	}()
}

func (a *app) taskbar(visible bool) {
	h := a.clipboard.hwnd
	ex, _ := win32.GetWindowLongPtrW(h, win32.GWL_EXSTYLE)
	next := ex&^uintptr(win32.WS_EX_APPWINDOW) | uintptr(win32.WS_EX_TOOLWINDOW)
	if visible {
		next = ex&^uintptr(win32.WS_EX_TOOLWINDOW) | uintptr(win32.WS_EX_APPWINDOW)
	}
	if next != ex {
		win32.SetWindowLongPtrW(h, win32.GWL_EXSTYLE, next)
		win32.SetWindowPos(h, 0, 0, 0, 0, 0, win32.SWP_NOMOVE|win32.SWP_NOSIZE|win32.SWP_NOZORDER|win32.SWP_NOACTIVATE|win32.SWP_FRAMECHANGED)
	}
}

func (a *app) syncPause() {
	if w := a.clipboard; w != nil {
		w.Emit(w.label, "paused", []byte(strconv.FormatBool(a.session.Paused())))
	}
}

func (a *app) bindKey(id int, value string) error {
	if id == 3 {
		return a.bindWinV(value != "")
	}
	return native.Bind(a.clipboard.hwnd, int32(id), value)
}
func (a *app) runPlugin(id int) {
	if key := a.shortcuts.Key(id); key != "" {
		if err := a.session.Plugins.Start(key); err != nil {
			a.report(a.clipboard, err)
		}
	}
}
func (a *app) pollPlugin() {
	notice, changed := a.session.PollPlugin(a.board)
	if notice == "" {
		return
	}
	data, _ := json.Marshal(notice)
	for _, w := range []*window{a.clipboard, a.byLabel(shell.Preference)} {
		if w != nil {
			w.Emit(w.label, "notice", data)
		}
	}
	if changed {
		a.changed()
	}
}

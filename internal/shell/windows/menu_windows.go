//go:build !cgo

package windows

import (
	"encoding/json"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"github.com/realli07kkk/vitropaste/internal/plugins"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
	"log/slog"
	"strconv"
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
	h := a.clipboard.hwnd
	cfg := a.session.Settings()
	if cfg.Appearance.Theme != "auto" {
		d := cfg.Appearance.Theme == "dark"
		a.dark = &d
	}
	a.last = a.board.Sequence()
	if ok, err := win32.AddClipboardFormatListener(h); ok == 0 {
		return err
	}
	win32.SetTimer(h, 1, 500, 0)
	bindings := map[int32]string{1: cfg.Shortcuts.OpenClipboard, 2: cfg.Shortcuts.OpenPreference}
	if err := a.bindWinV(cfg.Shortcuts.WinV); err != nil {
		slog.Warn("Win+V", "error", err)
	}
	for id, v := range bindings {
		if err := native.Bind(h, id, v); err != nil {
			slog.Warn("shortcut unavailable", "binding", v, "error", err)
		}
	}
	a.syncPluginKeys(nil)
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
	if err := native.SyncAdminTask(cfg.General.RunAsAdmin); err != nil {
		slog.Warn("admin task sync", "error", err)
	}
	if err := native.SetAutoStart(cfg.General.AutoStart); err != nil {
		slog.Warn("autostart sync", "error", err)
	}
	return nil
}
func (a *app) removeSystem() {
	a.pluginBindings.Reset(nil, a.bindPluginKey)
	a.hooks.close()
	a.bindWinV(false)
	h := a.clipboard.hwnd
	win32.RemoveClipboardFormatListener(h)
	win32.KillTimer(h, 1)
	for i := int32(1); i <= 3; i++ {
		win32.UnregisterHotKey(h, i)
	}
	win32.Shell_NotifyIconW(win32.NIM_DELETE, &a.tray)
}
func (a *app) show(w *window) {
	if w == nil {
		return
	}
	if w.label == shell.Clipboard && win32.IsWindowVisible(w.hwnd) == 0 {
		if h := native.Target(); h != 0 {
			a.target = h
		}
	} else if !native.ValidTarget(a.target) {
		if h := native.Target(); h != 0 {
			a.target = h
		}
	}
	w.requested = true
	if w.view == nil {
		if a.e3 != nil {
			w.initialize(a.env, a.e3)
		}
		return
	}
	a.position(w)
	spec, _ := shell.Spec(w.label)
	if !spec.Focusable {
		if w == a.clipboard {
			a.hooks.set(true, false)
		}
		ex, _ := win32.GetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE)
		win32.SetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE, ex|uintptr(win32.WS_EX_NOACTIVATE))
		win32.SetWindowPos(w.hwnd, win32.HWND_TOPMOST, 0, 0, 0, 0, win32.SWP_NOSIZE|win32.SWP_NOMOVE|win32.SWP_NOACTIVATE|win32.SWP_SHOWWINDOW)
	} else {
		a.hideClipboard()
		win32.ShowWindow(w.hwnd, win32.SW_SHOW)
		win32.SetForegroundWindow(w.hwnd)
	}
	w.syncShadow()
	if w.view != nil {
		w.Emit(w.label, "visible", json.RawMessage("true"))
		if w.label == shell.Preference && a.session.PendingBackup != "" {
			v, _ := json.Marshal(map[string]string{"field": "importPath", "path": a.session.PendingBackup})
			w.Emit(w.label, "chosen", v)
		}
	}
}
func (a *app) hideClipboard() {
	for _, label := range []shell.WindowLabel{shell.ContextSubmenu, shell.ContextMenu, shell.Preview, shell.Clipboard} {
		if w := a.byLabel(label); w != nil {
			win32.ShowWindow(w.hwnd, win32.SW_HIDE)
		}
	}
}
func (a *app) toggle() {
	if win32.IsWindowVisible(a.clipboard.hwnd) != 0 {
		a.hideClipboard()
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
		for i, act := range a.pluginBindings.Actions {
			win32.AppendMenuW(menu, win32.MF_STRING, uintptr(plugins.FirstActionID+i), win32.StrToPwstr(act.Title))
		}
		var pt win32.POINT
		win32.GetCursorPos(&pt)
		if h := native.Target(); h != 0 {
			a.target = h
		}
		win32.SetForegroundWindow(a.clipboard.hwnd)
		id, _ := win32.TrackPopupMenu(menu, win32.TPM_RETURNCMD|win32.TPM_RIGHTBUTTON, pt.X, pt.Y, 0, a.clipboard.hwnd, nil)
		switch id {
		case 1:
			a.show(a.clipboard)
		case 2:
			a.show(a.byLabel(shell.Preference))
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
	w.app.hooks.set(win32.IsWindowVisible(w.hwnd) != 0, on)
	ex, _ := win32.GetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE)
	if on {
		if ex&uintptr(win32.WS_EX_NOACTIVATE) == 0 {
			return
		}
		if h := native.Target(); h != 0 {
			w.app.target = h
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
	defer a.syncPluginKeys(notify)
	cfg := a.session.Settings()
	target := notify
	if target == nil {
		target = a.clipboard
	}
	for i, v := range []string{cfg.Shortcuts.OpenClipboard, cfg.Shortcuts.OpenPreference} {
		if err := native.Bind(a.clipboard.hwnd, int32(i+1), v); err != nil {
			a.report(target, err)
		}
	}
}

func (a *app) setShortcutRecording(active bool, notify *window) {
	if active {
		if a.recording {
			return
		}
		a.recording = true
		a.pluginBindings.Reset(nil, a.bindPluginKey)
		for i := int32(1); i <= 2; i++ {
			_ = native.Bind(a.clipboard.hwnd, i, "")
		}
		return
	}
	if !a.recording {
		return
	}
	a.recording = false
	a.syncHotkeys(notify)
}

func (a *app) refreshPreferences(notify *window) {
	cfg := a.session.Settings()
	a.dark = systemDark()
	if cfg.Appearance.Theme != "auto" {
		d := cfg.Appearance.Theme == "dark"
		a.dark = &d
	}
	for _, w := range a.windows {
		if w.view != nil {
			w.appearance()
			data, _ := json.Marshal(cfg)
			w.Emit(w.label, "preferencesChanged", data)
		}
	}
	a.recording = false
	a.syncHotkeys(notify)
	if err := a.bindWinV(cfg.Shortcuts.WinV); err != nil {
		a.report(a.clipboard, err)
	}
	a.taskbar(cfg.General.DockIcon)
	if cfg.General.TrayIcon {
		win32.Shell_NotifyIconW(win32.NIM_ADD, &a.tray)
	} else {
		win32.Shell_NotifyIconW(win32.NIM_DELETE, &a.tray)
	}
	if err := native.SetAutoStart(cfg.General.AutoStart); err != nil {
		a.report(a.clipboard, err)
	}
	if err := native.SyncAdminTask(cfg.General.RunAsAdmin); err != nil {
		a.report(a.clipboard, err)
	}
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

func (a *app) bindPluginKey(id int, value string) error {
	return native.Bind(a.clipboard.hwnd, int32(id), value)
}
func (a *app) syncPluginKeys(w *window) {
	if err := a.pluginBindings.Reset(a.session.Plugins.Snapshot().Actions(), a.bindPluginKey); err != nil {
		if w != nil {
			a.report(w, err)
		} else {
			slog.Warn("plugin shortcut", "error", err)
		}
	}
}
func (a *app) runPlugin(id int) {
	if key := a.pluginBindings.Key(id); key != "" {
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

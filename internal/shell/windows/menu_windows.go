//go:build !cgo

package windows

import (
	"encoding/json"
	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
	"log/slog"
	"unsafe"
)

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
	a.last = a.board.Sequence()
	if ok, err := win32.AddClipboardFormatListener(h); ok == 0 {
		return err
	}
	win32.SetTimer(h, 1, 500, 0)
	bindings := map[int32]string{1: cfg.Shortcuts.OpenClipboard, 2: cfg.Shortcuts.OpenPreference}
	if cfg.Shortcuts.WinV {
		bindings[3] = "Win+V"
	}
	for id, v := range bindings {
		if err := native.Bind(h, id, v); err != nil {
			slog.Warn("shortcut unavailable", "binding", v, "error", err)
		}
	}
	icon, _ := win32.LoadIcon(0, win32.IDI_APPLICATION)
	a.tray = win32.NOTIFYICONDATAW{HWnd: h, UID: 1, UFlags: win32.NIF_ICON | win32.NIF_TIP | win32.NIF_MESSAGE, UCallbackMessage: trayMessage, HIcon: icon}
	a.tray.CbSize = uint32(unsafe.Sizeof(a.tray))
	tip, _ := windows.UTF16FromString(shell.Name)
	copy(a.tray.SzTip[:], tip)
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
	a.hooks.set(false, false)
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
	if h := native.Target(); h != 0 {
		a.target = h
	}
	w.requested = true
	if w.view == nil {
		if a.e3 != nil {
			w.initialize(a.env, a.e3)
		}
		return
	}
	spec, _ := shell.Spec(w.label)
	if !spec.Focusable {
		ex, _ := win32.GetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE)
		win32.SetWindowLongPtrW(w.hwnd, win32.GWL_EXSTYLE, ex|uintptr(win32.WS_EX_NOACTIVATE))
		win32.SetWindowPos(w.hwnd, win32.HWND_TOPMOST, 0, 0, 0, 0, win32.SWP_NOSIZE|win32.SWP_NOMOVE|win32.SWP_NOACTIVATE|win32.SWP_SHOWWINDOW)
	} else {
		win32.ShowWindow(w.hwnd, win32.SW_SHOW)
		win32.SetForegroundWindow(w.hwnd)
	}
	if w.view != nil {
		w.Emit(w.label, "visible", json.RawMessage("true"))
	}
}
func (a *app) toggle() {
	if win32.IsWindowVisible(a.clipboard.hwnd) != 0 {
		win32.ShowWindow(a.clipboard.hwnd, win32.SW_HIDE)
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
		pause := "暂停记录"
		if a.session.Paused() {
			pause = "恢复记录"
		}
		for i, v := range []string{"剪贴板", "偏好设置", pause, "退出 VitroPaste"} {
			win32.AppendMenuW(menu, win32.MF_STRING, uintptr(i+1), win32.StrToPwstr(v))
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
		case 4:
			win32.PostQuitMessage(0)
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

//go:build !cgo

package windows

import (
	"log/slog"
	"syscall"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
)

const navMessage = win32.WM_APP + 18
const outsideMessage = win32.WM_APP + 19

var navKeys = map[uint32]string{0x26: "ArrowUp", 0x28: "ArrowDown", 0x25: "ArrowLeft", 0x27: "ArrowRight", 0x0d: "Enter", 0x1b: "Escape", 0x09: "Tab", 0x20: " ", 0x2e: "Delete", 0x08: "Backspace"}

type panelHooks struct {
	keyProc, mouseProc uintptr
	key, mouse         win32.HHOOK
	consumed           map[uint32]bool
}

func (a *app) initHooks() {
	h := &a.hooks
	h.consumed = map[uint32]bool{}
	h.keyProc = syscall.NewCallback(func(code int32, m win32.WPARAM, k *win32.KBDLLHOOKSTRUCT) uintptr {
		if code == 0 && k != nil {
			if _, ok := navKeys[k.VkCode]; ok && k.Flags&win32.LLKHF_INJECTED == 0 {
				switch uint32(m) {
				case win32.WM_KEYDOWN:
					// 只处理可见非激活面板里的导航键；修饰组合、IME 和实际编辑交给前台应用。
					if win32.GetAsyncKeyState(0x11) >= 0 && win32.GetAsyncKeyState(0x12) >= 0 && win32.GetAsyncKeyState(0x5b) >= 0 && win32.GetAsyncKeyState(0x5c) >= 0 {
						win32.PostMessage(a.clipboard.hwnd, navMessage, uintptr(k.VkCode), 0)
						h.consumed[k.VkCode] = true
						return 1
					}
				case win32.WM_KEYUP:
					if h.consumed[k.VkCode] {
						delete(h.consumed, k.VkCode)
						return 1
					}
				}
			}
		}
		return win32.CallNextHookEx(0, code, m, uintptr(unsafe.Pointer(k)))
	})
	h.mouseProc = syscall.NewCallback(func(code int32, m win32.WPARAM, event *win32.MSLLHOOKSTRUCT) uintptr {
		if code == 0 && event != nil && (uint32(m) == win32.WM_LBUTTONDOWN || uint32(m) == win32.WM_RBUTTONDOWN || uint32(m) == win32.WM_MBUTTONDOWN) {
			hwnd := win32.GetAncestor(win32.WindowFromPoint(event.Pt), win32.GA_ROOT)
			if a.windows[hwnd] == nil {
				win32.PostMessage(a.clipboard.hwnd, outsideMessage, 0, 0)
			}
		}
		return win32.CallNextHookEx(0, code, m, uintptr(unsafe.Pointer(event)))
	})
}
func (h *panelHooks) set(visible, editing bool) {
	if h.keyProc == 0 {
		return
	}
	if h.key != 0 && (!visible || editing) {
		win32.UnhookWindowsHookEx(h.key)
		h.key = 0
		clear(h.consumed)
	}
	if h.mouse != 0 && !visible {
		win32.UnhookWindowsHookEx(h.mouse)
		h.mouse = 0
	}
	if !visible {
		return
	}
	if !editing && h.key == 0 {
		var err win32.WIN32_ERROR
		h.key, err = win32.SetWindowsHookExW(win32.WH_KEYBOARD_LL, h.keyProc, 0, 0)
		if h.key == 0 {
			slog.Warn("panel navigation", "error", err)
		}
	}
	if h.mouse == 0 {
		var err win32.WIN32_ERROR
		h.mouse, err = win32.SetWindowsHookExW(win32.WH_MOUSE_LL, h.mouseProc, 0, 0)
		if h.mouse == 0 {
			slog.Warn("panel outside clicks", "error", err)
		}
	}
}

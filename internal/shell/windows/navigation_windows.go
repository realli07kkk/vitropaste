//go:build !cgo

package windows

import (
	"log/slog"
	"syscall"
	"unsafe"

	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"github.com/zzl/go-win32api/v2/win32"
)

const navMessage = win32.WM_APP + 18
const outsideMessage = win32.WM_APP + 19

var navKeys = map[uint32]string{0x46: "focusSearch", 0xbf: "focusSearch", 0x26: "ArrowUp", 0x28: "ArrowDown", 0x0d: "Enter", 0x1b: "Escape", 0x20: " ", 0x2e: "Delete", 0x08: "Backspace"}

type panelHooks struct {
	keyProc, mouseProc uintptr
	fgProc             uintptr
	key, mouse         win32.HHOOK
	fg                 win32.HWINEVENTHOOK
	consumed           map[uint32]bool
}

func (a *app) initHooks() {
	h := &a.hooks
	h.consumed = map[uint32]bool{}
	h.keyProc = syscall.NewCallback(func(code int32, m win32.WPARAM, k *win32.KBDLLHOOKSTRUCT) uintptr {
		fg := win32.GetForegroundWindow()
		if code == 0 && k != nil && (fg == a.target || fg == a.clipboard.hwnd) {
			if _, ok := navKeys[k.VkCode]; ok && k.Flags&win32.LLKHF_INJECTED == 0 {
				switch uint32(m) {
				case win32.WM_KEYDOWN:
					// 搜索框尚未激活时只转发 Ctrl+F 和无修饰的 /，其余组合留给前台应用。
					ctrl := win32.GetAsyncKeyState(0x11) < 0
					shift := win32.GetAsyncKeyState(0x10) < 0
					search := k.VkCode == 0x46 || k.VkCode == 0xbf
					if search && (shift || ctrl != (k.VkCode == 0x46)) {
						break
					}
					if (!ctrl || search) && win32.GetAsyncKeyState(0x12) >= 0 && win32.GetAsyncKeyState(0x5b) >= 0 && win32.GetAsyncKeyState(0x5c) >= 0 {
						if !h.consumed[k.VkCode] || k.VkCode == 0x26 || k.VkCode == 0x28 {
							win32.PostMessage(a.clipboard.hwnd, navMessage, uintptr(k.VkCode), 0)
						}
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
			if w := a.windows[hwnd]; w == nil || !w.hitScreen(event.Pt) {
				win32.PostMessage(a.clipboard.hwnd, outsideMessage, 0, 0)
			}
		}
		return win32.CallNextHookEx(0, code, m, uintptr(unsafe.Pointer(event)))
	})
	h.fgProc = syscall.NewCallback(func(_ win32.HWINEVENTHOOK, _ uint32, hwnd win32.HWND, _ int32, _ int32, _ uint32, _ uint32) uintptr {
		if native.ValidTarget(hwnd) {
			a.target = hwnd
		}
		return 0
	})
	if cur := native.Target(); cur != 0 {
		a.target = cur
	}
	h.fg = win32.SetWinEventHook(win32.EVENT_SYSTEM_FOREGROUND, win32.EVENT_SYSTEM_FOREGROUND, 0, h.fgProc, 0, 0, win32.WINEVENT_OUTOFCONTEXT)
}
func (h *panelHooks) close() {
	h.set(false, false)
	if h.fg != 0 {
		win32.UnhookWinEvent(h.fg)
		h.fg = 0
	}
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

// Win+V 可能已由系统面板注册；只在用户启用该选项时处理这一组和弦。
func (a *app) bindWinV(enabled bool) error {
	h := a.clipboard.hwnd
	win32.UnregisterHotKey(h, 3)
	if a.winVHook != 0 {
		win32.UnhookWindowsHookEx(a.winVHook)
		a.winVHook = 0
	}
	if !enabled {
		return nil
	}
	if ok, _ := win32.RegisterHotKey(h, 3, win32.MOD_WIN|win32.MOD_NOREPEAT, 0x56); ok != 0 {
		return nil
	}
	if a.winVProc == 0 {
		held := false
		a.winVProc = syscall.NewCallback(func(code int32, m win32.WPARAM, k *win32.KBDLLHOOKSTRUCT) uintptr {
			if code == 0 && k != nil && k.VkCode == 0x56 && k.Flags&win32.LLKHF_INJECTED == 0 {
				switch uint32(m) {
				case win32.WM_KEYDOWN, win32.WM_SYSKEYDOWN:
					if (win32.GetAsyncKeyState(0x5b) < 0 || win32.GetAsyncKeyState(0x5c) < 0) && win32.GetAsyncKeyState(0x11) >= 0 && win32.GetAsyncKeyState(0x12) >= 0 {
						if !held {
							win32.PostMessage(h, win32.WM_HOTKEY, 3, 0)
						}
						held = true
						return 1
					}
				case win32.WM_KEYUP, win32.WM_SYSKEYUP:
					if held {
						held = false
						return 1
					}
				}
			}
			return win32.CallNextHookEx(0, code, m, uintptr(unsafe.Pointer(k)))
		})
	}
	hook, err := win32.SetWindowsHookExW(win32.WH_KEYBOARD_LL, a.winVProc, 0, 0)
	if hook == 0 {
		return err
	}
	a.winVHook = hook
	return nil
}

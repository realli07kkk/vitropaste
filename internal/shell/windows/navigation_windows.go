//go:build !cgo

package windows

import (
	"log/slog"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	native "github.com/realli07kkk/vitropaste/internal/platform/windows"
	"github.com/zzl/go-win32api/v2/win32"
)

const navMessage = win32.WM_APP + 18
const outsideMessage = win32.WM_APP + 19

const (
	hookSyncMsg = win32.WM_APP + 1
	hookQuitMsg = win32.WM_APP + 2
)

var navKeys = map[uint32]string{0x46: "focusSearch", 0xbf: "focusSearch", 0x26: "ArrowUp", 0x28: "ArrowDown", 0x0d: "Enter", 0x1b: "Escape", 0x20: " ", 0x2e: "Delete", 0x08: "Backspace"}

type panelHooks struct {
	fgProc uintptr
	fg     win32.HWINEVENTHOOK

	mu        sync.Mutex
	tid       uint32
	wantKey   bool
	wantMouse bool
	wantWinV  bool
	winVReq   chan error
	done      chan struct{}
}

func (a *app) initHooks() {
	h := &a.hooks
	clipHwnd := a.clipboard.hwnd
	h.done = make(chan struct{})
	ready := make(chan uint32, 1)

	// 低级键鼠钩子运行在独立的轻量 Win32 消息线程，避免主 UI 线程偶发工作拖顿全系统指针和按键。
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(h.done)

		var msg win32.MSG
		win32.PeekMessage(&msg, 0, 0, 0, win32.PM_NOREMOVE)
		tid := win32.GetCurrentThreadId()
		ready <- tid

		consumed := map[uint32]bool{}
		winVHeld := false
		var keyHook, mouseHook, winVHook win32.HHOOK

		keyProc := syscall.NewCallback(func(code int32, m win32.WPARAM, k *win32.KBDLLHOOKSTRUCT) uintptr {
			fg := win32.GetForegroundWindow()
			target := win32.HWND(a.targetAtom.Load())
			openID := a.interactiveID.Load()
			if openID != 0 && code == 0 && k != nil && (fg == target || fg == clipHwnd) {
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
							if !consumed[k.VkCode] || k.VkCode == 0x26 || k.VkCode == 0x28 {
								win32.PostMessage(clipHwnd, navMessage, uintptr(k.VkCode), uintptr(openID))
							}
							consumed[k.VkCode] = true
							return 1
						}
					case win32.WM_KEYUP:
						if consumed[k.VkCode] {
							delete(consumed, k.VkCode)
							return 1
						}
					}
				}
			}
			return win32.CallNextHookEx(0, code, m, uintptr(unsafe.Pointer(k)))
		})

		mouseProc := syscall.NewCallback(func(code int32, m win32.WPARAM, event *win32.MSLLHOOKSTRUCT) uintptr {
			if code == 0 && event != nil && (uint32(m) == win32.WM_LBUTTONDOWN || uint32(m) == win32.WM_RBUTTONDOWN || uint32(m) == win32.WM_MBUTTONDOWN) {
				hwnd := win32.GetAncestor(win32.WindowFromPoint(event.Pt), win32.GA_ROOT)
				if openID := a.interactiveID.Load(); openID != 0 && !a.hitTestSnapshot(hwnd, event.Pt) {
					win32.PostMessage(clipHwnd, outsideMessage, 0, uintptr(openID))
				}
			}
			return win32.CallNextHookEx(0, code, m, uintptr(unsafe.Pointer(event)))
		})

		winVProc := syscall.NewCallback(func(code int32, m win32.WPARAM, k *win32.KBDLLHOOKSTRUCT) uintptr {
			if code == 0 && k != nil && k.VkCode == 0x56 && k.Flags&win32.LLKHF_INJECTED == 0 {
				switch uint32(m) {
				case win32.WM_KEYDOWN, win32.WM_SYSKEYDOWN:
					if (win32.GetAsyncKeyState(0x5b) < 0 || win32.GetAsyncKeyState(0x5c) < 0) && win32.GetAsyncKeyState(0x11) >= 0 && win32.GetAsyncKeyState(0x12) >= 0 {
						if !winVHeld {
							win32.PostMessage(clipHwnd, win32.WM_HOTKEY, 3, 0)
						}
						winVHeld = true
						return 1
					}
				case win32.WM_KEYUP, win32.WM_SYSKEYUP:
					if winVHeld {
						winVHeld = false
						return 1
					}
				}
			}
			return win32.CallNextHookEx(0, code, m, uintptr(unsafe.Pointer(k)))
		})

		apply := func() {
			h.mu.Lock()
			wantKey, wantMouse, wantWinV := h.wantKey, h.wantMouse, h.wantWinV
			winVReq := h.winVReq
			h.winVReq = nil
			h.mu.Unlock()

			if keyHook != 0 && !wantKey {
				win32.UnhookWindowsHookEx(keyHook)
				keyHook = 0
				clear(consumed)
			}
			if mouseHook != 0 && !wantMouse {
				win32.UnhookWindowsHookEx(mouseHook)
				mouseHook = 0
			}
			if wantKey && keyHook == 0 {
				var err win32.WIN32_ERROR
				keyHook, err = win32.SetWindowsHookExW(win32.WH_KEYBOARD_LL, keyProc, 0, 0)
				if keyHook == 0 {
					slog.Warn("panel navigation", "error", err)
				}
			}
			if wantMouse && mouseHook == 0 {
				var err win32.WIN32_ERROR
				mouseHook, err = win32.SetWindowsHookExW(win32.WH_MOUSE_LL, mouseProc, 0, 0)
				if mouseHook == 0 {
					slog.Warn("panel outside clicks", "error", err)
				}
			}

			var winVErr error
			if winVHook != 0 && !wantWinV {
				win32.UnhookWindowsHookEx(winVHook)
				winVHook = 0
				winVHeld = false
			}
			if wantWinV && winVHook == 0 {
				hook, err := win32.SetWindowsHookExW(win32.WH_KEYBOARD_LL, winVProc, 0, 0)
				if hook == 0 {
					winVErr = err
				} else {
					winVHook = hook
				}
			}
			if winVReq != nil {
				winVReq <- winVErr
			}
		}

		for {
			ret, _ := win32.GetMessage(&msg, 0, 0, 0)
			if ret <= 0 {
				break
			}
			switch msg.Message {
			case hookSyncMsg:
				apply()
			case hookQuitMsg:
				goto exit
			default:
				win32.TranslateMessage(&msg)
				win32.DispatchMessage(&msg)
			}
		}

	exit:
		if keyHook != 0 {
			win32.UnhookWindowsHookEx(keyHook)
		}
		if mouseHook != 0 {
			win32.UnhookWindowsHookEx(mouseHook)
		}
		if winVHook != 0 {
			win32.UnhookWindowsHookEx(winVHook)
		}
		h.mu.Lock()
		if h.winVReq != nil {
			h.winVReq <- nil
			h.winVReq = nil
		}
		h.mu.Unlock()
	}()

	h.tid = <-ready
	h.fgProc = syscall.NewCallback(func(_ win32.HWINEVENTHOOK, _ uint32, hwnd win32.HWND, _ int32, _ int32, _ uint32, _ uint32) uintptr {
		if native.ValidTarget(hwnd) {
			a.setTarget(hwnd)
		}
		return 0
	})
	if cur := native.Target(); cur != 0 {
		a.setTarget(cur)
	}
	h.fg = win32.SetWinEventHook(win32.EVENT_SYSTEM_FOREGROUND, win32.EVENT_SYSTEM_FOREGROUND, 0, h.fgProc, 0, 0, win32.WINEVENT_OUTOFCONTEXT)
}

func (h *panelHooks) close() {
	if h.fg != 0 {
		win32.UnhookWinEvent(h.fg)
		h.fg = 0
	}
	h.mu.Lock()
	tid := h.tid
	h.tid = 0
	h.wantKey, h.wantMouse, h.wantWinV = false, false, false
	done := h.done
	h.mu.Unlock()
	if tid != 0 {
		win32.PostThreadMessageW(tid, hookQuitMsg, 0, 0)
		if done != nil {
			<-done
		}
	}
}

func (h *panelHooks) set(visible, editing bool) {
	h.mu.Lock()
	tid := h.tid
	if tid == 0 {
		h.mu.Unlock()
		return
	}
	wantKey := visible && !editing
	wantMouse := visible
	if h.wantKey == wantKey && h.wantMouse == wantMouse {
		h.mu.Unlock()
		return
	}
	h.wantKey = wantKey
	h.wantMouse = wantMouse
	h.mu.Unlock()
	win32.PostThreadMessageW(tid, hookSyncMsg, 0, 0)
}

func (h *panelHooks) setWinV(enabled bool) error {
	h.mu.Lock()
	tid := h.tid
	if tid == 0 {
		h.mu.Unlock()
		return nil
	}
	if h.wantWinV == enabled && h.winVReq == nil {
		h.mu.Unlock()
		return nil
	}
	req := make(chan error, 1)
	h.wantWinV = enabled
	h.winVReq = req
	h.mu.Unlock()
	win32.PostThreadMessageW(tid, hookSyncMsg, 0, 0)
	return <-req
}

// Win+V 可能已由系统面板注册；只在用户启用该选项时处理这一组和弦。
func (a *app) bindWinV(enabled bool) error {
	h := a.clipboard.hwnd
	win32.UnregisterHotKey(h, 3)
	if err := a.hooks.setWinV(false); err != nil {
		slog.Warn("unhook win+v", "error", err)
	}
	if !enabled {
		return nil
	}
	if ok, _ := win32.RegisterHotKey(h, 3, win32.MOD_WIN|win32.MOD_NOREPEAT, 0x56); ok != 0 {
		return nil
	}
	return a.hooks.setWinV(true)
}

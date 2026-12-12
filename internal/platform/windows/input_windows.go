//go:build !cgo

package windows

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
)

func Bind(h win32.HWND, number int32, value string) error {
	k, err := platform.ParseShortcut(value)
	if err != nil {
		return err
	}
	win32.UnregisterHotKey(h, number)
	if k.Key == "" {
		return nil
	}
	var vk uint32
	switch {
	case len(k.Key) == 1 && (k.Key[0] >= 'A' && k.Key[0] <= 'Z' || k.Key[0] >= '0' && k.Key[0] <= '9'):
		vk = uint32(k.Key[0])
	case k.Key == "SPACE":
		vk = 0x20
	case strings.HasPrefix(k.Key, "F"):
		n, err := strconv.Atoi(k.Key[1:])
		if err != nil || n < 1 || n > 24 {
			return fmt.Errorf("invalid shortcut key %q", k.Key)
		}
		vk = uint32(0x70 + n - 1)
	default:
		return fmt.Errorf("invalid shortcut key %q", k.Key)
	}
	var mods win32.HOT_KEY_MODIFIERS = win32.MOD_NOREPEAT
	if k.Alt {
		mods |= win32.MOD_ALT
	}
	if k.Ctrl {
		mods |= win32.MOD_CONTROL
	}
	if k.Super {
		mods |= win32.MOD_WIN
	}
	if k.Shift {
		mods |= win32.MOD_SHIFT
	}
	ok, e := win32.RegisterHotKey(h, number, mods, vk)
	if ok == 0 {
		return fmt.Errorf("register %s: %w", value, e)
	}
	return nil
}
func ValidTarget(h win32.HWND) bool {
	if h == 0 || win32.IsWindow(h) == 0 {
		return false
	}
	var pid uint32
	win32.GetWindowThreadProcessId(h, &pid)
	if pid == 0 || pid == uint32(os.Getpid()) {
		return false
	}
	var buf [128]uint16
	n, _ := win32.GetClassNameW(h, &buf[0], int32(len(buf)))
	if n > 0 {
		switch windows.UTF16ToString(buf[:n]) {
		case "Shell_TrayWnd",
			"Shell_SecondaryTrayWnd",
			"NotifyIconOverflowWindow",
			"TopLevelWindowForOverflowXamlIsland",
			"Progman",
			"WorkerW",
			"#32768":
			return false
		}
	}
	return true
}
func Target() win32.HWND {
	h := win32.GetForegroundWindow()
	if !ValidTarget(h) {
		return 0
	}
	return h
}
func Paste(target win32.HWND) error {
	if target == 0 || win32.IsWindow(target) == 0 {
		return errors.New("目标窗口已关闭")
	}
	if win32.GetForegroundWindow() != target {
		win32.SetForegroundWindow(target)
	}
	for deadline := time.Now().Add(180 * time.Millisecond); win32.GetAsyncKeyState(int32(win32.VK_MENU)) < 0; {
		if time.Now().After(deadline) {
			return errors.New("请松开 Alt 后再粘贴")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for n := 0; n < 26; n++ {
		if win32.GetForegroundWindow() == target {
			return PasteFocused(target)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errors.New("目标窗口未获得焦点")
}

func PasteFocused(target win32.HWND) error {
	if Target() != target {
		return errors.New("粘贴目标已改变")
	}
	input := make([]win32.INPUT, 4)
	for i, k := range []win32.VIRTUAL_KEY{win32.VK_CONTROL, 0x56, 0x56, win32.VK_CONTROL} {
		input[i].Type_ = win32.INPUT_KEYBOARD
		key := (*win32.KEYBDINPUT)(unsafe.Pointer(&input[i].INPUT_Anonymous))
		key.WVk = k
		if i >= 2 {
			key.DwFlags = win32.KEYEVENTF_KEYUP
		}
	}
	count, err := win32.SendInput(4, &input[0], int32(unsafe.Sizeof(input[0])))
	if count != 4 {
		return fmt.Errorf("paste input rejected (%d/4): %w", count, err)
	}
	return nil
}

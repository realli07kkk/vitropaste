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
func BeginPaste(target win32.HWND) error {
	if target == 0 || win32.IsWindow(target) == 0 {
		return errors.New("目标窗口已关闭")
	}
	if win32.GetForegroundWindow() != target {
		win32.SetForegroundWindow(target)
	}
	return nil
}

// TryPaste 在不阻塞消息循环的前提下检查 Alt 松开与目标焦点；
// 返回 done=false 表示可继续通过定时器重试，done=true 表示已完成或失败。
func TryPaste(target win32.HWND, now, altDeadline, focusDeadline time.Time) (done bool, err error) {
	return TryPasteSequence(target, uint64(win32.GetClipboardSequenceNumber()), now, altDeadline, focusDeadline)
}

// TryPasteSequence 在真正发送 Ctrl+V 前再次核对原始写回序号。
func TryPasteSequence(target win32.HWND, seq uint64, now, altDeadline, focusDeadline time.Time) (bool, error) {
	if !ValidTarget(target) {
		return true, errors.New("目标窗口已关闭")
	}
	alt := win32.GetAsyncKeyState(int32(win32.VK_MENU)) < 0
	ready, err := pasteReady(seq, uint64(win32.GetClipboardSequenceNumber()), alt, win32.GetForegroundWindow() == target, now, altDeadline, focusDeadline)
	if err != nil || !ready {
		return err != nil, err
	}
	return true, pasteFocused(target, seq)
}

func Paste(target win32.HWND) error {
	seq := uint64(win32.GetClipboardSequenceNumber())
	if err := BeginPaste(target); err != nil {
		return err
	}
	now := time.Now()
	altDeadline := now.Add(180 * time.Millisecond)
	focusDeadline := now.Add(520 * time.Millisecond)
	for {
		done, err := TryPasteSequence(target, seq, time.Now(), altDeadline, focusDeadline)
		if done {
			return err
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func PasteFocused(target win32.HWND) error {
	return pasteFocused(target, uint64(win32.GetClipboardSequenceNumber()))
}
func pasteFocused(target win32.HWND, seq uint64) error {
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
	if seq == 0 || uint64(win32.GetClipboardSequenceNumber()) != seq {
		return errClipboardChanged
	}
	count, err := win32.SendInput(4, &input[0], int32(unsafe.Sizeof(input[0])))
	if count != 4 {
		return fmt.Errorf("paste input rejected (%d/4): %w", count, err)
	}
	return nil
}

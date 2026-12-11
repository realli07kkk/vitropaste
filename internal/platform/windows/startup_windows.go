//go:build !cgo

package windows

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"unsafe"

	"github.com/realli07kkk/vitropaste/internal/shell"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func Locale() string {
	buf := make([]uint16, 85)
	f := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")
	r, _, _ := f.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}
func Elevated() bool {
	token := windows.GetCurrentProcessToken()
	var elevated, size uint32
	return windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &size) == nil && elevated != 0
}

const restarted = "--vitropaste-admin-restarted"

func ElevateIfNeeded(settingsFile string, args []string) (bool, error) {
	if Elevated() || slices.Contains(args, restarted) {
		return false, nil
	}
	data, err := os.ReadFile(settingsFile)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var s struct{ General struct{ RunAsAdmin bool } }
	if json.Unmarshal(data, &s) != nil || !s.General.RunAsAdmin {
		return false, nil
	}
	// 带备份路径或静默启动标记时，必须完整转交原参数。
	if len(args) == 0 && AdminTaskReady() {
		if _, err := task("/Run", "/TN", taskName); err == nil {
			return true, nil
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	dir := filepath.Dir(exe)
	p := windows.ComposeCommandLine(append(slices.Clone(args), restarted))
	err = windows.ShellExecute(0, syscall.StringToUTF16Ptr("runas"), syscall.StringToUTF16Ptr(exe), syscall.StringToUTF16Ptr(p), syscall.StringToUTF16Ptr(dir), windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return false, nil
	}
	return err == nil, err
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func SetAutoStart(enabled bool) error {
	hklm, err := registry.OpenKey(registry.LOCAL_MACHINE, runKey, registry.QUERY_VALUE)
	var keepSystem bool
	if err == nil {
		_, _, getErr := hklm.GetStringValue(shell.Name)
		hklm.Close()
		if getErr == nil {
			key, delErr := registry.OpenKey(registry.LOCAL_MACHINE, runKey, registry.SET_VALUE)
			if delErr == nil {
				delErr = key.DeleteValue(shell.Name)
				key.Close()
			}
			if delErr != nil && !errors.Is(delErr, registry.ErrNotExist) {
				if !enabled {
					return fmt.Errorf("system startup entry: %w", delErr)
				}
				keepSystem = true
			}
		}
	}
	if !enabled || keepSystem {
		k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer k.Close()
		err = k.DeleteValue(shell.Name)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(shell.Name, windows.ComposeCommandLine([]string{exe, "--auto-launch"}))
}

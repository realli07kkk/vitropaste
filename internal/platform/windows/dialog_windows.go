//go:build !cgo

package windows

import (
	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
	"path/filepath"
	"unsafe"
)

func Choose(owner win32.HWND, mode string) string {
	path := make([]uint16, 32768)
	if mode == "folder" {
		b := win32.BROWSEINFOW{HwndOwner: owner, UlFlags: 0x41}
		pidl := win32.SHBrowseForFolderW(&b)
		if pidl == nil {
			return ""
		}
		defer win32.CoTaskMemFree(unsafe.Pointer(pidl))
		if win32.SHGetPathFromIDListW(pidl, &path[0]) == 0 {
			return ""
		}
	} else {
		of := win32.OPENFILENAMEW{HwndOwner: owner, LpstrFile: &path[0], NMaxFile: uint32(len(path)), Flags: win32.OFN_EXPLORER | win32.OFN_NOCHANGEDIR | win32.OFN_PATHMUSTEXIST}
		of.LStructSize = uint32(unsafe.Sizeof(of))
		if mode == "save" || mode == "saveImage" {
			of.Flags |= win32.OFN_OVERWRITEPROMPT
			ext := "vitropastebak"
			if mode == "saveImage" {
				ext = "png"
			}
			of.LpstrDefExt = win32.StrToPwstr(ext)
			if win32.GetSaveFileNameW(&of) == 0 {
				return ""
			}
		} else {
			of.Flags |= win32.OFN_FILEMUSTEXIST
			if win32.GetOpenFileNameW(&of) == 0 {
				return ""
			}
		}
	}
	return windows.UTF16ToString(path)
}

func OpenTarget(owner win32.HWND, target string, reveal bool) error {
	if reveal {
		system, err := windows.GetWindowsDirectory()
		if err != nil {
			return err
		}
		return windows.ShellExecute(windows.Handle(owner), win32.StrToPwstr("open"), win32.StrToPwstr(filepath.Join(system, "explorer.exe")), win32.StrToPwstr(`/select,"`+target+`"`), nil, windows.SW_SHOWNORMAL)
	}
	return windows.ShellExecute(windows.Handle(owner), win32.StrToPwstr("open"), win32.StrToPwstr(target), nil, nil, windows.SW_SHOWNORMAL)
}

func StartupError(err error) {
	win32.MessageBoxW(0, win32.StrToPwstr(err.Error()), win32.StrToPwstr("VitroPaste"), win32.MB_OK|win32.MB_ICONERROR)
}

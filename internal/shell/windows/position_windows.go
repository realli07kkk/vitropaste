//go:build !cgo

package windows

import (
	"time"
	"unsafe"

	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/zzl/go-win32api/v2/win32"
)

func (a *app) position(w *window) {
	var p win32.POINT
	win32.GetCursorPos(&p)
	mon := win32.MonitorFromPoint(p, win32.MONITOR_DEFAULTTONEAREST)
	var info win32.MONITORINFO
	info.CbSize = uint32(unsafe.Sizeof(info))
	if win32.GetMonitorInfoW(mon, &info) == 0 {
		return
	}
	area := info.RcWork
	var r win32.RECT
	win32.GetWindowRect(w.hwnd, &r)
	width := max(1, r.Right-r.Left)
	height := max(1, r.Bottom-r.Top)
	x, y := (area.Left+area.Right-width)/2, (area.Top+area.Bottom-height)/2
	switch w.label {
	case shell.Clipboard:
		switch a.session.Settings().Clipboard.Window.Position {
		case "followCursor":
			x, y = p.X+8, p.Y+8
		case "remember":
			if saved := a.session.Geometry(w.label); saved.Valid() {
				x, y, width, height = int32(saved.X), int32(saved.Y), int32(saved.Width), int32(saved.Height)
			}
		}
	case shell.ContextMenu, shell.ContextSubmenu:
		x, y = p.X+2, p.Y
	case shell.Preview:
		var parent win32.RECT
		win32.GetWindowRect(a.clipboard.hwnd, &parent)
		x, y = parent.Right-14, parent.Top
		if x+width > area.Right {
			x = parent.Left - width + 14
		}
	}
	width = min(width, area.Right-area.Left)
	height = min(height, area.Bottom-area.Top)
	x = max(area.Left, min(x, area.Right-width))
	y = max(area.Top, min(y, area.Bottom-height))
	win32.SetWindowPos(w.hwnd, 0, x, y, width, height, win32.SWP_NOACTIVATE|win32.SWP_NOZORDER)
}
func (a *app) releaseIdle() {
	cfg := a.session.Settings().Clipboard.Window
	if !cfg.LightweightMode {
		return
	}
	for _, w := range a.windows {
		if w.requested || a.session.TransferActive(w.label) || w.label == shell.Clipboard || w.view == nil || win32.IsWindowVisible(w.hwnd) != 0 {
			w.hiddenAt = time.Time{}
			continue
		}
		if w.hiddenAt.IsZero() {
			w.hiddenAt = time.Now()
			continue
		}
		if time.Since(w.hiddenAt) < time.Duration(max(5, cfg.IdleDestroySeconds))*time.Second {
			continue
		}
		if w.cancelImages != nil {
			w.cancelImages()
			w.cancelImages = nil
		}
		if w.cancelResources != nil {
			w.cancelResources()
			w.cancelResources = nil
		}
		w.controller.Close()
		w.life.Clear()
		w.view = nil
		w.controller = nil
		w.boundController = nil
		w.comp = nil
		w.life = nil
		w.initializing = false
		w.requested = false
		w.ready = false
		w.hiding = false
		w.awaitingReady = false
	}
}

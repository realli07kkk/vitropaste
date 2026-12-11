//go:build !cgo

package darwin

import (
	"errors"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

// 两个 AppKit monitor 分别接收本应用和其他应用的点击；仅在面板显示期间登记。
type outsideClicks struct {
	local, global     id
	onLocal, onGlobal objc.Block
}

const mouseDownMask = uintptr(1<<1 | 1<<3 | 1<<25) // leftMouseDown、rightMouseDown、otherMouseDown

func (a *app) watchOutside() error {
	m := &a.outside
	if m.local != 0 && m.global != 0 {
		return nil
	}
	if m.onLocal == 0 {
		m.onLocal = objc.NewBlock(func(_ objc.Block, event id) id {
			if !a.inClipboardFamily(msg(event, "window")) {
				a.dismissClipboard()
			}
			return event // 保留偏好设置、其他窗口及原始点击的正常分发。
		})
		m.onGlobal = objc.NewBlock(func(_ objc.Block, _ id) { a.dismissClipboard() })
	}
	events := objc.ClassID("NSEvent")
	if m.local == 0 {
		m.local = msg(events, "addLocalMonitorForEventsMatchingMask:handler:", mouseDownMask, m.onLocal)
	}
	if m.global == 0 {
		m.global = msg(events, "addGlobalMonitorForEventsMatchingMask:handler:", mouseDownMask, m.onGlobal)
	}
	if m.local == 0 || m.global == 0 {
		return errors.New("could not register panel click monitor")
	}
	return nil
}

func (m *outsideClicks) stop() {
	for _, token := range []id{m.local, m.global} {
		if token != 0 {
			msg(objc.ClassID("NSEvent"), "removeMonitor:", token)
		}
	}
	m.local, m.global = 0, 0
}

func (m *outsideClicks) close() {
	m.stop()
	if m.onLocal != 0 {
		m.onLocal.Release()
		m.onGlobal.Release()
	}
}

// WebKit 弹出控件可使用子窗口。沿 parentWindow 判断归属，不按屏幕矩形猜测命中对象。
func (a *app) inClipboardFamily(panel id) bool {
	for ; panel != 0; panel = msg(panel, "parentWindow") {
		for _, label := range []shell.WindowLabel{shell.Clipboard, shell.Preview, shell.ContextMenu, shell.ContextSubmenu} {
			if w := a.windows[label]; w != nil && panel == w.panel {
				return true
			}
		}
	}
	return false
}

func (a *app) dismissClipboard() {
	if w := a.windows[shell.Clipboard]; w != nil && objc.Send[bool](w.panel, sel("isVisible")) {
		a.hide(w)
	}
}

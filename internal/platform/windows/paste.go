package windows

import (
	"errors"
	"time"
)

var errClipboardChanged = errors.New("剪贴板内容已变化，已取消粘贴")

func pasteReady(expected, current uint64, alt, focused bool, now, altDeadline, focusDeadline time.Time) (bool, error) {
	switch {
	case expected == 0 || current != expected:
		return false, errClipboardChanged
	case !now.Before(focusDeadline):
		return false, errors.New("目标窗口未及时获得焦点")
	case alt && !now.Before(altDeadline):
		return false, errors.New("请松开 Alt 后再粘贴")
	default:
		return !alt && focused, nil
	}
}

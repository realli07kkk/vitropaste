package windows

// openedClipboard 只用于已通过 OpenClipboard 取得写入权的剪贴板。
type openedClipboard interface {
	Sequence() uint64
	closeClipboard() error
	ownsClipboard() bool
}

func publishOpened(b openedClipboard, expected uint64, writeFormats func() error) (uint64, error) {
	var writeErr error
	if b.Sequence() != expected {
		writeErr = errClipboardChanged
	} else {
		writeErr = writeFormats()
	}
	// Windows 关闭剪贴板时可能补齐格式并推进序号。所有路径都要关闭一次。
	closeErr := b.closeClipboard()
	if writeErr != nil {
		return 0, writeErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	// 先取最终序号再核对所有者，避免把释放后其他窗口的写入认作本次写回。
	seq := b.Sequence()
	if seq == 0 || !b.ownsClipboard() {
		return 0, errClipboardChanged
	}
	return seq, nil
}

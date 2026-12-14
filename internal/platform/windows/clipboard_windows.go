//go:build !cgo

package windows

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf16"
	"unsafe"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/zzl/go-win32api/v2/win32"
	"golang.org/x/sys/windows"
)

type Board struct {
	owner                                     win32.HWND
	html, rtf, png, excluded, history, ignore uint32
}

func NewBoard(h win32.HWND) (*Board, error) {
	b := &Board{owner: h}
	for name, target := range map[string]*uint32{"HTML Format": &b.html, "Rich Text Format": &b.rtf, "PNG": &b.png, "ExcludeClipboardContentFromMonitorProcessing": &b.excluded, "CanIncludeInClipboardHistory": &b.history, "Clipboard Viewer Ignore": &b.ignore} {
		id, err := win32.RegisterClipboardFormatW(win32.StrToPwstr(name))
		if id == 0 {
			return nil, err
		}
		*target = id
	}
	return b, nil
}
func (b *Board) Sequence() uint64 { return uint64(win32.GetClipboardSequenceNumber()) }

func (b *Board) closeClipboard() error {
	if ok, err := win32.CloseClipboard(); ok == 0 {
		return err
	}
	return nil
}

func (b *Board) ownsClipboard() bool {
	owner, _ := win32.GetClipboardOwner()
	return owner != 0 && owner == b.owner
}

type clipboardSnapshot struct {
	text, html, rtf []byte
	files           []string
	png             []byte
	dibs            [][]byte
}

func (s *clipboardSnapshot) Text(format string, _ uint64) (string, error) {
	var data []byte
	switch format {
	case "html":
		data = s.html
		if len(data) == 0 {
			return "", nil
		}
		return parseHTML(data), nil
	case "rtf":
		data = s.rtf
		if len(data) == 0 {
			return "", nil
		}
		return string(bytes.TrimRight(data, "\x00")), nil
	default:
		data = s.text
		if len(data) == 0 {
			return "", nil
		}
		units := make([]uint16, 0, len(data)/2)
		for len(data) >= 2 {
			u := binary.LittleEndian.Uint16(data)
			if u == 0 {
				break
			}
			units = append(units, u)
			data = data[2:]
		}
		return string(utf16.Decode(units)), nil
	}
}

func (s *clipboardSnapshot) Files() ([]clipboard.File, error) {
	if len(s.files) == 0 {
		return nil, nil
	}
	out := make([]clipboard.File, 0, len(s.files))
	for _, path := range s.files {
		dir := false
		if !clipboard.NetworkPath(path) {
			st, err := os.Stat(path)
			dir = err == nil && st.IsDir()
		}
		out = append(out, clipboard.File{Path: path, Directory: dir})
	}
	return out, nil
}

func (s *clipboardSnapshot) Image(_ uint64) ([]byte, error) {
	if len(s.png) > 0 {
		return s.png, nil
	}
	for _, dib := range s.dibs {
		if len(dib) > 0 {
			if png, err := dibPNG(dib); err == nil {
				return png, nil
			}
		}
	}
	return nil, nil
}

func (b *Board) snapshot(c settings.Capture) (snap clipboardSnapshot, concealed, skip bool, err error) {
	// 只读采集不需要绑定窗口句柄，可在后台线程调用，且复制原始字节后立即关闭剪贴板。
	if ok, e := win32.OpenClipboard(0); ok == 0 {
		return snap, false, false, e
	}
	defer win32.CloseClipboard()
	if ok, _ := win32.IsClipboardFormatAvailable(b.ignore); ok != 0 {
		return snap, false, true, nil
	}
	history, err := readMem(b.history, 64)
	if err != nil {
		return snap, false, false, err
	}
	hasHistory, _ := win32.IsClipboardFormatAvailable(b.history)
	if hasHistory != 0 && (len(history) < 4 || binary.LittleEndian.Uint32(history) == 0) {
		return snap, false, true, nil
	}
	exc, _ := win32.IsClipboardFormatAvailable(b.excluded)
	concealed = exc != 0

	textLimit := uint64(c.MaxTextMB) << 20
	imageLimit := uint64(c.MaxImageMB) << 20
	var readPlain bool
	var plainText string
	for _, kind := range c.OrderedKinds() {
		switch kind {
		case "files":
			if !c.Files {
				continue
			}
			if snap.files, err = readDropFiles(); err != nil {
				return snap, false, false, err
			}
			if len(snap.files) > 0 {
				return snap, concealed, false, nil
			}
		case "image":
			if !c.Image {
				continue
			}
			if snap.png, err = readMem(b.png, imageLimit); err != nil {
				return snap, false, false, err
			}
			if len(snap.png) > 0 {
				return snap, concealed, false, nil
			}
			for _, id := range []uint32{17, 8} {
				dib, err := readMem(id, imageLimit*8)
				if err != nil {
					return snap, false, false, err
				}
				if len(dib) > 0 {
					snap.dibs = append(snap.dibs, dib)
				}
			}
		case "text", "html", "rtf":
			if (kind == "text" && !c.Text) || (kind == "html" && !c.HTML) || (kind == "rtf" && !c.RTF) {
				continue
			}
			if !readPlain {
				plainLimit := textLimit
				if plainLimit > 0 {
					plainLimit = 2*plainLimit + 2
				}
				if snap.text, err = readMem(13, plainLimit); err != nil {
					return snap, false, false, err
				}
				plainText, _ = snap.Text("text", 0)
				readPlain = true
			}
			if len(bytes.TrimSpace([]byte(plainText))) == 0 {
				continue
			}
			switch kind {
			case "html":
				if snap.html, err = readMem(b.html, textLimit); err != nil {
					return snap, false, false, err
				}
				if len(bytes.TrimSpace([]byte(parseHTML(snap.html)))) == 0 {
					continue
				}
			case "rtf":
				if snap.rtf, err = readMem(b.rtf, textLimit); err != nil {
					return snap, false, false, err
				}
				if len(bytes.TrimSpace(bytes.TrimRight(snap.rtf, "\x00"))) == 0 {
					continue
				}
			}
			return snap, concealed, false, nil
		}
	}
	return snap, concealed, false, nil
}

func readDropFiles() ([]string, error) {
	if ok, _ := win32.IsClipboardFormatAvailable(15); ok == 0 {
		return nil, nil
	}
	h, err := win32.GetClipboardData(15)
	if h == 0 {
		return nil, err
	}
	drop := win32.HDROP(h)
	count := win32.DragQueryFileW(drop, math.MaxUint32, nil, 0)
	out := make([]string, 0, count)
	for i := uint32(0); i < count; i++ {
		n := win32.DragQueryFileW(drop, i, nil, 0)
		p := make([]uint16, n+1)
		if win32.DragQueryFileW(drop, i, &p[0], n+1) == 0 {
			continue
		}
		out = append(out, windows.UTF16ToString(p))
	}
	return out, nil
}

func (b *Board) Read(c settings.Capture) (platform.Payload, error) {
	snap, concealed, skip, err := b.snapshot(c)
	if err != nil || skip {
		return platform.Payload{}, err
	}
	p, err := platform.Select(c, &snap)
	p.Concealed = concealed
	return p, err
}
func readMem(format uint32, limit uint64) ([]byte, error) {
	if ok, _ := win32.IsClipboardFormatAvailable(format); ok == 0 {
		return nil, nil
	}
	h, err := win32.GetClipboardData(format)
	if h == 0 {
		return nil, err
	}
	n, _ := win32.GlobalSize(win32.HGLOBAL(h))
	if n == 0 || n > math.MaxInt || limit > 0 && uint64(n) > limit {
		return nil, nil
	}
	p, err := win32.GlobalLock(win32.HGLOBAL(h))
	if p == nil {
		return nil, err
	}
	defer win32.GlobalUnlock(win32.HGLOBAL(h))
	return bytes.Clone(unsafe.Slice((*byte)(p), int(n))), nil
}
func wide(text string) []byte {
	units := utf16.Encode([]rune(text))
	buf := make([]byte, len(units)*2+2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[2*i:], u)
	}
	return buf
}

// PreparedClipboard 将 PNG 解码、DIB/HTML 编码和大块内存复制移出窗口线程。
// Publish 只在原生窗口线程调用，所有未移交给系统的句柄由 Close 释放。
type PreparedClipboard struct {
	// 系统调用可能重入消息循环并取消任务，不能在移交句柄时并发释放。
	mu      sync.Mutex
	board   *Board
	formats []format
}

func (b *Board) Prepare(p platform.Payload) (*PreparedClipboard, error) {
	formats, err := b.wireFormats(p)
	if err != nil {
		return nil, err
	}
	out := &PreparedClipboard{board: b, formats: formats}
	for i, f := range formats {
		h, err := win32.GlobalAlloc(win32.GMEM_MOVEABLE, uintptr(len(f.data)))
		if h == 0 {
			out.Close()
			return nil, err
		}
		formats[i].mem = h
		dst, err := win32.GlobalLock(h)
		if dst == nil {
			out.Close()
			return nil, err
		}
		copy(unsafe.Slice((*byte)(dst), len(f.data)), f.data)
		win32.GlobalUnlock(h)
		formats[i].data = nil
	}
	return out, nil
}

func (p *PreparedClipboard) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, f := range p.formats {
		if f.mem != 0 {
			win32.GlobalFree(f.mem)
			p.formats[i].mem = 0
		}
	}
}

func (p *PreparedClipboard) Publish(expected uint64) (uint64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ok, err := win32.OpenClipboard(p.board.owner); ok == 0 {
		return 0, err
	}
	return publishOpened(p.board, expected, p.writeFormats)
}

func (p *PreparedClipboard) writeFormats() error {
	if ok, err := win32.EmptyClipboard(); ok == 0 {
		return err
	}
	for i, f := range p.formats {
		if h, err := win32.SetClipboardData(f.id, win32.HANDLE(f.mem)); h == 0 {
			return err
		}
		p.formats[i].mem = 0
	}
	return nil
}

func (b *Board) Write(p platform.Payload) error {
	prepared, err := b.Prepare(p)
	if err != nil {
		return err
	}
	defer prepared.Close()
	_, err = prepared.Publish(b.Sequence())
	return err
}

func (b *Board) Foreground() storage.Origin {
	o := storage.Origin{Platform: "windows"}
	var pid uint32
	win32.GetWindowThreadProcessId(win32.GetForegroundWindow(), &pid)
	if pid == 0 {
		return o
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return o
	}
	defer windows.CloseHandle(h)
	var stack [1024]uint16
	n := uint32(len(stack))
	err = windows.QueryFullProcessImageName(h, 0, &stack[0], &n)
	if err == nil {
		exe := windows.UTF16ToString(stack[:n])
		o.App = &storage.SourceApp{ID: exe, Name: filepath.Base(exe)}
		return o
	}
	if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
		path := make([]uint16, 32768)
		n = uint32(len(path))
		if windows.QueryFullProcessImageName(h, 0, &path[0], &n) == nil {
			exe := windows.UTF16ToString(path[:n])
			o.App = &storage.SourceApp{ID: exe, Name: filepath.Base(exe)}
		}
	}
	return o
}

type format struct {
	id   uint32
	data []byte
	mem  win32.HGLOBAL
}

func (b *Board) wireFormats(p platform.Payload) ([]format, error) {
	var formats []format
	add := func(id uint32, data []byte) { formats = append(formats, format{id: id, data: data}) }
	if p.Concealed {
		add(b.excluded, []byte{1, 0, 0, 0})
		add(b.history, []byte{0, 0, 0, 0})
	}
	if p.Kind != clipboard.Text && p.Text.HTML != "" {
		add(b.html, htmlBytes(p.Text.HTML))
	}
	switch p.Kind {
	case clipboard.Text:
		add(13, wide(p.Text.Plain))
		if p.Text.HTML != "" {
			add(b.html, htmlBytes(p.Text.HTML))
		}
		if p.Text.RTF != "" {
			add(b.rtf, append([]byte(p.Text.RTF), 0))
		}
	case clipboard.Image:
		dib, err := pngDIB(p.PNG)
		if err != nil {
			return nil, err
		}
		add(b.png, p.PNG)
		add(8, dib)
	case clipboard.Files:
		if len(p.Files) == 0 {
			return nil, errors.New("empty file list")
		}
		header := make([]byte, 20)
		binary.LittleEndian.PutUint32(header, 20)
		binary.LittleEndian.PutUint32(header[16:], 1)
		for _, f := range p.Files {
			header = append(header, wide(f.Path)...)
		}
		add(15, append(header, 0, 0))
	default:
		return nil, errors.New("invalid clipboard payload")
	}
	if p.Kind != clipboard.Text && p.Text.HTML != "" {
		add(13, wide(p.Text.Plain))
	}
	return formats, nil
}

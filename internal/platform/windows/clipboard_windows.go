//go:build !cgo

package windows

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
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
func (b *Board) Read(c settings.Capture) (platform.Payload, error) {
	if ok, err := win32.OpenClipboard(b.owner); ok == 0 {
		return platform.Payload{}, err
	}
	defer win32.CloseClipboard()
	if ok, _ := win32.IsClipboardFormatAvailable(b.ignore); ok != 0 {
		return platform.Payload{}, nil
	}
	history, err := readMem(b.history, 64)
	if err != nil {
		return platform.Payload{}, err
	}
	hasHistory, _ := win32.IsClipboardFormatAvailable(b.history)
	if hasHistory != 0 && (len(history) < 4 || binary.LittleEndian.Uint32(history) == 0) {
		return platform.Payload{}, nil
	}
	concealed, _ := win32.IsClipboardFormatAvailable(b.excluded)
	p, err := platform.Select(c, b)
	p.Concealed = concealed != 0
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
func (b *Board) Text(format string, limit uint64) (string, error) {
	id := uint32(13)
	switch format {
	case "html":
		id = b.html
	case "rtf":
		id = b.rtf
	}
	if format == "text" && limit > 0 {
		limit = 2*limit + 2
	}
	data, err := readMem(id, limit)
	if err != nil || len(data) == 0 {
		return "", err
	}
	if format == "html" {
		return parseHTML(data), nil
	}
	if format == "rtf" {
		return string(bytes.TrimRight(data, "\x00")), nil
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
func (b *Board) Files() ([]clipboard.File, error) {
	if ok, _ := win32.IsClipboardFormatAvailable(15); ok == 0 {
		return nil, nil
	}
	h, err := win32.GetClipboardData(15)
	if h == 0 {
		return nil, err
	}
	drop := win32.HDROP(h)
	count := win32.DragQueryFileW(drop, math.MaxUint32, nil, 0)
	var out []clipboard.File
	for i := uint32(0); i < count; i++ {
		n := win32.DragQueryFileW(drop, i, nil, 0)
		p := make([]uint16, n+1)
		if win32.DragQueryFileW(drop, i, &p[0], n+1) == 0 {
			continue
		}
		path := windows.UTF16ToString(p)
		dir := false
		if !clipboard.NetworkPath(path) {
			st, err := os.Stat(path)
			dir = err == nil && st.IsDir()
		}
		out = append(out, clipboard.File{Path: path, Directory: dir})
	}
	return out, nil
}
func (b *Board) Image(limit uint64) ([]byte, error) {
	data, err := readMem(b.png, limit)
	if err != nil || len(data) > 0 {
		return data, err
	}
	for _, id := range []uint32{17, 8} {
		dib, err := readMem(id, limit*8)
		if err != nil {
			return nil, err
		}
		if len(dib) > 0 {
			if png, err := dibPNG(dib); err == nil {
				return png, nil
			}
		}
	}
	return nil, nil
}
func wide(text string) []byte {
	units := utf16.Encode([]rune(text))
	buf := make([]byte, len(units)*2+2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[2*i:], u)
	}
	return buf
}
func (b *Board) Write(p platform.Payload) error {
	formats, err := b.wireFormats(p)
	if err != nil {
		return err
	}
	defer func() {
		for _, f := range formats {
			if f.mem != 0 {
				win32.GlobalFree(f.mem)
			}
		}
	}()
	for i, f := range formats {
		h, err := win32.GlobalAlloc(win32.GMEM_MOVEABLE, uintptr(len(f.data)))
		if h == 0 {
			return err
		}
		formats[i].mem = h
		dst, err := win32.GlobalLock(h)
		if dst == nil {
			return err
		}
		copy(unsafe.Slice((*byte)(dst), len(f.data)), f.data)
		win32.GlobalUnlock(h)
	}
	if ok, err := win32.OpenClipboard(b.owner); ok == 0 {
		return err
	}
	defer win32.CloseClipboard()
	if ok, err := win32.EmptyClipboard(); ok == 0 {
		return err
	}
	for i, f := range formats {
		if h, err := win32.SetClipboardData(f.id, win32.HANDLE(f.mem)); h == 0 {
			return err
		}
		formats[i].mem = 0
	}
	return nil
}
func (b *Board) Foreground() storage.Origin {
	o := storage.Origin{Platform: "windows"}
	var pid uint32
	win32.GetWindowThreadProcessId(win32.GetForegroundWindow(), &pid)
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return o
	}
	defer windows.CloseHandle(h)
	path := make([]uint16, 32768)
	n := uint32(len(path))
	if windows.QueryFullProcessImageName(h, 0, &path[0], &n) == nil {
		exe := windows.UTF16ToString(path[:n])
		o.App = &storage.SourceApp{ID: exe, Name: filepath.Base(exe)}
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

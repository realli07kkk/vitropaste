//go:build !cgo

package darwin

import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/platform"
)

type Input struct {
	check, request func() bool
	windows        func(uint32, uint32) id
	createSource   func(int32) uintptr
	createEvent    func(uintptr, uint16, bool) uintptr
	setFlags       func(uintptr, uint64)
	post           func(int32, uintptr)
	release        func(uintptr)
}

func NewInput() (*Input, error) {
	h, err := objc.Open(objc.CoreGraphics)
	if err != nil {
		return nil, err
	}
	cf, err := objc.Open(objc.CoreFoundation)
	if err != nil {
		return nil, err
	}
	i := new(Input)
	purego.RegisterLibFunc(&i.windows, h, "CGWindowListCopyWindowInfo")
	purego.RegisterLibFunc(&i.check, h, "CGPreflightPostEventAccess")
	purego.RegisterLibFunc(&i.request, h, "CGRequestPostEventAccess")
	purego.RegisterLibFunc(&i.createSource, h, "CGEventSourceCreate")
	purego.RegisterLibFunc(&i.createEvent, h, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&i.setFlags, h, "CGEventSetFlags")
	purego.RegisterLibFunc(&i.post, h, "CGEventPostToPid")
	purego.RegisterLibFunc(&i.release, cf, "CFRelease")
	return i, nil
}
func (i *Input) Permitted() bool         { return i.check() }
func (i *Input) RequestPermission() bool { return i.request() }
func front() id                          { return send(send(class("NSWorkspace"), "sharedWorkspace"), "frontmostApplication") }
func FrontPID() int32                    { return objc.Send[int32](front(), objc.Sel("processIdentifier")) }

var ErrPastePermission = errors.New("targeted paste not authorized for this process")

func (i *Input) CheckPaste(pid int32) error {
	if !i.check() {
		return ErrPastePermission
	}
	if pid <= 0 || pid == int32(os.Getpid()) {
		return errors.New("没有可粘贴的外部应用")
	}
	if send(class("NSRunningApplication"), "runningApplicationWithProcessIdentifier:", pid) == 0 {
		return errors.New("目标应用已退出")
	}
	return nil
}

// Paste 在打开面板时记住的目标进程上执行。只在确认外部焦点后定向发送事件。
func (i *Input) Paste(pid int32, panel id) error {
	if err := i.CheckPaste(pid); err != nil {
		return err
	}
	target := send(class("NSRunningApplication"), "runningApplicationWithProcessIdentifier:", pid)
	own := objc.App()
	if objc.Send[bool](own, objc.Sel("respondsToSelector:"), objc.Sel("yieldActivationToApplication:")) {
		send(own, "yieldActivationToApplication:", target)
	}
	send(panel, "resignKeyWindow")
	send(panel, "orderOut:", id(0))
	for n := 0; objc.Send[bool](panel, objc.Sel("isKeyWindow")); n++ {
		if n == 26 {
			return errors.New("剪贴板面板未释放焦点")
		}
		if err := objc.PumpRunLoop(0.02); err != nil {
			return err
		}
	}
	if FrontPID() != pid {
		send(target, "activateWithOptions:", uintptr(2))
	}
	for n := 0; n < 26; n++ {
		if !objc.Send[bool](panel, objc.Sel("isKeyWindow")) && FrontPID() == pid {
			if err := i.CheckPaste(pid); err != nil {
				return err
			}
			return i.PasteFocused(pid)
		}
		if err := objc.PumpRunLoop(0.02); err != nil {
			return err
		}
	}
	return errors.New("目标应用未获得焦点")
}

type hotID struct{ Signature, Number uint32 }
type eventType struct{ Class, Kind uint32 }
type Hotkeys struct {
	register        func(uint32, uint32, hotID, uintptr, uint32, *uintptr) int32
	unregister      func(uintptr) int32
	target, handler uintptr
	remove          func(uintptr) int32
	refs            map[uint32]uintptr
}

func NewHotkeys(action func(uint32)) (*Hotkeys, error) {
	h, err := objc.Open("/System/Library/Frameworks/Carbon.framework/Carbon")
	if err != nil {
		return nil, err
	}
	k := &Hotkeys{refs: map[uint32]uintptr{}}
	var target func() uintptr
	var install func(uintptr, uintptr, uint32, *eventType, uintptr, *uintptr) int32
	var parameter func(uintptr, uint32, uint32, uintptr, uint32, uintptr, unsafe.Pointer) int32
	purego.RegisterLibFunc(&target, h, "GetApplicationEventTarget")
	k.target = target()
	purego.RegisterLibFunc(&install, h, "InstallEventHandler")
	purego.RegisterLibFunc(&k.remove, h, "RemoveEventHandler")
	purego.RegisterLibFunc(&k.register, h, "RegisterEventHotKey")
	purego.RegisterLibFunc(&k.unregister, h, "UnregisterEventHotKey")
	purego.RegisterLibFunc(&parameter, h, "GetEventParameter")
	cb := purego.NewCallback(func(_, event, _ uintptr) int32 {
		var key hotID
		if status := parameter(event, 0x2d2d2d2d, 0x686b6964, 0, 8, 0, unsafe.Pointer(&key)); status != 0 {
			return status
		}
		if key.Signature != 0x56745073 {
			return -9874
		}
		action(key.Number)
		return 0
	})
	kind := eventType{0x6b657962, 5}
	if status := install(k.target, cb, 1, &kind, 0, &k.handler); status != 0 {
		return nil, fmt.Errorf("Carbon event handler: %d", status)
	}
	return k, nil
}

var macKeys = map[string]uint32{"A": 0, "S": 1, "D": 2, "F": 3, "H": 4, "G": 5, "Z": 6, "X": 7, "C": 8, "V": 9, "B": 11, "Q": 12, "W": 13, "E": 14, "R": 15, "Y": 16, "T": 17, "1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23, "9": 25, "7": 26, "8": 28, "0": 29, "O": 31, "U": 32, "I": 34, "P": 35, "L": 37, "J": 38, "K": 40, "N": 45, "M": 46, "SPACE": 49, "F1": 122, "F2": 120, "F3": 99, "F4": 118, "F5": 96, "F6": 97, "F7": 98, "F8": 100, "F9": 101, "F10": 109, "F11": 103, "F12": 111}

func (k *Hotkeys) Bind(number uint32, value string) error {
	b, err := platform.ParseShortcut(value)
	if err != nil {
		return err
	}
	if b.Key == "" {
		if ref := k.refs[number]; ref != 0 {
			k.unregister(ref)
			delete(k.refs, number)
		}
		return nil
	}
	key, ok := macKeys[b.Key]
	if !ok {
		return fmt.Errorf("unsupported shortcut key %q", b.Key)
	}
	var mods uint32
	if b.Super {
		mods |= 1 << 8
	}
	if b.Shift {
		mods |= 1 << 9
	}
	if b.Alt {
		mods |= 1 << 11
	}
	if b.Ctrl {
		mods |= 1 << 12
	}
	var ref uintptr
	if status := k.register(key, mods, hotID{0x56745073, number}, k.target, 0, &ref); status != 0 {
		return fmt.Errorf("register shortcut %q: %d", value, status)
	}
	if old := k.refs[number]; old != 0 {
		k.unregister(old)
	}
	k.refs[number] = ref
	return nil
}
func (k *Hotkeys) Close() {
	for _, ref := range k.refs {
		k.unregister(ref)
	}
	k.remove(k.handler)
}

func (i *Input) PasteFocused(pid int32) error {
	if FrontPID() != pid {
		return errors.New("粘贴目标已改变")
	}
	if err := i.CheckPaste(pid); err != nil {
		return err
	}
	source := i.createSource(-1)
	if source == 0 {
		return errors.New("无法创建粘贴事件源")
	}
	defer i.release(source)
	down, up := i.createEvent(source, 9, true), i.createEvent(source, 9, false)
	if down != 0 {
		defer i.release(down)
	}
	if up != 0 {
		defer i.release(up)
	}
	if down == 0 || up == 0 {
		return errors.New("无法创建粘贴事件")
	}
	i.setFlags(down, 1<<20)
	i.setFlags(up, 1<<20)
	i.post(pid, down)
	i.post(pid, up)
	return nil
}

// FrontWindow 在同一进程打开多个窗口时区分当前粘贴目标。只比较窗口号，不读取窗口内容。
func (i *Input) FrontWindow(pid int32) uint32 {
	if FrontPID() != pid {
		return 0
	}
	windows := i.windows(1, 0)
	if windows == 0 {
		return 0
	}
	defer i.release(uintptr(windows))
	for n := 0; n < int(send(windows, "count")); n++ {
		info := send(windows, "objectAtIndex:", n)
		number := func(key string) uint32 {
			value := send(info, "objectForKey:", objc.NSString(key))
			return objc.Send[uint32](value, objc.Sel("unsignedIntValue"))
		}
		if number("kCGWindowOwnerPID") == uint32(pid) && number("kCGWindowLayer") == 0 {
			return number("kCGWindowNumber")
		}
	}
	return 0
}

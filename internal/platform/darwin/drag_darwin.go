//go:build !cgo

package darwin

import (
	"errors"
	"sync"

	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/platform"
)

var dragSource = sync.OnceValues(func() (id, error) {
	c, err := objc.RegisterClassWithProtocols("VitroPasteDragSource", objc.GetClass("NSObject"), []*objc.Protocol{objc.GetProtocol("NSDraggingSource")}, []objc.MethodDef{
		{Cmd: objc.Sel("draggingSession:sourceOperationMaskForDraggingContext:"), Fn: func(_ id, _ objc.SEL, _ id, _ int) uintptr { return 1 }},
	})
	if err != nil {
		return 0, err
	}
	return send(id(c), "new"), nil
})

func Drag(panel id, p platform.Payload) error {
	if objc.Send[uint64](class("NSEvent"), objc.Sel("pressedMouseButtons"))&1 == 0 {
		return errors.New("请按住鼠标左键拖出记录")
	}
	source, err := dragSource()
	if err != nil {
		return err
	}
	list := send(class("NSMutableArray"), "array")
	loc := objc.Send[objc.NSPoint](panel, objc.Sel("mouseLocationOutsideOfEventStream"))
	frame := objc.NSRect{Origin: loc, Size: objc.NSSize{Width: 40, Height: 40}}
	add := func(writer, icon id) {
		item := send(send(class("NSDraggingItem"), "alloc"), "initWithPasteboardWriter:", writer)
		send(item, "setDraggingFrame:contents:", frame, icon)
		send(list, "addObject:", item)
		send(item, "release")
	}
	switch p.Kind {
	case clipboard.Files:
		for _, f := range p.Files {
			path := objc.NSString(f.Path)
			add(send(class("NSURL"), "fileURLWithPath:", path), send(send(class("NSWorkspace"), "sharedWorkspace"), "iconForFile:", path))
		}
	case clipboard.Text:
		writer := send(class("NSPasteboardItem"), "new")
		defer send(writer, "release")
		for _, v := range [][2]string{{"text", p.Text.Plain}, {"html", p.Text.HTML}, {"rtf", p.Text.RTF}} {
			if v[1] != "" {
				send(writer, "setData:forType:", makeData([]byte(v[1])), objc.NSString(typeName(v[0])))
			}
		}
		icon := send(class("NSImage"), "imageWithSystemSymbolName:accessibilityDescription:", objc.NSString("doc.text"), id(0))
		add(writer, icon)
	default:
		return errors.New("unsupported drag item")
	}
	ev := send(objc.App(), "currentEvent")
	event := send(class("NSEvent"), "mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:", uintptr(6), loc, uintptr(0), objc.Send[float64](ev, objc.Sel("timestamp")), send(panel, "windowNumber"), id(0), 0, 1, float32(1))
	if event == 0 || send(send(panel, "contentView"), "beginDraggingSessionWithItems:event:source:", list, event, source) == 0 {
		return errors.New("cannot start drag session")
	}
	return nil
}

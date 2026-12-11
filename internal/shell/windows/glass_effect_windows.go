//go:build !cgo

package windows

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/zzl/go-com/com"
	"github.com/zzl/go-win32api/v2/win32"
	"github.com/zzl/go-winrtapi/winrt"
	"golang.org/x/sys/windows"
)

func guid(s string) syscall.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return syscall.GUID(g)
}

var (
	iidEffect    = guid("{CB51C0CE-8FE6-4636-B202-861FAA07D8F3}")
	iidSource    = guid("{2D8F9DDC-4339-4EB9-9216-F9DEB75658A2}")
	iidInterop   = guid("{2FC57384-A068-44D7-A331-30982FCF7177}")
	gaussianBlur = guid("{1FEB6D69-2FE6-4AC9-8C58-1D7F93E7A6A5}")
	saturation   = guid("{5CB2D9CF-327D-459F-A0CE-40C0B2086BF7}")
	composite    = guid("{48FC9F51-F6AC-48F1-8B58-3B28AC46F76D}")
)

// Windows 只持有固定地址的接口头。属性与输入在 COM 引用归零之前独立持有。
type effectFace struct{ vtbl *uintptr }
type effectNode struct {
	id              syscall.GUID
	effect, interop *effectFace
	refs            atomic.Uint32
	pin             runtime.Pinner
	props, sources  []*win32.IUnknown
}

var effects sync.Map

func node(f *effectFace) *effectNode { n, _ := effects.Load(f); return n.(*effectNode) }
func queryEffect(f *effectFace, iid *syscall.GUID, out **effectFace) uintptr {
	n := node(f)
	switch *iid {
	case iidEffect, iidSource, win32.IID_IInspectable, win32.IID_IUnknown:
		*out = n.effect
	case iidInterop:
		*out = n.interop
	default:
		*out = nil
		return failure(win32.E_NOINTERFACE)
	}
	n.refs.Add(1)
	return 0
}
func releaseEffect(f *effectFace) uintptr {
	n := node(f)
	count := n.refs.Add(^uint32(0))
	if count == 0 {
		effects.Delete(n.effect)
		effects.Delete(n.interop)
		for _, p := range n.props {
			p.Release()
		}
		for _, p := range n.sources {
			p.Release()
		}
		n.pin.Unpin()
	}
	return uintptr(count)
}
func failure(hr win32.HRESULT) uintptr { return uintptr(uint32(hr)) }
func effectItem(items []*win32.IUnknown, i uint32, out **win32.IUnknown) uintptr {
	*out = nil
	if int(i) >= len(items) {
		return failure(win32.E_INVALIDARG)
	}
	p := items[i]
	p.AddRef()
	*out = p
	return 0
}

var callback = syscall.NewCallback
var unknownMethods = [3]uintptr{
	callback(queryEffect),
	callback(func(f *effectFace) uintptr { return uintptr(node(f).refs.Add(1)) }),
	callback(releaseEffect),
}

// IGraphicsEffect 继承 IInspectable；IGraphicsEffectSource 没有额外方法。
var effectMethods = [8]uintptr{
	unknownMethods[0], unknownMethods[1], unknownMethods[2],
	callback(func(_ *effectFace, count *uint32, ids **syscall.GUID) uintptr {
		mem := win32.CoTaskMemAlloc(2 * unsafe.Sizeof(iidEffect))
		if mem == nil {
			return failure(win32.E_OUTOFMEMORY)
		}
		*(*[2]syscall.GUID)(mem) = [2]syscall.GUID{iidEffect, iidSource}
		*ids = (*syscall.GUID)(mem)
		*count = 2
		return 0
	}),
	callback(func(_ *effectFace, s *win32.HSTRING) uintptr { *s = 0; return 0 }),
	callback(func(_ *effectFace, t *int32) uintptr { *t = 0; return 0 }),
	callback(func(_ *effectFace, s *win32.HSTRING) uintptr { *s = 0; return 0 }),
	callback(func(_ *effectFace, _ win32.HSTRING) uintptr { return failure(win32.E_NOTIMPL) }),
}

// IGraphicsEffectD2D1Interop 继承 IUnknown；顺序来自 Windows SDK interop 头文件。
var interopMethods = [9]uintptr{
	unknownMethods[0], unknownMethods[1], unknownMethods[2],
	callback(func(f *effectFace, id *syscall.GUID) uintptr { *id = node(f).id; return 0 }),
	callback(func(_ *effectFace, _ *uint16, _ *uint32, _ *int32) uintptr { return failure(win32.E_INVALIDARG) }),
	callback(func(f *effectFace, n *uint32) uintptr { *n = uint32(len(node(f).props)); return 0 }),
	callback(func(f *effectFace, i uint32, out **win32.IUnknown) uintptr { return effectItem(node(f).props, i, out) }),
	callback(func(f *effectFace, i uint32, out **win32.IUnknown) uintptr {
		return effectItem(node(f).sources, i, out)
	}),
	callback(func(f *effectFace, n *uint32) uintptr { *n = uint32(len(node(f).sources)); return 0 }),
}

func effect(id syscall.GUID, props []*win32.IUnknown, sources ...*win32.IUnknown) *win32.IUnknown {
	n := &effectNode{id: id, props: props, sources: sources, effect: &effectFace{&effectMethods[0]}, interop: &effectFace{&interopMethods[0]}}
	n.refs.Store(1)
	n.pin.Pin(n.effect)
	n.pin.Pin(n.interop)
	for _, p := range props {
		p.AddRef()
	}
	for _, p := range sources {
		p.AddRef()
	}
	effects.Store(n.effect, n)
	effects.Store(n.interop, n)
	p := (*win32.IUnknown)(unsafe.Pointer(n.effect))
	com.AddToScope(p)
	return p
}

func factory[T any](class string, iid *syscall.GUID) *T {
	name := winrt.NewHStr(class)
	var p *T
	check(class, int32(win32.RoGetActivationFactory(name.Ptr, iid, unsafe.Pointer(&p))))
	runtime.KeepAlive(name)
	com.GetContext().GetCurrentScope().Add(unsafe.Pointer(p))
	return p
}
func glassEffect(c *winrt.ICompositor, host *winrt.ICompositionBrush, matrix *[6]float32, tint *winrt.ICompositionColorBrush) (*winrt.ICompositionBrush, *winrt.ICompositionColorBrush) {
	box := factory[winrt.IPropertyValueStatics]("Windows.Foundation.PropertyValue", &winrt.IID_IPropertyValueStatics)
	uintValue := func(n uintptr) *win32.IUnknown {
		v := create[win32.IUnknown]("CreateUInt32", box.Vtbl().CreateUInt32, box, n)
		return qi[win32.IUnknown](v, &winrt.IID_IPropertyValue)
	}
	var single func(*winrt.IPropertyValueStatics, float32, **win32.IUnknown) int32
	purego.RegisterFunc(&single, box.Vtbl().CreateSingle)
	floatValue := func(n float32) *win32.IUnknown {
		var value *win32.IUnknown
		check("CreateSingle", single(box, n, &value))
		com.AddToScope(value)
		return qi[win32.IUnknown](value, &winrt.IID_IPropertyValue)
	}
	param := factory[winrt.ICompositionEffectSourceParameterFactory]("Windows.UI.Composition.CompositionEffectSourceParameter", &winrt.IID_ICompositionEffectSourceParameterFactory)
	source := func(name string) *win32.IUnknown {
		h := winrt.NewHStr(name)
		p := create[winrt.ICompositionEffectSourceParameter]("Create source parameter", param.Vtbl().Create, param, h.Ptr)
		runtime.KeepAlive(h)
		return qi[win32.IUnknown](p, &iidSource)
	}
	blur := effect(gaussianBlur, []*win32.IUnknown{floatValue(26), uintValue(1), uintValue(1)}, source("Backdrop"))
	blur = effect(saturation, []*win32.IUnknown{floatValue(1.42)}, blur)
	if matrix != nil {
		var array func(*winrt.IPropertyValueStatics, uint32, *float32, **win32.IUnknown) int32
		purego.RegisterFunc(&array, box.Vtbl().CreateSingleArray)
		var v *win32.IUnknown
		check("edge transform", array(box, 6, &matrix[0], &v))
		com.AddToScope(v)
		blur = effect(guid("{6AA97485-6354-4CFC-908C-E4A74F62C96C}"), []*win32.IUnknown{uintValue(1), uintValue(1), qi[win32.IUnknown](v, &winrt.IID_IPropertyValue), floatValue(.5)}, blur)
	}
	top := effect(composite, []*win32.IUnknown{uintValue(0)}, blur, source("Tint"))
	f := create[winrt.ICompositionEffectFactory]("CreateEffectFactory", c.Vtbl().CreateEffectFactory, c, ptr(top))
	check("Composition effect graph", f.Get_ExtendedError().Value)
	b := create[winrt.ICompositionEffectBrush]("CreateBrush", f.Vtbl().CreateBrush, f)
	if tint == nil {
		tint = create[winrt.ICompositionColorBrush]("Create tint", c.Vtbl().CreateColorBrushWithColor, c, 0xfffbf826)
	}
	bind := func(name string, brush *winrt.ICompositionBrush) {
		h := winrt.NewHStr(name)
		hr, _, _ := syscall.SyscallN(b.Vtbl().SetSourceParameter, ptr(b), h.Ptr, ptr(brush))
		runtime.KeepAlive(h)
		check("SetSourceParameter "+name, int32(hr))
	}
	bind("Backdrop", host)
	bind("Tint", qi[winrt.ICompositionBrush](tint, &winrt.IID_ICompositionBrush))
	return qi[winrt.ICompositionBrush](b, &winrt.IID_ICompositionBrush), tint
}
func (s *scene) setTint(dark bool) {
	if s.tint == nil {
		return
	}
	// WinRT Color 按 A、R、G、B 排列，小端低字节为 alpha。
	color := uintptr(0xdccfc632)
	if dark {
		color = 0x16100c38
	}
	if s.fallback {
		// 无桌面采样时提高中性底板的不透明度，保证文字对比度。
		color = color&^0xff | 0xb0
	}
	syscall.SyscallN(s.tint.Vtbl().Put_Color, ptr(s.tint), color)
}

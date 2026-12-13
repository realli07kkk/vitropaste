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
	"golang.org/x/sys/windows/registry"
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
	colorMatrix  = guid("{921F03D6-641C-47DF-852D-B4BB6153AE11}")
)

// WinRT Color 按 A、R、G、B 排列，小端低字节为 alpha。
const (
	lightTintColor     = uintptr(0xfefcf91a) // rgba(249, 252, 254, 0.10)
	darkTintColor      = uintptr(0x241d1b1f) // rgba(27, 29, 36, 0.12)
	lightBlurTintColor = uintptr(0xfefcf980) // 基础模糊用 50% 亮雾保证黑底可读
	darkBlurTintColor  = uintptr(0x241d1b9e) // 深色基础模糊用 62% 暗雾保证白底可读
	lightFallbackColor = uintptr(0xf2eae6ff) // rgb(230, 234, 242) 冷银玻璃雾底，避免 96% 纯白压平层次与未模糊文字重影
	darkFallbackColor  = uintptr(0x2b2421ff) // rgb(33, 36, 43) 炭灰雾底
	lightAmbientShadow = uintptr(0x00000038) // rgba(0, 0, 0, 0.22)
	darkAmbientShadow  = uintptr(0x00000058) // rgba(0, 0, 0, 0.35)
	lightContactShadow = uintptr(0x00000022) // rgba(0, 0, 0, 0.13)
	darkContactShadow  = uintptr(0x00000040) // rgba(0, 0, 0, 0.25)
)

func blurSigma(dpi float32) float32 {
	if dpi <= 0 {
		dpi = 1
	}
	return min(max(26*dpi, 24), 72)
}

func isRemoteSession() bool {
	remote, _ := win32.GetSystemMetrics(win32.SM_REMOTESESSION)
	return remote != 0
}

// backdropPolicy 返回当前会话禁止背景采样的原因，空字符串表示允许尝试。
// RDP 远程会话或系统关闭透明效果时，DWM 仍可能对 HostBackdrop 返回 S_OK 但输出纯黑，
// 需主动切到高质感柔雾底板，避免浅色模式被黑底混成灰暗泥色。
func backdropPolicy() string {
	if isRemoteSession() {
		return "remote-session"
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if v, _, err := k.GetIntegerValue("EnableTransparency"); err == nil && v == 0 {
			return "transparency-disabled"
		}
	}
	return ""
}

// vibrancyMatrix 将模糊提鲜后的背景线性压缩映射到高/低亮度安全区（与 macOS Vibrancy 同源），
// 增大背景对输出的贡献，同时为正文保留对比度。Alpha 固定为 1，避免模糊层后方透出原文。
func vibrancyMatrix(dark bool) [20]float32 {
	if dark {
		return [20]float32{
			0.46, 0, 0, 0,
			0, 0.46, 0, 0,
			0, 0, 0.46, 0,
			0, 0, 0, 0,
			0.04, 0.045, 0.06, 1,
		}
	}
	return [20]float32{
		0.56, 0, 0, 0,
		0, 0.56, 0, 0,
		0, 0, 0.56, 0,
		0, 0, 0, 0,
		0.44, 0.45, 0.46, 1,
	}
}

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
func glassEffect(c *winrt.ICompositor, host *winrt.ICompositionBrush, dpi float32, dark, vibrancy bool) *winrt.ICompositionBrush {
	box := factory[winrt.IPropertyValueStatics]("Windows.Foundation.PropertyValue", &winrt.IID_IPropertyValueStatics)
	uintValue := func(n uintptr) *win32.IUnknown {
		v := create[win32.IUnknown]("CreateUInt32", box.Vtbl().CreateUInt32, box, n)
		return qi[win32.IUnknown](v, &winrt.IID_IPropertyValue)
	}
	boolValue := func(b bool) *win32.IUnknown {
		var n uintptr
		if b {
			n = 1
		}
		v := create[win32.IUnknown]("CreateBoolean", box.Vtbl().CreateBoolean, box, n)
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
	var singleArray func(*winrt.IPropertyValueStatics, uint32, *float32, **win32.IUnknown) int32
	purego.RegisterFunc(&singleArray, box.Vtbl().CreateSingleArray)
	matrixValue := func(m [20]float32) *win32.IUnknown {
		var value *win32.IUnknown
		check("CreateSingleArray", singleArray(box, uint32(len(m)), &m[0], &value))
		com.AddToScope(value)
		return qi[win32.IUnknown](value, &winrt.IID_IPropertyValue)
	}
	param := factory[winrt.ICompositionEffectSourceParameterFactory]("Windows.UI.Composition.CompositionEffectSourceParameter", &winrt.IID_ICompositionEffectSourceParameterFactory)
	name := winrt.NewHStr("Backdrop")
	p := create[winrt.ICompositionEffectSourceParameter]("Create source parameter", param.Vtbl().Create, param, name.Ptr)
	// 大半径高斯模糊使用 SPEED（0）降采样优化，画质几乎一致但显著降低拖拽和滚动时的 DWM GPU 开销。
	stage := effect(gaussianBlur, []*win32.IUnknown{floatValue(blurSigma(dpi)), uintValue(0), uintValue(1)}, qi[win32.IUnknown](p, &iidSource))
	if vibrancy {
		sat := float32(1.85)
		if dark {
			sat = 1.75
		}
		stage = effect(saturation, []*win32.IUnknown{floatValue(sat)}, stage)
		stage = effect(colorMatrix, []*win32.IUnknown{
			matrixValue(vibrancyMatrix(dark)),
			uintValue(1), // D2D1_COLORMATRIX_ALPHA_MODE_PREMULTIPLIED
			boolValue(true),
		}, stage)
	}
	f := create[winrt.ICompositionEffectFactory]("CreateEffectFactory", c.Vtbl().CreateEffectFactory, c, ptr(stage))
	check("Composition effect graph", f.Get_ExtendedError().Value)
	b := create[winrt.ICompositionEffectBrush]("CreateBrush", f.Vtbl().CreateBrush, f)
	hr, _, _ := syscall.SyscallN(b.Vtbl().SetSourceParameter, ptr(b), name.Ptr, ptr(host))
	runtime.KeepAlive(name)
	check("SetSourceParameter Backdrop", int32(hr))
	return qi[winrt.ICompositionBrush](b, &winrt.IID_ICompositionBrush)
}
func (s *scene) setTint(dark bool) {
	changed := s.dark != dark
	s.dark = dark
	setWindowDarkFrame(s.hwnd, dark)
	s.applyBrush(s.blurDPI, changed)
	if s.ambientDrop != nil {
		color := lightAmbientShadow
		if dark {
			color = darkAmbientShadow
		}
		syscall.SyscallN(s.ambientDrop.Vtbl().Put_Color, ptr(s.ambientDrop), color)
	}
	if s.contactDrop != nil {
		color := lightContactShadow
		if dark {
			color = darkContactShadow
		}
		syscall.SyscallN(s.contactDrop.Vtbl().Put_Color, ptr(s.contactDrop), color)
	}
}

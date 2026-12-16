//go:build !cgo

package windows

import (
	"log/slog"

	"github.com/ebitengine/purego"
	"github.com/zzl/go-winrtapi/winrt"
)

// 两层中空九宫格复用完整背景笔刷。它们处在着色层下面，
// 与主背景共用圆角裁切，不会重新采样文字或在中心重复着色。
type glassEdges struct {
	bound        bool
	brushes      [2]*winrt.ICompositionNineGridBrush
	visuals      [2]*winrt.IVisual
	inset, scale func(*winrt.ICompositionNineGridBrush, float32) int32
}

func (s *scene) initEdges(children *winrt.IVisualCollection) {
	var e glassEdges
	err := checked(func() {
		c2 := qi[winrt.ICompositor2](s.compositor, &winrt.IID_ICompositor2)
		for i := range e.brushes {
			b := create[winrt.ICompositionNineGridBrush]("CreateNineGridBrush", c2.Vtbl().CreateNineGridBrush, c2)
			e.brushes[i] = b
			check("Hollow edge", int32(syscallCall2(b.Vtbl().Put_IsCenterHollow, ptr(b), 1)))
			sprite := create[winrt.ISpriteVisual]("Create edge visual", s.compositor.Vtbl().CreateSpriteVisual, s.compositor)
			brush := qi[winrt.ICompositionBrush](b, &winrt.IID_ICompositionBrush)
			check("Put_Brush edge", int32(syscallCall2(sprite.Vtbl().Put_Brush, ptr(sprite), ptr(brush))))
			v := qi[winrt.IVisual](sprite, &winrt.IID_IVisual)
			e.visuals[i] = v
			v.Put_IsVisible(false)
			check("Insert edge", int32(syscallCall2(children.Vtbl().InsertAtTop, ptr(children), ptr(v))))
		}
		purego.RegisterFunc(&e.inset, e.brushes[0].Vtbl().SetInsets)
		purego.RegisterFunc(&e.scale, e.brushes[0].Vtbl().SetInsetScales)
	})
	if err != nil {
		slog.Warn("edge optics unavailable", "window", s.label, "error", err)
		return
	}
	s.edges = &e
}

func (s *scene) updateEdges(source *winrt.ICompositionBrush, dpi float32) {
	e := s.edges
	if e == nil {
		return
	}
	// 切回磨砂时解除旧笔刷绑定，拖动结束也不能重新显示旧边缘。
	if s.look.style == "frosted" {
		source = nil
	}
	e.bound = false
	for _, v := range e.visuals {
		v.Put_IsVisible(false)
	}
	err := checked(func() {
		for i, b := range e.brushes {
			if source != nil {
				check("SetInsets edge", e.inset(b, edgeBands[i].inset(dpi)))
				check("SetInsetScales edge", e.scale(b, edgeBands[i].scale))
			}
			check("Put_Source edge", int32(syscallCall2(b.Vtbl().Put_Source, ptr(b), ptr(source))))
		}
	})
	if err != nil {
		slog.Warn("edge optics disabled", "window", s.label, "error", err)
		return
	}
	e.bound = source != nil
	if e.bound && !s.inSizeMove {
		for _, v := range e.visuals {
			v.Put_IsVisible(true)
		}
		slog.Info("edge optics bound", "window", s.label, "scale", dpi)
	}
}

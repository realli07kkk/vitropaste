package shell

import (
	"encoding/json"
	"math"
	"net/url"
)

type WindowLabel string

const (
	Name                       = "VitroPaste"
	AppID                      = "com.realli07kkk.vitropaste"
	Clipboard      WindowLabel = "clipboard"
	Preference     WindowLabel = "preference"
	Preview        WindowLabel = "clipboard-preview"
	Onboarding     WindowLabel = "onboarding"
	Update         WindowLabel = "update"
	ContextMenu    WindowLabel = "context-menu"
	ContextSubmenu WindowLabel = "context-submenu"
	MacOrigin                  = "vitropaste://app"
	WindowsOrigin              = "https://vitropaste.local"
	PanelRadius                = 22
	PreviewRadius              = 16
)

func LocalURL(origin, raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && u.Scheme+"://"+u.Host == origin && u.Opaque == ""
}

type Rect struct{ X, Y, Width, Height float64 }

func (r Rect) Valid() bool {
	for _, n := range []float64{r.X, r.Y, r.Width, r.Height} {
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > 32768 {
			return false
		}
	}
	return r.Width > 0 && r.Height > 0
}

// 两端在原生窗口线程上接收预览卡片的 CSS 像素坐标。
type Window interface {
	SyncPreviewGlass(Rect, float64)
	Emit(WindowLabel, string, json.RawMessage) error
}

type Message struct {
	Action string
	Rect   Rect
	Dark   bool
}

func Event(name string, payload json.RawMessage) ([]byte, error) {
	return json.Marshal(struct {
		Name    string          `json:"name"`
		Payload json.RawMessage `json:"payload"`
	}{name, payload})
}

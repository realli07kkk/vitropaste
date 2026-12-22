package shell

import (
	"encoding/json"
	"image"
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
	PreviewRadius              = 14
)

func (l WindowLabel) FitsContent() bool {
	return l == Preview || l == ContextMenu || l == ContextSubmenu
}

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
	OpenID                             uint64
	RequestID                          string
	Index                              int
	Patch                              json.RawMessage
	Value, Mode, Path, Password, Field string
	Flag, Confirmed                    bool
	Window                             WindowLabel
	Action                             string
	ID                                 string
	Plain                              bool
	Rect                               Rect
	Dark                               bool
	Markup                             *ImageMarkup
}

// 裁切框和马赛克均使用原图像素坐标。透明图层只覆盖裁切范围，单独裁切时可省略。
type ImageMarkup struct {
	Source   string
	Original bool
	Crop     *image.Rectangle
	Layer    string
	Mosaics  []image.Rectangle
}

func (m Message) IsMarkup() bool {
	return m.Mode == "annotated" || m.Markup != nil
}

// 仅在写回成功后调用。复用原有刷新消息，避免一次额外的 WebView 往返。
func (m Message) NotifyReuse(w Window, hideCopy bool) {
	data := json.RawMessage("null")
	if m.Action == "copy" && !hideCopy && !m.IsMarkup() && m.RequestID != "" {
		data, _ = json.Marshal(m.RequestID)
	}
	w.Emit(Clipboard, "historyChanged", data)
}

// 结果只解除对应请求的忙碌状态；具体错误沿用原生通知与权限提示。
func (m Message) MarkupResult(w Window, success bool) {
	if m.IsMarkup() {
		data, _ := json.Marshal(struct {
			RequestID string
			Success   bool
		}{m.RequestID, success})
		w.Emit(Clipboard, "markupResult", data)
	}
}

func Event(name string, payload json.RawMessage) ([]byte, error) {
	return json.Marshal(struct {
		Name    string          `json:"name"`
		Payload json.RawMessage `json:"payload"`
	}{name, payload})
}

type WindowSpec struct {
	Label         WindowLabel
	Path          string
	Width, Height int
	Focusable     bool
}

var Windows = []WindowSpec{
	{Clipboard, "/", 966, 595, false}, {Preview, "/preview", 360, 310, false},
	{Preference, "/preference", 760, 610, true}, {Onboarding, "/onboarding", 620, 470, true},
	{Update, "/update", 500, 360, true}, {ContextMenu, "/context-menu", 240, 350, false}, {ContextSubmenu, "/context-submenu", 220, 260, false},
}

func Spec(label WindowLabel) (WindowSpec, bool) {
	for _, s := range Windows {
		if s.Label == label {
			return s, true
		}
	}
	return WindowSpec{}, false
}

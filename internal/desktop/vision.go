package desktop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"strings"
	"sync"

	"github.com/realli07kkk/vitropaste/internal/core/vision"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type visionState struct {
	mu, files sync.Mutex
	queue     []imageTarget
	workers   int
	active    map[imageTarget]*visionTask
	events    []VisionEvent
}
type visionTask struct {
	cancel    context.CancelFunc
	requestID string
}
type VisionEvent struct {
	Label                 shell.WindowLabel
	ID, Notice, RequestID string
}

func (e *Engine) VisionBusy(gen uint64, id string, index int) bool {
	q := &e.vision
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.active[imageTarget{gen, id, index}] != nil
}

func (e *Engine) PollVision() []VisionEvent {
	q := &e.vision
	q.mu.Lock()
	defer q.mu.Unlock()
	events := q.events
	q.events = nil
	return events
}
func (e *Engine) cancelVision(id string, index int) {
	q := &e.vision
	q.mu.Lock()
	defer q.mu.Unlock()
	for t, task := range q.active {
		if (id == "" || t.id == id) && (index < 0 || t.index == index) {
			task.cancel()
			if t.id == "" && task.requestID != "" {
				q.events = append(q.events, VisionEvent{Label: shell.Preference, RequestID: task.requestID, Notice: "已取消连接测试"})
			}
			delete(q.active, t)
		}
	}
}

func (e *Engine) visionAction(ctx context.Context, label shell.WindowLabel, m shell.Message) (Outcome, error) {
	var out Outcome
	err := e.Library.With(func(d *library.Data) error {
		t := imageTarget{d.Generation, m.ID, m.Index}
		cfg := vision.Load(d.Layout.Anchor)
		if m.Action == "visionSave" || m.Action == "visionTest" {
			if label != shell.Preference {
				return errors.New("仅可从偏好设置配置图片理解")
			}
			var c vision.Config
			if err := json.Unmarshal(m.Patch, &c); err != nil {
				return errors.New("图片理解配置格式错误")
			}
			c.Model = strings.TrimSpace(c.Model)
			c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
			c.Prompt = strings.TrimSpace(c.Prompt)
			if c.Prompt == "" {
				c.Prompt = vision.DefaultPrompt
			}
			if c.Paste != "rich" {
				c.Paste = "sequence"
			}
			c.Key = strings.TrimSpace(m.Password)
			if c.Key == "" && !m.Flag && c.BaseURL == cfg.BaseURL {
				c.Key = cfg.Key
			}
			if m.Action == "visionTest" {
				if err := c.Validate(); err != nil {
					return err
				}
				t.id = ""
				return e.startVision(t, c, m.RequestID)
			}
			if m.Flag {
				c.Key = ""
				c.Enabled = false
			}
			if err := c.Save(d.Layout.Anchor); err != nil {
				return err
			}
			e.cancelVision("", -1)
			out.Changed = true
			return nil
		}
		if label != shell.Clipboard || m.ID == "" || m.Index < 0 {
			return errors.New("无效的图片操作")
		}
		out.Changed = true
		switch m.Action {
		case "visionCancel":
			e.cancelVision(m.ID, m.Index)
			return nil
		case "visionRemove", "visionEdit":
			e.cancelVision(m.ID, m.Index)
			desc, err := d.Store.Descriptions(ctx, m.ID)
			if err != nil {
				return err
			}
			for _, v := range desc[m.ID] {
				if v.Index != m.Index {
					continue
				}
				if m.Action == "visionRemove" {
					v.Text, v.Model = "", ""
				} else {
					v.Text = strings.TrimSpace(m.Value)
					if v.Text == "" || len(v.Text) > vision.MaxDescription || strings.ContainsRune(v.Text, 0) {
						return errors.New("请填写有效的图片描述")
					}
				}
				return d.Store.SaveDescription(ctx, m.ID, v)
			}
			return sql.ErrNoRows
		default:
			if !cfg.Ready() {
				return errors.New("请先配置 AI 图片理解")
			}
			if _, err := lookupImage(ctx, d, t); err != nil {
				return err
			}
			return e.startVision(t, cfg, "")
		}
	})
	return out, err
}

// 每次点击最多发出一个请求。删除、取消、改配置后，旧任务即使返回也不能提交。
func (e *Engine) startVision(t imageTarget, cfg vision.Config, requestID string) error {
	q := &e.vision
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.active == nil {
		q.active = make(map[imageTarget]*visionTask)
	}
	if prev := q.active[t]; prev != nil {
		if t.id != "" {
			return errors.New("正在理解图片，请稍候")
		}
		// 配置变更后可重新测试，仅允许新请求报告结果。
		prev.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	task := &visionTask{cancel: cancel, requestID: requestID}
	q.active[t] = task
	go func() {
		defer cancel()
		event := VisionEvent{Label: shell.Clipboard, ID: t.id, RequestID: requestID}
		var err error
		if t.id == "" {
			event.Label = shell.Preference
			event.Notice = "测试成功，模型已返回图片描述"
			img := image.NewRGBA(image.Rect(0, 0, 96, 96))
			for y := range 96 {
				for x := range 96 {
					img.SetRGBA(x, y, color.RGBA{40, 125, 230, 255})
				}
			}
			var data []byte
			data, err = vision.Thumbnail(ctx, img)
			if err == nil {
				cfg.Prompt = "请用一个词描述图中颜色。"
				_, err = cfg.Describe(ctx, data)
			}
		} else {
			err = e.describe(ctx, t, task, cfg)
		}
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.active[t] != task {
			return
		}
		delete(q.active, t)
		if err != nil {
			event.Notice = err.Error()
		}
		q.events = append(q.events, event)
	}()
	return nil
}

func (e *Engine) describe(ctx context.Context, t imageTarget, task *visionTask, cfg vision.Config) error {
	src, hash, data, err := e.thumbnail(ctx, t)
	if err != nil {
		return err
	}
	check := func(d *library.Data) error {
		current, err := lookupImage(ctx, d, t)
		if err != nil || current != src || cfg != vision.Load(d.Layout.Anchor) {
			return errSource
		}
		return ctx.Err()
	}
	if err = e.Library.With(check); err != nil {
		return err
	}
	text, err := cfg.Describe(ctx, data)
	if err != nil {
		return err
	}
	if after, err := src.hash(); err != nil || after != hash {
		return errSource
	}
	return e.Library.With(func(d *library.Data) error {
		if err := check(d); err != nil {
			return err
		}
		q := &e.vision
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.active[t] != task {
			return context.Canceled
		}
		return d.Store.SaveDescription(ctx, t.id, storage.ImageDescription{Index: t.index, Hash: hash, Text: text, Model: cfg.Model})
	})
}

// 显式应答编辑和同步校验失败，避免用无关的通用通知结束等待。
func VisionReply(w shell.Window, label shell.WindowLabel, m shell.Message, err error) bool {
	name := "visionEditResult"
	if m.Action == "visionTest" && err != nil {
		name = "visionChanged"
	} else if m.Action != "visionEdit" {
		return false
	}
	result := VisionEvent{Label: label, ID: m.ID, RequestID: m.RequestID}
	if err != nil {
		result.Notice = err.Error()
	}
	data, _ := json.Marshal(result)
	_ = w.Emit(label, name, data)
	return err != nil
}

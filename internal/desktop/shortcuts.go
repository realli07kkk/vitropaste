package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"

	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"github.com/realli07kkk/vitropaste/internal/plugins"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

// 只在原生窗口线程上读写。active 记录真正注册成功的组合，不能用配置值代替。
type ShortcutBindings struct {
	plugins.Bindings
	active map[int]string
	status map[string]shortcutStatus
}
type shortcutStatus struct {
	Value string `json:"value"`
	Error string `json:"error,omitempty"`
}
type shortcutSlot struct {
	id           int
	field, value string
}
type bindKey func(int, string) error

func (b *ShortcutBindings) slots(s *Session) []shortcutSlot {
	cfg := s.Settings().Shortcuts
	slots := []shortcutSlot{{1, "shortcuts.openClipboard", cfg.OpenClipboard}, {2, "shortcuts.openPreference", cfg.OpenPreference}}
	if runtime.GOOS == "windows" {
		v := ""
		if cfg.WinV {
			v = "Win+V"
		}
		slots = append(slots, shortcutSlot{3, "shortcuts.winV", v})
	}
	b.Actions = s.Plugins.Snapshot().Actions()
	for i, a := range b.Actions {
		slots = append(slots, shortcutSlot{plugins.FirstActionID + i, "plugin/" + a.Key, a.Shortcut})
	}
	return slots
}

func (b *ShortcutBindings) Pause(bind bindKey) {
	for id := range b.active {
		_ = bind(id, "")
		delete(b.active, id)
	}
}

func (b *ShortcutBindings) Sync(s *Session, bind bindKey) {
	slots := b.slots(s)
	wanted := make(map[int]string, len(slots))
	for _, slot := range slots {
		wanted[slot.id] = slot.value
	}
	for id, old := range b.active {
		if wanted[id] != old {
			_ = bind(id, "")
			delete(b.active, id)
		}
	}
	if b.active == nil {
		b.active = make(map[int]string)
	}
	b.status = make(map[string]shortcutStatus, len(slots))
	for _, slot := range slots {
		st := shortcutStatus{Value: slot.value}
		if b.active[slot.id] != slot.value {
			if err := bind(slot.id, slot.value); err != nil {
				st.Error = err.Error()
				slog.Warn("shortcut unavailable", "field", slot.field, "error", err)
			} else {
				b.active[slot.id] = slot.value
			}
		}
		b.status[slot.field] = st
	}
}

// 编辑失败时重新应用原配置，包括录制期间暂停的其他快捷键。
func (b *ShortcutBindings) Save(s *Session, label shell.WindowLabel, m shell.Message, bind bindKey) {
	if label != shell.Preference && label != shell.Onboarding {
		return
	}
	err := b.change(s, label, m, bind)
	b.Sync(s, bind)
	if err != nil {
		st := b.status[m.Field]
		if st.Error != "" {
			err = errors.Join(err, errors.New(st.Error))
		}
		st.Error = err.Error()
		b.status[m.Field] = st
	}
}

func (b *ShortcutBindings) change(s *Session, label shell.WindowLabel, m shell.Message, bind bindKey) error {
	if label == shell.Onboarding && m.Field != "shortcuts.openClipboard" {
		return errors.New("invalid onboarding shortcut")
	}
	if m.Field == "shortcuts.winV" && m.Value != "" && m.Value != "Win+V" {
		return errors.New("invalid Win+V binding")
	}
	key, err := platform.ParseShortcut(m.Value)
	if err != nil {
		return err
	}
	var id int
	for _, slot := range b.slots(s) {
		if slot.field == m.Field {
			id = slot.id
			continue
		}
		if other, _ := platform.ParseShortcut(slot.value); key.Key != "" && key == other {
			return fmt.Errorf("shortcut already in use: %s", m.Value)
		}
	}
	if id == 0 {
		return errors.New("shortcut unavailable")
	}
	if b.active == nil {
		b.active = make(map[int]string)
	}
	if b.active[id] != m.Value {
		if b.active[id] != "" {
			if err := bind(id, ""); err != nil {
				return err
			}
			delete(b.active, id)
		}
		if m.Value != "" {
			if err := bind(id, m.Value); err != nil {
				return err
			}
			b.active[id] = m.Value
		}
	}
	if m.Field == "shortcuts.winV" || id < plugins.FirstActionID {
		var value any = m.Value
		if id == 3 {
			value = m.Value != ""
		}
		patch, _ := json.Marshal(map[string]any{"shortcuts": map[string]any{strings.TrimPrefix(m.Field, "shortcuts."): value}})
		return s.Library.With(func(d *library.Data) error { return d.Settings.Update(patch) })
	}
	return s.setPluginShortcut(strings.TrimPrefix(m.Field, "plugin/"), m.Value)
}

func (b *ShortcutBindings) Notify(w shell.Window, label shell.WindowLabel) {
	if label != shell.Preference && label != shell.Onboarding {
		return
	}
	data, _ := json.Marshal(b.status)
	_ = w.Emit(label, "shortcutStatus", data)
}

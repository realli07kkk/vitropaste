package desktop

import (
	"errors"
	"os"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

func TestShortcutRollback(t *testing.T) {
	layout, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(t.Context(), layout, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	s := NewSession(lib, nil, instance.Request{})
	native := map[int]string{}
	bind := func(id int, value string) error {
		if value == "Alt+M" {
			return errors.New("occupied")
		}
		native[id] = value
		return nil
	}
	var b ShortcutBindings
	b.Sync(s, bind)
	orig := native[1]
	if orig == "" {
		t.Fatal("missing default")
	}
	msg := shell.Message{Field: "shortcuts.openClipboard"}
	for _, key := range []string{"Alt+M", native[2], "Option+X"} {
		b.Pause(bind)
		if native[1] != "" || native[2] != "" {
			t.Fatal("recording still intercepted")
		}
		msg.Value = key
		b.Save(s, shell.Preference, msg, bind)
		if native[1] != orig || native[2] == "" || s.Settings().Shortcuts.OpenClipboard != orig || b.status[msg.Field].Error == "" {
			t.Fatal(native, b.status)
		}
	}
	// 用目录占据设置文件名，模拟注册已经成功，但最后的原子替换失败。
	settings := layout.Settings()
	if err = os.Rename(settings, settings+".orig"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(settings, 0700); err != nil {
		t.Fatal(err)
	}
	msg.Value = "Alt+T"
	b.Save(s, shell.Preference, msg, bind)
	if native[1] != orig || s.Settings().Shortcuts.OpenClipboard != orig || b.status[msg.Field].Error == "" {
		t.Fatal("save did not roll back", native, b.status)
	}
	if err = os.Remove(settings); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(settings+".orig", settings); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"Alt+Q", ""} {
		msg.Value = key
		b.Save(s, shell.Preference, msg, bind)
		if native[1] != key || s.Settings().Shortcuts.OpenClipboard != key || b.status[msg.Field].Error != "" {
			t.Fatal(native, b.status)
		}
	}
}

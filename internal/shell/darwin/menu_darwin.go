//go:build !cgo

package darwin

import (
	"encoding/json"
	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	native "github.com/realli07kkk/vitropaste/internal/platform/darwin"
	"github.com/realli07kkk/vitropaste/internal/plugins"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"log/slog"
	"strconv"
)

func (a *app) installSystem() error {
	cfg := a.session.Settings()
	if cfg.General.DockIcon {
		msg(objc.App(), "setActivationPolicy:", 0)
	}
	var err error
	a.keys, err = native.NewHotkeys(func(key uint32) {
		switch key {
		case 1:
			a.toggle()
		case 2:
			a.show(shell.Preference)
		default:
			a.runPlugin(int(key))
		}
	})
	if err != nil {
		return err
	}
	a.bindings = [2]string{cfg.Shortcuts.OpenClipboard, cfg.Shortcuts.OpenPreference}
	for id, binding := range map[uint32]string{1: cfg.Shortcuts.OpenClipboard, 2: cfg.Shortcuts.OpenPreference} {
		if err := a.keys.Bind(id, binding); err != nil {
			slog.Warn("shortcut unavailable", "binding", binding, "error", err)
		}
	}
	menuClass, err := objc.RegisterClass("VitroPasteStatusActions", objc.GetClass("NSObject"), []objc.MethodDef{
		{Cmd: sel("show:"), Fn: func(_ id, _ objc.SEL, _ id) { a.show(shell.Clipboard) }},
		{Cmd: sel("preferences:"), Fn: func(_ id, _ objc.SEL, _ id) { a.show(shell.Preference) }},
		{Cmd: sel("pause:"), Fn: func(_ id, _ objc.SEL, item id) {
			paused := !a.session.Paused()
			a.session.Pause(paused)
			a.syncPause()
		}},
		{Cmd: sel("plugin:"), Fn: func(_ id, _ objc.SEL, item id) { a.runPlugin(int(msg(item, "tag"))) }},
		{Cmd: sel("quit:"), Fn: func(_ id, _ objc.SEL, _ id) { a.quit() }},
	})
	if err != nil {
		return err
	}
	target := msg(id(menuClass), "new")
	menu := msg(alloc("NSMenu"), "initWithTitle:", str(shell.Name))
	for _, v := range [][2]string{{"剪贴板", "show:"}, {"偏好设置", "preferences:"}, {"暂停记录", "pause:"}, {"退出 VitroPaste", "quit:"}} {
		item := msg(alloc("NSMenuItem"), "initWithTitle:action:keyEquivalent:", str(v[0]), sel(v[1]), str(""))
		msg(item, "setTarget:", target)
		msg(menu, "addItem:", item)
		msg(item, "release")
	}
	bar := msg(objc.ClassID("NSStatusBar"), "systemStatusBar")
	a.status = msg(bar, "statusItemWithLength:", float64(-1))
	msg(a.status, "retain")
	button := msg(a.status, "button")
	msg(button, "setToolTip:", str(shell.Name))
	img := msg(objc.ClassID("NSImage"), "imageWithSystemSymbolName:accessibilityDescription:", str("doc.on.clipboard"), str(shell.Name))
	if img != 0 {
		msg(img, "setTemplate:", true)
		msg(button, "setImage:", img)
	} else {
		msg(button, "setTitle:", str("VP"))
	}
	msg(a.status, "setMenu:", menu)
	msg(a.status, "setVisible:", cfg.General.TrayIcon)
	msg(menu, "release")
	a.localizeMenu()
	a.syncPluginMenu()
	a.syncPluginKeys(nil)
	a.last = a.board.Sequence()
	if err := native.SetAutoStart(cfg.General.AutoStart); err != nil {
		slog.Warn("login item sync", "error", err)
	}
	return nil
}

func (a *app) localizeMenu() {
	lang := i18n.Language(a.session.Settings().Appearance.Language)
	labels := []string{lang.Text("剪贴板", "Clipboard"), lang.Text("偏好设置", "Preferences"), lang.Text("暂停记录", "Pause recording"), lang.Text("退出 VitroPaste", "Quit VitroPaste")}
	if a.session.Paused() {
		labels[2] = lang.Text("恢复记录", "Resume recording")
	}
	menu := msg(a.status, "menu")
	for i, label := range labels {
		msg(msg(menu, "itemAtIndex:", i), "setTitle:", str(label))
	}
}

func (a *app) syncPause() {
	a.localizeMenu()
	if w := a.windows[shell.Clipboard]; w != nil {
		w.Emit(w.label, "paused", []byte(strconv.FormatBool(a.session.Paused())))
	}
}

func (a *app) syncPluginMenu() {
	menu := msg(a.status, "menu")
	for int(msg(menu, "numberOfItems")) > 4 {
		msg(menu, "removeItemAtIndex:", 4)
	}
	target := msg(msg(menu, "itemAtIndex:", 0), "target")
	for i, act := range a.session.Plugins.Snapshot().Actions() {
		item := msg(alloc("NSMenuItem"), "initWithTitle:action:keyEquivalent:", str(act.Title), sel("plugin:"), str(""))
		msg(item, "setTag:", plugins.FirstActionID+i)
		msg(item, "setTarget:", target)
		msg(menu, "addItem:", item)
		msg(item, "release")
	}
}

func (a *app) bindPluginKey(id int, value string) error { return a.keys.Bind(uint32(id), value) }
func (a *app) syncPluginKeys(w *window) {
	if err := a.pluginBindings.Reset(a.session.Plugins.Snapshot().Actions(), a.bindPluginKey); err != nil {
		if w != nil {
			a.report(w, err)
		} else {
			slog.Warn("plugin shortcut", "error", err)
		}
	}
}
func (a *app) runPlugin(id int) {
	if key := a.pluginBindings.Key(id); key != "" {
		if err := a.session.Plugins.Start(key); err != nil {
			a.report(a.windows[shell.Clipboard], err)
		}
	}
}
func (a *app) pollPlugin() {
	notice, changed := a.session.PollPlugin(a.board)
	if notice == "" {
		return
	}
	data, _ := json.Marshal(notice)
	for _, w := range []*window{a.windows[shell.Clipboard], a.windows[shell.Preference]} {
		if w != nil {
			w.Emit(w.label, "notice", data)
		}
	}
	if changed {
		a.changed()
	}
}

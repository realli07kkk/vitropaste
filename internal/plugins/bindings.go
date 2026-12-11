package plugins

import "errors"

// 原生壳保留 1–3 给内置快捷键。菜单和热键共享同一份命令顺序。
const FirstActionID = 100

type Bindings struct{ Actions []Action }

func (b *Bindings) Reset(actions []Action, bind func(int, string) error) error {
	for i, a := range b.Actions {
		if a.Shortcut != "" {
			_ = bind(FirstActionID+i, "")
		}
	}
	b.Actions = actions
	var failures []error
	for i, a := range actions {
		if a.Shortcut != "" {
			if err := bind(FirstActionID+i, a.Shortcut); err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}
func (b Bindings) Key(id int) string {
	i := id - FirstActionID
	if i < 0 || i >= len(b.Actions) {
		return ""
	}
	return b.Actions[i].Key
}

package shell

import "encoding/json"

func (l WindowLabel) IsMenu() bool {
	return l == ContextMenu || l == ContextSubmenu
}

// Opening 属于单个原生窗口。复用页面时，同一条记录再次打开也会获得新的编号。
type Opening struct {
	OpenID uint64 `json:"openID"`
	ID     string `json:"id,omitempty"`
}

func (o *Opening) Begin(label WindowLabel, selected string) {
	o.OpenID++
	o.ID = ""
	if label.IsMenu() {
		o.ID = selected
	}
}

func (o *Opening) Cancel() {
	o.OpenID++
	o.ID = ""
}

func (o Opening) Payload() json.RawMessage {
	data, _ := json.Marshal(o)
	return data
}

func (o Opening) AcceptMenu(m Message, selected string) bool {
	return o.ID != "" && o.OpenID == m.OpenID && o.ID == m.ID && selected == o.ID
}

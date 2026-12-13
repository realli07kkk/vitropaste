package shell

import "testing"

func TestMenuRejectsStaleAction(t *testing.T) {
	for _, label := range []WindowLabel{ContextMenu, ContextSubmenu} {
		var o Opening
		o.Begin(label, "A")
		m := Message{ID: "A", OpenID: o.OpenID, Action: "paste"}
		if !o.AcceptMenu(m, "A") || o.AcceptMenu(m, "B") {
			t.Fatal(label, "selection")
		}
		o.Begin(label, "B")
		if o.AcceptMenu(m, "B") {
			t.Fatal(label, "old target")
		}
		m.ID = "B"
		if o.AcceptMenu(m, "B") {
			t.Fatal(label, "old opening")
		}
		m.OpenID = o.OpenID
		if !o.AcceptMenu(m, "B") {
			t.Fatal(label, "new opening")
		}
		o.Cancel()
		if o.AcceptMenu(m, "B") {
			t.Fatal(label, "closed menu")
		}
	}
}

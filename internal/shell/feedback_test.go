package shell

import (
	"encoding/json"
	"testing"
)

type feedbackWindow struct {
	Window
	calls      int
	label      WindowLabel
	name, data string
}

func (w *feedbackWindow) Emit(label WindowLabel, name string, data json.RawMessage) error {
	w.calls++
	w.label, w.name, w.data = label, name, string(data)
	return nil
}

func TestReuseFeedback(t *testing.T) {
	for _, tc := range []struct {
		msg  Message
		hide bool
		want string
	}{
		{Message{Action: "copy", RequestID: "123"}, false, `"123"`},
		{Message{Action: "copy", RequestID: "123"}, true, "null"},
		{Message{Action: "copy", Mode: "annotated", RequestID: "123"}, false, "null"},
		{Message{Action: "copy"}, false, "null"},
		{Message{Action: "paste", RequestID: "123"}, false, "null"},
	} {
		w := new(feedbackWindow)
		tc.msg.NotifyReuse(w, tc.hide)
		if w.calls != 1 || w.label != Clipboard || w.name != "historyChanged" || w.data != tc.want {
			t.Fatal(tc, w)
		}
	}
}

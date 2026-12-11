package desktop

import (
	"encoding/json"
	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

func (s *Session) Geometry(label shell.WindowLabel) (r shell.Rect) {
	s.Library.With(func(d *library.Data) error {
		raw, err := os.ReadFile(filepath.Join(d.Layout.Root, "state", runtime.GOOS+"-"+string(label)+".json"))
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, &r)
	})
	return r
}
func (s *Session) Remember(label shell.WindowLabel, r shell.Rect) {
	if !r.Valid() {
		return
	}
	s.Library.With(func(d *library.Data) error {
		return atomicfile.Write(filepath.Join(d.Layout.Root, "state", runtime.GOOS+"-"+string(label)+".json"), func(w io.Writer) error { return json.NewEncoder(w).Encode(r) })
	})
}

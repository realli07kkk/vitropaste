package darwin

import (
	"bytes"
	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/platform"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivatePasteboard(t *testing.T) {
	if os.Getenv("VITROPASTE_NATIVE_TEST") != "1" {
		t.Skip("requires a macOS desktop session")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := objc.Load(objc.AppKit); err != nil {
		t.Fatal(err)
	}
	l, err := paths.Resolve(t.TempDir(), "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(t.Context(), l, "zh")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	e := desktop.Engine{Library: lib}
	objc.AutoreleasePool(func() {
		board := &Board{send(class("NSPasteboard"), "pasteboardWithUniqueName")}
		defer send(board.pb, "releaseGlobally")
		cfg := settings.Defaults("zh").Clipboard.Capture
		seq := board.Sequence()
		payload := platform.Payload{Kind: clipboard.Text, Text: clipboard.TextPayload{Plain: "集成测试", HTML: "<b>集成测试</b>"}}
		if err := board.Write(payload); err != nil {
			t.Fatal(err)
		}
		got, err := board.Read(cfg)
		if err != nil || got.Text != payload.Text || board.Sequence() == seq {
			t.Fatal(got.Text, err)
		}
		rec, err := e.Capture(t.Context(), board)
		if err != nil || rec.ID == "" {
			t.Fatal(rec, err)
		}
		if err = e.Write(t.Context(), board, rec.ID, false); err != nil {
			t.Fatal(err)
		}
		rec, err = e.Capture(t.Context(), board)
		if err != nil || rec.ID != "" {
			t.Fatal("writeback collected", rec, err)
		}
		file := filepath.Join(t.TempDir(), "sample.txt")
		if err = os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if err = board.Write(platform.Payload{Kind: clipboard.Files, Files: []clipboard.File{{Path: file}}}); err != nil {
			t.Fatal(err)
		}
		got, err = board.Read(cfg)
		if err != nil || len(got.Files) != 1 || got.Files[0].Path != file {
			t.Fatal(got.Files, err)
		}
		png := []byte("fixture raw PNG bytes")
		if err = board.Write(platform.Payload{Kind: clipboard.Image, PNG: png}); err != nil {
			t.Fatal(err)
		}
		got, err = board.Read(cfg)
		if err != nil || !bytes.Equal(got.PNG, png) {
			t.Fatal(got.Kind, err)
		}
	})
}

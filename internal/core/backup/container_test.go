package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/paths"
)

func TestExportPreflight(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder"+Extension)
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, pass string }{{"", ""}, {"wrong.zip", ""}, {folder, ""}, {filepath.Join(dir, "short"), "七个字符不够长"}} {
		if _, err := Export(t.Context(), paths.Layout{}, nil, nil, tc.path, tc.pass, "test"); err == nil {
			t.Fatal(tc)
		}
	}
	if s, err := exportPath("new", "八个字符正好够长"); err != nil || s != "new"+Extension {
		t.Fatal(s, err)
	}
}
func TestPayloadCapacityAndCancellation(t *testing.T) {
	data := bytes.Repeat([]byte("a"), 4<<20)
	b, err := readPayload(t.Context(), bytes.NewReader(data), int64(len(data)), 16)
	if err != nil || cap(b) != len(data)+16 || !bytes.Equal(b, data) {
		t.Fatal(cap(b), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = readPayload(ctx, nil, 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func BenchmarkPayload64MiB(b *testing.B) {
	raw := make([]byte, 64<<20)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := readPayload(b.Context(), bytes.NewReader(raw), int64(len(raw)), 16); err != nil {
			b.Fatal(err)
		}
	}
}

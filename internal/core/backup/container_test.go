package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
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
	b, release, err := readPayload(t.Context(), bytes.NewReader(data), int64(len(data)), 16)
	if err != nil || cap(b) != len(data)+16 || !bytes.Equal(b, data) {
		t.Fatal(cap(b), err)
	}
	release()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err = readPayload(ctx, nil, 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func BenchmarkPayload64MiB(b *testing.B) {
	raw := make([]byte, 64<<20)
	b.ReportAllocs()
	for b.Loop() {
		_, release, err := readPayload(b.Context(), bytes.NewReader(raw), int64(len(raw)), 16)
		if err != nil {
			b.Fatal(err)
		}
		release()
	}
}

func TestLargeEncryptedRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("大包映射")
	}
	dir := t.TempDir()
	name := filepath.Join(dir, "large.zip")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, err := z.CreateHeader(&zip.FileHeader{Name: "bulk", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	block := bytes.Repeat([]byte("x"), 1<<20)
	for range 33 {
		if _, err = w.Write(block); err != nil {
			t.Fatal(err)
		}
	}
	if err = errors.Join(z.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(name + Extension)
	if err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(writeContainer(t.Context(), out, name, "password"), out.Close()); err != nil {
		t.Fatal(err)
	}
	if err = readArchive(t.Context(), out.Name(), "password", func(reader *zip.Reader) error {
		r, err := reader.File[0].Open()
		if err != nil {
			return err
		}
		defer r.Close()
		n, err := io.Copy(io.Discard, r)
		if n != 33<<20 {
			t.Fatal(n)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err = readPayload(t.Context(), bytes.NewReader(block), heapPayloadLimit+1, 0); err == nil {
		t.Fatal("未拒绝截断的载荷")
	}
}

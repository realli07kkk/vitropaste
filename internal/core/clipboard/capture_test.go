package clipboard

import (
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zeebo/blake3"
)

func TestTextRepresentations(t *testing.T) {
	p := TextPayload{Plain: "  重庆银行  ", HTML: " <b>重庆银行</b> ", RTF: `{\rtf1 sample}`}
	for _, tc := range []struct {
		order        []TextFormat
		content, sub string
	}{
		{DefaultTextPolicy().Order, p.HTML, "html"}, {[]TextFormat{RTF, PlainText}, p.RTF, "rtf"}, {[]TextFormat{PlainText}, p.Plain, ""},
	} {
		e, ok := PrepareText(p, TextPolicy{Order: tc.order})
		if !ok || e.Content != tc.content || e.SubKind != tc.sub || *e.SearchText != p.Plain || *e.Summary != "重庆银行" || *e.Size != int64(len(e.Content)) {
			t.Fatalf("unexpected entry: %+v", e)
		}
	}
	if _, ok := PrepareText(TextPayload{Plain: " ", HTML: "<br>"}, DefaultTextPolicy()); ok {
		t.Fatal("empty plain collected")
	}
	policy := DefaultTextPolicy()
	policy.MaxBytes = 3
	if _, ok := PrepareText(TextPayload{Plain: "你好"}, policy); ok {
		t.Fatal("limit ignored")
	}
	s := strings.Repeat("🙂", 260)
	e, ok := PrepareText(TextPayload{Plain: s}, DefaultTextPolicy())
	if !ok || *e.Summary != strings.Repeat("🙂", 256) || e.Content != s {
		t.Fatal("summary truncation")
	}
}

func TestSensitivePolicy(t *testing.T) {
	for _, s := range []string{"-----BEGIN RSA PRIVATE KEY-----", "ghp_" + strings.Repeat("a", 36), "xoxb-" + strings.Repeat("x", 20),
		"AKIA" + strings.Repeat("X", 16), "eyJ" + strings.Repeat("z", 10) + "." + strings.Repeat("a", 10) + "." + strings.Repeat("b", 10),
		`{"api_key":"` + strings.Repeat("x", 24) + `"}`} {
		policy := DefaultTextPolicy()
		e, ok := PrepareText(TextPayload{Plain: s}, policy)
		if !ok || !e.Sensitive {
			t.Fatal("sensitive text not marked")
		}
		policy.CollectSecrets = false
		if _, ok := PrepareText(TextPayload{Plain: s}, policy); ok {
			t.Fatal("sensitive text collected with collection disabled")
		}
	}
	for _, s := range []string{"api_key=short", "#deadbeef", strings.Repeat("abc", 50)} {
		if ContainsSecret(s) {
			t.Fatal("ordinary text marked sensitive")
		}
	}
}
func TestSubKindsAndFiles(t *testing.T) {
	dir := t.TempDir()
	for input, want := range map[string]string{"www.example.com": "url", "user+tag@example.org": "email", "#abcdef": "color", "rgb(12 34 56)": "color", "linear-gradient(white, black)": "color", "rgb(1); color(red)": "", "rgb(url(x))": "", dir: "path", "relative.txt": ""} {
		e, ok := PrepareText(TextPayload{Plain: input}, DefaultTextPolicy())
		if !ok || e.SubKind != want {
			t.Errorf("subkind %q = %q", input, e.SubKind)
		}
	}
	files := []File{{Path: dir, Directory: true}, {Path: filepath.Join(dir, "现场.md")}}
	e, ok := PrepareFiles(files)
	if !ok || e.Content != dir+"\n"+files[1].Path || *e.SearchText != filepath.Base(dir)+"\n现场.md" || *e.FileTypes != "d,f" || e.Summary != nil {
		t.Fatal(e)
	}
}
func TestWritebackConsumption(t *testing.T) {
	const content = "正文"
	sum := blake3.Sum256([]byte("text:" + content))
	if Fingerprint(Text, content) != hex.EncodeToString(sum[:]) || Fingerprint(Text, content) == Fingerprint(Files, content) {
		t.Fatal("incorrect fingerprint")
	}
	var g WritebackGuard
	g.Suppress(Text, content)
	g.Suppress(Text, content)
	if g.Consume(Files, content) || g.Consume(Text, "other") || !g.Consume(Text, content) || !g.Consume(Text, content) || g.Consume(Text, content) {
		t.Fatal("incorrect writeback count")
	}
	g.pending = []pendingWrite{{hashes: []string{Fingerprint(Text, content)}, expires: time.Now().Add(-time.Second)}}
	if g.Consume(Text, content) || len(g.pending) != 0 {
		t.Fatal("expired writeback survived")
	}
}

func TestCodeAndRichSemantics(t *testing.T) {
	const code = "    first()\n    second()\n"
	entry, ok := PrepareText(TextPayload{Plain: code}, DefaultTextPolicy())
	if !ok || entry.Content != code || *entry.SearchText != code {
		t.Fatal(entry)
	}
	for plain, want := range map[string]string{"https://example.org": "url", "#abc": "color"} {
		e, ok := PrepareText(TextPayload{Plain: plain, HTML: "<b>" + plain + "</b>"}, DefaultTextPolicy())
		if !ok || e.SubKind != "html" || SemanticKind(e.SubKind, *e.SearchText) != want {
			t.Fatal(e)
		}
	}
}

func TestWritebackSequenceSurvivesModalWindow(t *testing.T) {
	var g WritebackGuard
	g.SuppressWrite(10, Text, "same")
	g.pending[0].expires = time.Now().Add(-time.Minute)
	if !g.ConsumeWrite(10, Text, "same") {
		t.Fatal("延迟回调重复入库")
	}
	for i := range 1000 {
		g.SuppressWrite(uint64(i+1), Text, "same")
	}
	if len(g.pending) > 4 || g.ConsumeWrite(1001, Text, "same") {
		t.Fatal("未按序列淘汰")
	}
}

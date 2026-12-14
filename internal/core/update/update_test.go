package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDefaultUpdateSource(t *testing.T) {
	if _, err := Configured(); err != nil {
		t.Fatal("默认构建应可直接检查 GitHub Releases", err)
	}
	// 配置过签名源的构建不能在公钥缺失时静默切换来源。
	old := StableURL
	t.Cleanup(func() { StableURL = old })
	StableURL = "https://example.invalid/feed"
	if _, err := Configured(); err == nil {
		t.Fatal("未拒绝缺少公钥的自定义更新源")
	}
}

func TestSignedInstaller(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	blob := "dummy local installer"
	h := sha256.Sum256([]byte(blob))
	r := Release{"0.2.0", "test", map[string]Asset{"darwin-arm64": {"https://example.invalid/package", hex.EncodeToString(h[:])}}}
	raw, _ := json.Marshal(r)
	sig := ed25519.Sign(priv, raw)
	c := Client{pub, &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		data := []byte(blob)
		if req.URL.Path == "/feed" {
			data, _ = json.Marshal(Signed{raw, base64.StdEncoding.EncodeToString(sig)})
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}, "darwin-arm64"}
	ctx := context.Background()
	v, err := c.Check(ctx, "0.1.0", []string{"https://example.invalid/feed"})
	if err != nil || v == nil {
		t.Fatal(v, err)
	}
	dir := t.TempDir()
	path, err := c.Download(ctx, *v, dir)
	if err != nil {
		t.Fatal(err)
	}
	blob = "tampered"
	if _, err = c.Download(ctx, *v, dir); err == nil {
		t.Fatal("accepted tampered binary")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "dummy local installer" {
		t.Fatal(string(got), err)
	}
	sig[0] ^= 1
	if _, err = c.Check(ctx, "0.1.0", []string{"https://example.invalid/feed"}); err == nil {
		t.Fatal("accepted invalid signature")
	}
}

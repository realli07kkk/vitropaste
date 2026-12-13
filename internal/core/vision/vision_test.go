package vision

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultsAndSavedConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := Load(dir)
	if cfg.API != "responses" || cfg.BaseURL != "https://api.deepseek.com" || cfg.endpoint() != "https://api.deepseek.com/responses" || cfg.Model != "deepseek-flash" || cfg.Enabled || cfg.Key != "" {
		t.Fatalf("unexpected defaults %s %s %s", cfg.API, cfg.endpoint(), cfg.Model)
	}
	cfg.Enabled, cfg.Key = true, "test"
	if !cfg.Ready() {
		t.Fatal("DeepSeek defaults should only require enabling and adding a key")
	}
	cfg.API, cfg.BaseURL, cfg.Model = "chat", "https://example.org/v1", "other"
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	if got := Load(dir); got != cfg || got.endpoint() != "https://example.org/v1/chat/completions" {
		t.Fatal("saved configuration was replaced")
	}
}

func TestThumbnailAndRequestLimit(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2600, 2200))
	for i := 0; i < len(img.Pix); i += 4 {
		n := rand.Uint32()
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(n), byte(n>>8), byte(n>>16), 255
	}
	data, err := Thumbnail(t.Context(), img)
	if err != nil || len(data) > 3_000_000 {
		t.Fatal(len(data), err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 2048 || cfg.Width < 1000 || cfg.Height*26-cfg.Width*22 > 26 {
		t.Fatal(cfg, err)
	}
	for _, api := range []string{"chat", "responses"} {
		c := Config{API: api, Model: "test", Prompt: DefaultPrompt}
		b, err := c.body(data)
		if err != nil || len(b) > 3_000_000 {
			t.Fatal(len(b), err)
		}
		if _, err = c.body(make([]byte, 3_000_001)); err == nil {
			t.Error("accepted oversized file")
		}
		c.Prompt = strings.Repeat("词", 1_000_000)
		if _, err = c.body(data); err == nil {
			t.Error("accepted oversized request")
		}
	}
}

func TestProtocols(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	var original bytes.Buffer
	png.Encode(&original, img)
	data, err := Thumbnail(t.Context(), img)
	if err != nil || bytes.Equal(data, original.Bytes()) {
		t.Fatal("expected re-encoded image", err)
	}
	for _, api := range []string{"chat", "responses"} {
		t.Run(api, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var obj map[string]any
				if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer private" || json.Unmarshal(raw, &obj) != nil || obj["model"] != "model" || len(obj) != 2 {
					t.Errorf("request %s", raw)
				}
				if api == "chat" {
					if r.URL.Path != "/custom/v1/chat/completions" || !bytes.Contains(raw, []byte(`"image_url":{"url":"data:image/png;base64,`)) || obj["messages"] == nil {
						t.Error(string(raw))
					}
					io.WriteString(w, `{"choices":[{"message":{"content":"说明"}}]}`)
				} else {
					if r.URL.Path != "/custom/v1/responses" || !bytes.Contains(raw, []byte(`"image_url":"data:image/png;base64,`)) || obj["input"] == nil {
						t.Error(string(raw))
					}
					io.WriteString(w, `{"output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":"说明"}]}]}`)
				}
			}))
			defer srv.Close()
			c := Config{API: api, BaseURL: srv.URL + "/custom/v1/", Key: "private", Model: "model", Prompt: "test"}
			got, err := c.Describe(context.Background(), data)
			if err != nil || got != "说明" {
				t.Fatal(got, err)
			}
		})
	}
}

func TestLoadRetriesDamagedConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vision.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if Load(dir).Model != DefaultModel {
		t.Fatal("missing fallback")
	}
	if err := os.WriteFile(path, []byte(`{"model":"recovered"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := Load(dir).Model; got != "recovered" {
		t.Fatal("stale config after read failure", got)
	}
}

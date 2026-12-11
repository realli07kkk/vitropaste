// 独立插件示例，仅依赖 Go 标准库。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
)

func main() {
	if err := generate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate() error {
	var request struct {
		Protocol int    `json:"protocolVersion"`
		Command  string `json:"command"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&request); err != nil {
		return err
	}
	out := json.NewEncoder(os.Stdout)
	if request.Protocol != 1 || request.Command != "generate" {
		return out.Encode(map[string]any{"status": "error", "code": "unknown-command", "message": "Unsupported request"})
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 40, G: 100, B: 220, A: 255}), image.Point{}, draw.Src)
	var body bytes.Buffer
	if err := png.Encode(&body, img); err != nil {
		return err
	}
	if err := out.Encode(map[string]any{"status": "ok", "type": "image/png", "size": body.Len()}); err != nil {
		return err
	}
	_, err := body.WriteTo(os.Stdout)
	return err
}

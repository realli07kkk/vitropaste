package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os/exec"
	"time"
)

const maxPNG = 32 << 20
const maxHeader = 8192

type Result struct {
	PNG                  []byte
	SourceID, SourceName string
	Err                  error
}

type response struct {
	Status     string `json:"status"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	Type       string `json:"type"`
	Size       int    `json:"size"`
	SourceID   string `json:"sourceId"`
	SourceName string `json:"sourceName"`
}

type limitedOutput struct{ buf bytes.Buffer }

func (o *limitedOutput) Write(data []byte) (int, error) {
	if len(data) > maxPNG+maxHeader+1-o.buf.Len() {
		return 0, errors.New("plugin output exceeds limit")
	}
	return o.buf.Write(data)
}
func parseOutput(data []byte) (Result, error) {
	header, body, ok := bytes.Cut(data, []byte{'\n'})
	if !ok || len(header) > maxHeader {
		return Result{}, errors.New("invalid plugin response header")
	}
	var h response
	if err := json.Unmarshal(header, &h); err != nil {
		return Result{}, err
	}
	if h.Status == "error" && identifier.MatchString(h.Code) && len(body) == 0 {
		return Result{}, fmt.Errorf("%s: %s", h.Code, h.Message)
	}
	if h.Status != "ok" || h.Type != "image/png" || h.Size != len(body) || len(body) == 0 || len(body) > maxPNG {
		return Result{}, errors.New("invalid plugin response payload")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	if int64(cfg.Width) > (24<<20)/int64(cfg.Height) {
		return Result{}, errors.New("plugin image exceeds pixel limit")
	}
	if _, err := png.Decode(bytes.NewReader(body)); err != nil {
		return Result{}, err
	}
	return Result{PNG: body, SourceID: h.SourceID, SourceName: h.SourceName}, nil
}
func run(ctx context.Context, p Plugin, c Command) (Result, error) {
	entry, _, err := localFile(p.folder, p.Entrypoints[targetPlatform()])
	if err != nil {
		return Result{}, err
	}
	request, err := json.Marshal(struct {
		Version int    `json:"protocolVersion"`
		Command string `json:"command"`
	}{Protocol, c.ID})
	if err != nil {
		return Result{}, err
	}
	cmd := exec.CommandContext(ctx, entry)
	configureProcess(cmd)
	cmd.Dir = p.folder
	cmd.Stdin = bytes.NewReader(append(request, '\n'))
	var stdout limitedOutput
	cmd.Stdout = &stdout
	cmd.WaitDelay = time.Second
	// 插件可自行记录诊断，协议错误通过标准输出的结构化响应上报。
	cmd.Stderr = io.Discard
	err = cmd.Run()
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		return Result{}, err
	}
	result, err := parseOutput(stdout.buf.Bytes())
	if result.SourceID == "" {
		result.SourceID = "plugin:" + p.ID
		result.SourceName = p.Name
	}
	if result.SourceName == "" {
		result.SourceName = result.SourceID
	}
	return result, err
}

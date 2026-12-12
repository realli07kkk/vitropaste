// Package fileimage 按需从原文件生成预览，不向历史图片库写入副本。
package fileimage

import (
	"context"
	"os"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
)

// 快速翻页时限制同时解码的原图数量。
var decoders = make(chan struct{}, 2)

func PNG(ctx context.Context, path string, thumbnail bool, maxBytes int64) []byte {
	edge := 1280
	if thumbnail {
		edge = 300
	}
	return ScaledPNG(ctx, path, edge, maxBytes)
}

// ScaledPNG 限制长边，列表、预览和图片理解分别传入自己的尺寸。
func ScaledPNG(ctx context.Context, path string, edge int, maxBytes int64) []byte {
	if edge <= 0 || !clipboard.ImageFileCandidate(path) {
		return nil
	}
	select {
	case decoders <- struct{}{}:
		defer func() { <-decoders }()
	case <-ctx.Done():
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || (maxBytes > 0 && info.Size() > maxBytes) {
		return nil
	}
	return render(path, edge)
}

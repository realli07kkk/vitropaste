// Package transfer 把数据操作的实际阶段交给调用方，后台线程不接触窗口。
package transfer

import (
	"context"
	"sync/atomic"
)

type Stage uint32

const (
	Prepare Stage = iota + 1
	Process
	Commit
)

type progressKey struct{}

// 只保留最新阶段。多个阶段在一次桌面事件循环内结束时无需补播。
type Progress struct{ current atomic.Uint32 }

func (p *Progress) Track(ctx context.Context) context.Context {
	p.current.Store(uint32(Prepare))
	return context.WithValue(ctx, progressKey{}, p)
}

func (p *Progress) Current() Stage { return Stage(p.current.Load()) }

func Report(ctx context.Context, stage Stage) {
	if p, ok := ctx.Value(progressKey{}).(*Progress); ok {
		p.current.Store(uint32(stage))
	}
}

package windows

import (
	"errors"
	"testing"
	"time"
)

type testClipboard struct {
	seq, afterClose uint64
	owner           bool
	closes          int
	closeErr        error
}

func (b *testClipboard) Sequence() uint64 { return b.seq }
func (b *testClipboard) closeClipboard() error {
	b.closes++
	b.seq = b.afterClose
	return b.closeErr
}
func (b *testClipboard) ownsClipboard() bool { return b.owner }

func TestPublishOpenedUsesFinalSequence(t *testing.T) {
	// Win11 实测文本写入后为 192，关闭时系统补齐格式后为 195。其他格式也可能不变。
	for _, final := range []uint64{195, 192, 193} {
		b := &testClipboard{seq: 190, afterClose: final, owner: true}
		seq, err := publishOpened(b, 190, func() error {
			b.seq = 192
			return nil
		})
		if err != nil || seq != final || b.closes != 1 {
			t.Fatalf("关闭后序号 %d，返回 %d，关闭 %d 次，错误 %v", final, seq, b.closes, err)
		}
		now := time.Now()
		deadline := now.Add(time.Second)
		if ready, err := pasteReady(seq, b.Sequence(), false, true, now, deadline, deadline); !ready || err != nil {
			t.Fatalf("本次写回应允许粘贴: %v", err)
		}
		b.seq++
		if ready, err := pasteReady(seq, b.Sequence(), false, true, now, deadline, deadline); ready || !errors.Is(err, errClipboardChanged) {
			t.Fatalf("后续复制应取消粘贴: %v", err)
		}
	}
}

func TestPublishOpenedRejectsInvalidWrite(t *testing.T) {
	writeErr, closeErr := errors.New("write failed"), errors.New("close failed")
	for _, tc := range []struct {
		name                     string
		seq, afterClose          uint64
		owner                    bool
		writeErr, closeErr, want error
	}{
		{"replaced before write", 191, 191, true, nil, nil, errClipboardChanged},
		{"write failed", 190, 192, true, writeErr, nil, writeErr},
		{"close failed", 190, 192, true, nil, closeErr, closeErr},
		{"owner changed on close", 190, 196, false, nil, nil, errClipboardChanged},
		{"sequence unavailable", 190, 0, true, nil, nil, errClipboardChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &testClipboard{seq: tc.seq, afterClose: tc.afterClose, owner: tc.owner, closeErr: tc.closeErr}
			seq, err := publishOpened(b, 190, func() error {
				if tc.seq != 190 || b.closes != 0 {
					t.Fatal("剪贴板已变化或关闭，仍尝试写入")
				}
				return tc.writeErr
			})
			if !errors.Is(err, tc.want) || seq != 0 || b.closes != 1 {
				t.Fatalf("返回序号 %d，关闭 %d 次，错误 %v，预期 %v", seq, b.closes, err, tc.want)
			}
		})
	}
}

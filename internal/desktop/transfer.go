package desktop

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/realli07kkk/vitropaste/internal/core/transfer"
	"github.com/realli07kkk/vitropaste/internal/shell"
)

// 窗口和完成回调只在原生线程使用。退出时取消后台 I/O，等待暂存文件清理完毕。
type transferJob struct {
	label  shell.WindowLabel
	cancel context.CancelFunc
	done   chan struct{}
	finish func()
	update func()
}

func (s *Session) TransferActive(label shell.WindowLabel) bool {
	return s.transfer != nil && s.transfer.label == label
}

func (s *Session) Dispatch(w shell.Window, label shell.WindowLabel, m shell.Message, finish func(Outcome, error)) {
	switch m.Action {
	case "import", "export", "legacy", "move", "resetLocation", "collectLogs":
	default:
		result, err := s.Apply(context.Background(), label, m)
		finish(result, err)
		return
	}
	if s.transfer != nil {
		finish(Outcome{}, errors.New("已有数据操作正在进行，请稍候"))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &transferJob{label: label, cancel: cancel, done: make(chan struct{})}
	s.transfer = job
	w.Emit(label, "transferBusy", json.RawMessage("true"))
	if m.Action != "collectLogs" {
		var progress transfer.Progress
		ctx = progress.Track(ctx)
		var sent transfer.Stage
		job.update = func() {
			if stage := progress.Current(); stage != sent {
				sent = stage
				data, _ := json.Marshal(struct {
					Action string
					Stage  transfer.Stage
				}{m.Action, stage})
				w.Emit(label, "transferStage", data)
			}
		}
	}
	pending := s.PendingBackup()
	var result Outcome
	var err error
	job.finish = func() {
		w.Emit(label, "transferBusy", json.RawMessage("false"))
		if err == nil && m.Action == "import" {
			s.clearPendingBackup(pending)
		}
		finish(result, err)
	}
	go func() {
		defer close(job.done)
		result, err = s.Apply(ctx, label, m)
	}()
}

func (s *Session) pollTransfer() {
	if job := s.transfer; job != nil {
		select {
		case <-job.done:
			s.transfer = nil
			job.cancel()
			job.finish()
		default:
			if job.update != nil {
				job.update()
			}
		}
	}
}

func (s *Session) StopTransfer() {
	if job := s.transfer; job != nil {
		job.cancel()
		<-job.done
		s.transfer = nil
	}
}

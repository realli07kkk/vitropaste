package sound

import (
	"bytes"
	_ "embed"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
	"github.com/hajimehoshi/go-mp3"
)

//go:embed copy.mp3
var sample []byte
var load = sync.OnceValues(func() (*oto.Context, []byte) {
	decoder, err := mp3.NewDecoder(bytes.NewReader(sample))
	if err != nil {
		slog.Warn("copy sound", "error", err)
		return nil, nil
	}
	pcm, err := io.ReadAll(decoder)
	if err != nil {
		return nil, nil
	}
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{SampleRate: decoder.SampleRate(), ChannelCount: 2, Format: oto.FormatSignedInt16LE})
	if err != nil {
		slog.Warn("audio output", "error", err)
		return nil, nil
	}
	<-ready
	return ctx, pcm
})

func Play() {
	go func() {
		ctx, pcm := load()
		if ctx == nil {
			return
		}
		p := ctx.NewPlayer(bytes.NewReader(pcm))
		defer p.Close()
		p.Play()
		for p.IsPlaying() {
			time.Sleep(20 * time.Millisecond)
		}
	}()
}

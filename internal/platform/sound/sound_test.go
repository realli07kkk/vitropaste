package sound

import (
	"bytes"
	"github.com/hajimehoshi/go-mp3"
	"io"
	"testing"
)

func TestEmbeddedSound(t *testing.T) {
	d, err := mp3.NewDecoder(bytes.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	n, err := io.Copy(io.Discard, d)
	if err != nil || d.SampleRate() != 44100 || n < 4000 {
		t.Fatal(n, err)
	}
}

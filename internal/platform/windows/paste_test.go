package windows

import (
	"testing"
	"time"
)

func TestPasteReady(t *testing.T) {
	start := time.Now()
	for _, tc := range []struct {
		name          string
		seq           uint64
		alt, focus    bool
		ms            int
		ready, failed bool
	}{
		{"immediate", 12, false, true, 0, true, false},
		{"alt held", 12, true, true, 20, false, false},
		{"focus pending", 12, false, false, 30, false, false},
		{"replaced", 13, false, true, 45, false, true},
		{"unavailable", 0, false, true, 0, false, true},
		{"alt expired", 12, true, true, 180, false, true},
		{"late focus", 12, false, true, 521, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := pasteReady(12, tc.seq, tc.alt, tc.focus, start.Add(time.Duration(tc.ms)*time.Millisecond), start.Add(180*time.Millisecond), start.Add(520*time.Millisecond))
			if ok != tc.ready || (err != nil) != tc.failed {
				t.Fatal(ok, err)
			}
		})
	}
}

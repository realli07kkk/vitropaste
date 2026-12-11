package instance

import (
	"path/filepath"
	"testing"
)

func TestForwarding(t *testing.T) {
	dir := t.TempDir()
	p, err := Acquire(dir, Request{})
	if err != nil || p == nil {
		t.Fatal(err)
	}
	for _, r := range []Request{{AutoLaunch: true}, {Backup: filepath.Join(dir, "a.vitropastebak")}} {
		secondary, err := Acquire(dir, r)
		if err != nil || secondary != nil {
			t.Fatal("second owner", err)
		}
	}
	var requests []Request
	err = p.Drain(func(r Request) error { requests = append(requests, r); return nil })
	if err != nil || len(requests) != 1 || requests[0].Backup == "" {
		t.Fatal(requests, err)
	}
	p.Close()
	again, err := Acquire(dir, Request{})
	if err != nil || again == nil {
		t.Fatal(err)
	}
	again.Close()
}

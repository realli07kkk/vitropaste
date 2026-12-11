// Package instance serializes desktop sessions and forwards user launch requests without sockets.
package instance

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/core/backup"
)

type Request struct {
	AutoLaunch bool
	Backup     string
}

func Arguments(args []string) (Request, error) {
	var r Request
	for _, arg := range args {
		switch {
		case arg == "--auto-launch":
			r.AutoLaunch = true
		case backup.Accepts(arg) && r.Backup == "":
			var err error
			r.Backup, err = filepath.Abs(arg)
			if err != nil {
				return r, err
			}
		}
	}
	return r, nil
}

type Primary struct {
	f     *os.File
	inbox string
}

func Acquire(anchor string, r Request) (*Primary, error) {
	dir := filepath.Join(anchor, "instance")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	owned, err := tryLock(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	p := &Primary{f, dir}
	if !owned {
		defer f.Close()
		if !r.AutoLaunch {
			return nil, p.Send(r)
		}
		return nil, nil
	}
	return p, nil
}
func (p *Primary) Close() error { return p.f.Close() }
func (p *Primary) Send(r Request) error {
	id, err := uuid.NewRandom()
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(p.inbox, id.String()+".json"), func(w io.Writer) error { return json.NewEncoder(w).Encode(r) })
}
func (p *Primary) Drain(handle func(Request) error) error {
	files, err := os.ReadDir(p.inbox)
	if err != nil {
		return err
	}
	for _, f := range files {
		if !f.Type().IsRegular() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		name := filepath.Join(p.inbox, f.Name())
		raw, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		var req Request
		if json.Unmarshal(raw, &req) == nil && !req.AutoLaunch && (req.Backup == "" || backup.Accepts(req.Backup)) {
			if err := handle(req); err != nil {
				return err
			}
		}
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

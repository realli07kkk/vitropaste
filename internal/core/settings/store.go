package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
)

type Store struct {
	mu           sync.RWMutex
	path, locale string
	document     []byte
}

func object(data []byte) (map[string]any, error) {
	var v map[string]any
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, errors.New("settings must be a JSON object")
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, errors.New("unexpected data after settings")
	}
	return v, nil
}
func merge(dst, src map[string]any, checkNull bool) error {
	for k, v := range src {
		if checkNull && v == nil && dst[k] != nil {
			return fmt.Errorf("unexpected null for %s", k)
		}
		left, l := dst[k].(map[string]any)
		right, r := v.(map[string]any)
		if l && r {
			if err := merge(left, right, checkNull); err != nil {
				return err
			}
		} else {
			dst[k] = v
		}
	}
	return nil
}

// Document 将缺失字段补为默认值，同时保留新版客户端写入的扩展字段。
func Document(data []byte, locale string) ([]byte, error) {
	base, _ := json.Marshal(Defaults(locale))
	m, _ := object(base)
	patch, err := object(data)
	if err != nil {
		return nil, err
	}
	if err = merge(m, patch, true); err != nil {
		return nil, err
	}
	// 旧版的文件类别现在归入文本，保留其余偏好与扩展字段。
	cb, _ := m["clipboard"].(map[string]any)
	window, _ := cb["window"].(map[string]any)
	if window["selectCategoryOnOpen"] == "files" {
		window["selectCategoryOnOpen"] = "text"
	}
	full, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	var s Settings
	if err = json.Unmarshal(full, &s); err != nil {
		return nil, err
	}
	return full, s.validate()
}
func Open(path, locale string) (*Store, error) {
	s := &Store{path: path, locale: locale}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := s.save([]byte("{}")); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	s.document, err = Document(data, s.locale)
	if err != nil {
		slog.Warn("invalid settings, using defaults", "path", path, "error", err)
		if err := atomicfile.Write(path+".bak", func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
			return nil, err
		}
		if err := s.save([]byte("{}")); err != nil {
			return nil, err
		}
	}
	return s, nil
}
func (s *Store) Snapshot() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var v Settings
	if err := json.Unmarshal(s.document, &v); err != nil {
		panic(err)
	}
	return v
}
func (s *Store) JSON() []byte { s.mu.RLock(); defer s.mu.RUnlock(); return bytes.Clone(s.document) }
func (s *Store) save(data []byte) error {
	next, err := Document(data, s.locale)
	if err != nil {
		return err
	}
	if err = atomicfile.Write(s.path, func(w io.Writer) error { _, err := w.Write(next); return err }); err != nil {
		return err
	}
	s.document = next
	return nil
}
func (s *Store) Replace(data []byte) error { s.mu.Lock(); defer s.mu.Unlock(); return s.save(data) }
func (s *Store) Reset() error              { return s.Replace([]byte("{}")) }
func (s *Store) Update(data []byte) error {
	patch, err := object(data)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := object(s.document)
	if err != nil {
		return err
	}
	if err = merge(m, patch, false); err != nil {
		return err
	}
	next, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return s.save(next)
}

// Package plugins 发现本地独立插件并执行版本化的标准输入输出协议。
package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode"
)

const Protocol = 1

var identifier = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

type Command struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
type Manifest struct {
	Protocol    int               `json:"protocolVersion"`
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Entrypoints map[string]string `json:"entrypoints"`
	Commands    []Command         `json:"commands"`
}
type Plugin struct {
	Manifest
	Problem string
	folder  string
}
type Action struct {
	Key, Title, Shortcut string
}

func localFile(dir, name string) (string, os.FileInfo, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) || !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", nil, errors.New("invalid package path")
	}
	path := filepath.Join(dir, filepath.FromSlash(name))
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, err
	}
	// 包根目录已规范化，拒绝经链接重定向的入口或清单。
	if actual != path {
		return "", nil, errors.New("linked package file")
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", nil, err
	}
	if !st.Mode().IsRegular() {
		return "", nil, errors.New("expected regular file")
	}
	return path, st, nil
}

func targetPlatform() string { return runtime.GOOS + "-" + runtime.GOARCH }

func validLabel(s string) bool {
	return strings.TrimSpace(s) != "" && strings.IndexFunc(s, unicode.IsControl) < 0
}
func load(dir string) (Manifest, error) {
	var m Manifest
	path, _, err := localFile(dir, "plugin.json")
	if err != nil {
		return m, err
	}
	f, err := os.Open(path)
	if err != nil {
		return m, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		return m, err
	}
	if len(b) > 65536 {
		return m, errors.New("manifest exceeds 64 KiB")
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	if m.Protocol != Protocol {
		return m, fmt.Errorf("unsupported protocolVersion %d", m.Protocol)
	}
	if !identifier.MatchString(m.ID) || m.ID != filepath.Base(dir) || !validLabel(m.Name) || !validLabel(m.Version) {
		return m, errors.New("invalid id, name or version (folder must match id)")
	}
	if len(m.Commands) == 0 || len(m.Commands) > 64 {
		return m, errors.New("expected 1–64 commands")
	}
	seen := map[string]bool{}
	for _, c := range m.Commands {
		if !identifier.MatchString(c.ID) || !validLabel(c.Title) || seen[c.ID] {
			return m, errors.New("invalid or duplicate command")
		}
		seen[c.ID] = true
	}
	target := targetPlatform()
	name := m.Entrypoints[target]
	if name == "" {
		return m, fmt.Errorf("unsupported platform: %s", target)
	}
	entry, st, err := localFile(dir, name)
	if err == nil && (runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(entry), ".exe") || runtime.GOOS != "windows" && st.Mode().Perm()&0111 == 0) {
		err = errors.New("entrypoint is not executable")
	}
	return m, err
}
func scan(root string) ([]Plugin, error) {
	if root == "" {
		return nil, nil
	}
	actual, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	dirs, err := os.ReadDir(actual)
	if err != nil {
		return nil, err
	}
	var result []Plugin
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		folder := filepath.Join(actual, dir.Name())
		if _, err := os.Lstat(filepath.Join(folder, "plugin.json")); errors.Is(err, os.ErrNotExist) {
			continue
		}
		m, err := load(folder)
		p := Plugin{Manifest: m, folder: folder}
		if err != nil {
			p.ID = dir.Name()
			p.Problem = err.Error()
		}
		if p.Name == "" {
			p.Name = dir.Name()
		}
		result = append(result, p)
	}
	return result, nil
}

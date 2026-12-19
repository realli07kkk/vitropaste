package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/realli07kkk/vitropaste/internal/atomicfile"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/core/transfer"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type Manifest struct {
	Version       int       `json:"formatVersion"`
	Name          string    `json:"appName"`
	AppVersion    string    `json:"appVersion"`
	ExportedAt    time.Time `json:"exportedAt"`
	Platform      string    `json:"platform"`
	Encryption    string    `json:"encryption"`
	ItemCount     int64     `json:"itemCount"`
	TextCount     int64     `json:"textCount"`
	ImageCount    int64     `json:"imageCount"`
	FilesCount    int64     `json:"filesCount"`
	ResourceBytes int64     `json:"resourceBytes"`
}
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func Export(ctx context.Context, l paths.Layout, db *storage.Store, config []byte, dest, password, version string) (string, error) {
	path, err := exportPath(dest, password)
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	// 先在目标目录打开原子写入的临时文件。无写权限时不创建数据库快照。
	err = atomicfile.Write(path, func(out io.Writer) error {
		return exportPayload(ctx, l, db, config, out, password, version)
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

func exportPayload(ctx context.Context, l paths.Layout, db *storage.Store, config []byte, out io.Writer, password, version string) error {
	tmp, err := os.MkdirTemp("", "vitropaste-export-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dbFile := filepath.Join(tmp, "clipboard.db")
	if err = db.SnapshotTo(ctx, dbFile); err != nil {
		return err
	}
	// 统计与导出的主文件取自同一快照。
	s, err := storage.Open(ctx, dbFile)
	if err != nil {
		return err
	}
	counts, err := s.Counts(ctx)
	icons, thumbs, resourceErr := s.ReferencedLinkFiles(ctx)
	refs, imageErr := s.ImageResources(ctx)
	closeErr := s.Close()
	if err != nil {
		return err
	}
	if err := errors.Join(resourceErr, imageErr, closeErr); err != nil {
		return err
	}
	if err = refs.CheckOriginals(l.Resources()); err != nil {
		return err
	}
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	m := Manifest{1, "VitroPaste", version, time.Now().UTC(), platform, "none", counts.Items, counts.Text, counts.Images, counts.Files, 0}
	if password != "" {
		m.Encryption = "password"
	}
	transfer.Report(ctx, transfer.Process)
	zipPath := filepath.Join(tmp, "payload.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(f)
	addFile := func(name, local string) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		src, err := os.Open(local)
		if err != nil {
			return err
		}
		defer src.Close()
		n, err := io.Copy(w, ctxReader{ctx, src})
		if strings.HasPrefix(name, "resources/") {
			m.ResourceBytes += n
		}
		return err
	}
	if err = addFile("db/clipboard.db", dbFile); err != nil {
		return err
	}
	w, err := z.Create("config/settings.json")
	if err != nil {
		return err
	}
	if _, err = w.Write(config); err != nil {
		return err
	}
	base := l.Resources()
	err = filepath.WalkDir(base, func(local string, d fs.DirEntry, err error) error {
		if local == base && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() || Accepts(local) || strings.HasSuffix(local, ".tmp") || strings.HasSuffix(local, ".temp") {
			return nil
		}
		rel, err := filepath.Rel(base, local)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !refs.Includes(rel) {
			return nil
		}
		dir, file, _ := strings.Cut(rel, "/")
		if (dir == "link-icons" && !icons[file]) || (dir == "link-thumbs" && !thumbs[file]) {
			return nil
		}
		if err := addFile("resources/"+rel, local); err != nil {
			return err
		}
		delete(refs, rel)
		return nil
	})
	if err != nil {
		return err
	}
	for rel := range refs {
		if strings.HasPrefix(rel, "clipboard-images/origin/") {
			return errors.New("备份期间图片已被删除，请重试")
		}
	}
	w, err = z.Create("manifest.json")
	if err != nil {
		return err
	}
	if err = json.NewEncoder(w).Encode(m); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	transfer.Report(ctx, transfer.Commit)
	return writeContainer(ctx, out, zipPath, password)
}

// Extract 在新建的私有目录内解包和校验。调用者使用结束后负责清理返回的目录。
func Extract(ctx context.Context, file, password, tempDir string) (string, error) {
	tmp, err := os.MkdirTemp(tempDir, ".vitropaste-import-*")
	if err != nil {
		return "", err
	}
	if err = readArchive(ctx, file, password, func(z *zip.Reader) error { return extractZip(ctx, z, tmp) }); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	return tmp, nil
}
func extractZip(ctx context.Context, z *zip.Reader, tmp string) error {
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, entry := range z.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, `\:`) || !filepath.IsLocal(filepath.FromSlash(name)) {
			return errors.New("invalid archive path")
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() {
			return errors.New("unexpected special file in archive")
		}
		if name != "manifest.json" && name != "db/clipboard.db" && name != "config/settings.json" && !strings.HasPrefix(name, "resources/") {
			continue
		}
		local := filepath.FromSlash(name)
		if err = root.MkdirAll(filepath.Dir(local), 0700); err != nil {
			return err
		}
		out, err := root.OpenFile(local, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		in, err := entry.Open()
		if err != nil {
			out.Close()
			return err
		}
		_, err = io.Copy(out, ctxReader{ctx, in})
		in.Close()
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	m, err := root.ReadFile("manifest.json")
	if err != nil {
		return err
	}
	var manifest Manifest
	if err = json.Unmarshal(m, &manifest); err != nil {
		return err
	}
	if manifest.Version != 1 {
		return fmt.Errorf("unsupported manifest version %d", manifest.Version)
	}
	raw, err := root.ReadFile(filepath.FromSlash("config/settings.json"))
	if err != nil {
		return err
	}
	if _, err = settings.Document(raw, ""); err != nil {
		return err
	}
	layout := paths.Layout{Root: tmp}
	if err = storage.PrepareStaged(ctx, layout.Database()); err != nil {
		return err
	}
	s, err := storage.Open(ctx, layout.Database())
	if err != nil {
		return err
	}
	refs, err := s.ImageResources(ctx)
	if err = errors.Join(err, s.Close()); err != nil {
		return err
	}
	if err = refs.CheckOriginals(layout.Resources()); err != nil {
		return err
	}
	// 兼容旧包中多带的无引用截图，解包目录是本次新建的私有暂存目录。
	return filepath.WalkDir(filepath.Join(layout.Resources(), "clipboard-images"), func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(layout.Resources(), path)
		if err != nil {
			return err
		}
		if !refs.Includes(rel) {
			return os.Remove(path)
		}
		return nil
	})
}

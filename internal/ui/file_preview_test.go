package ui_test

import (
	"image"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"github.com/realli07kkk/vitropaste/internal/core/paths"
	"github.com/realli07kkk/vitropaste/internal/desktop"
	"github.com/realli07kkk/vitropaste/internal/instance"
	"github.com/realli07kkk/vitropaste/internal/library"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
	"github.com/realli07kkk/vitropaste/internal/ui"
)

func TestFileImagePreview(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	layout, err := paths.Resolve(dir, "dev")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, layout, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	s := desktop.NewSession(lib, nil, instance.Request{})
	router := ui.NewRouter(s)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	record := func(entry clipboard.Entry) string {
		t.Helper()
		platform := "macos"
		if runtime.GOOS == "windows" {
			platform = "windows"
		}
		var result storage.RecordResult
		if err := lib.With(func(d *library.Data) error {
			var err error
			result, err = d.Store.Record(ctx, entry, storage.Origin{Platform: platform})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return result.ID
	}
	if !strings.Contains(get("/preference").Body.String(), `value="files">文件`) {
		t.Error("文件未出现在打开时的类别中")
	}
	pic := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for i := 3; i < len(pic.Pix); i += 4 {
		pic.Pix[i] = 255
	}
	pngPath, jpgPath := filepath.Join(dir, "封面 & 草稿.PnG"), filepath.Join(dir, "photo.JPG")
	for _, path := range []string{pngPath, jpgPath} {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if path == pngPath {
			err = png.Encode(f, pic)
		} else {
			err = jpeg.Encode(f, pic, nil)
		}
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
	invalid := filepath.Join(dir, "not-a-picture.PNG")
	if err := os.WriteFile(invalid, []byte("private text"), 0600); err != nil {
		t.Fatal(err)
	}
	mixed, _ := clipboard.PrepareFiles([]clipboard.File{
		{Path: filepath.Join(dir, "notes.txt")}, {Path: pngPath}, {Path: invalid},
		{Path: jpgPath, Directory: true}, {Path: "//server/share/example.jpg"}, {Path: "relative.png"},
	})
	mixedID := record(mixed)
	base := shell.FileImagePath + mixedID + "/"
	for _, index := range []string{"-1", "0", "2", "3", "4", "5", "6", "not-an-index"} {
		if w := get(base + index); w.Code != 404 || strings.Contains(w.Body.String(), "private text") {
			t.Errorf("非法文件预览 %s: %d", index, w.Code)
		}
	}
	preview := get("/fragments/preview?id=" + mixedID).Body.String()
	if !strings.Contains(preview, "notes.txt") || !strings.Contains(preview, base+"1") || strings.Contains(preview, base+"3") || get(base+"1").Code != 200 {
		t.Error("混合文件预览序号或目录过滤错误")
	}
	plainID := record(clipboard.Entry{Kind: clipboard.Text, Content: pngPath})
	if get(shell.FileImagePath+plainID+"/0").Code != 404 || strings.Contains(get("/fragments/preview?id="+plainID).Body.String(), shell.FileImagePath) {
		t.Error("将文本路径当作文件读取")
	}
	mixed.Sensitive = true
	record(mixed)
	if strings.Contains(get("/fragments/list?tab=files").Body.String(), base) || strings.Contains(get("/fragments/preview?id="+mixedID).Body.String(), dir) ||
		get(base+"1").Code != 404 || get(base+"1?reveal=1").Code != 404 {
		t.Error("敏感文件被自动预览")
	}
	s.Select(mixedID)
	if get(base+"1?thumbnail=1").Code != 404 || get(base+"1?reveal=1").Code != 200 ||
		!strings.Contains(get("/fragments/preview?id="+mixedID+"&reveal=1").Body.String(), base+"1?reveal=1") {
		t.Error("敏感文件的按住显示范围不正确")
	}
	s.Select("")
	if get(base+"1?reveal=1").Code != 404 {
		t.Error("切换选中项后仍返回敏感文件图片")
	}
	images := []string{pngPath, jpgPath}
	if runtime.GOOS == "darwin" {
		heic := filepath.Join(dir, "IMG_6024.HEIC")
		sample, err := os.ReadFile("testdata/sample.heic")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(heic, sample, 0600); err != nil {
			t.Fatal(err)
		}
		images = append(images, heic)
	}
	for _, path := range images {
		entry, _ := clipboard.PrepareFiles([]clipboard.File{{Path: path}})
		id := record(entry)
		url := shell.FileImagePath + id + "/0"
		list := get("/fragments/list?tab=files").Body.String()
		if !strings.Contains(list, `data-kind="files"`) || !strings.Contains(list, `class="meta-kind">文件<`) || !strings.Contains(list, url+"?thumbnail=1") {
			t.Errorf("缺少文件标签或缩略图 %s", path)
		}
		preview := get("/fragments/preview?id=" + id).Body.String()
		if !strings.Contains(preview, ">文件<") || !strings.Contains(preview, `class="preview-image"`) || !strings.Contains(preview, url) {
			t.Errorf("预览未使用文件图片 %s", preview)
		}
		for _, suffix := range []string{"?thumbnail=1", ""} {
			w := get(url + suffix)
			img, err := png.Decode(w.Body)
			if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || err != nil {
				t.Errorf("读取 %s%s：%d %v", path, suffix, w.Code, err)
				continue
			}
			width, height := img.Bounds().Dx(), img.Bounds().Dy()
			// HEIC 以偶数像素对齐，300 × 225 的缩略图可能是 300 × 226。
			if delta := width*3 - height*4; delta < -4 || delta > 4 || (suffix != "" && (width <= 0 || width > 300)) || (suffix == "" && width < 320) {
				t.Errorf("预览尺寸不正确 %s%s %v", path, suffix, img.Bounds())
			}
		}
		s.Select(id)
		if payload, err := s.DragPayload(ctx, id); err != nil || payload.Kind != clipboard.Files || len(payload.Files) != 1 || payload.Files[0].Path != path {
			t.Errorf("拖出内容未保留原文件 %s: %v", path, err)
		}
		if menu := get("/fragments/context-menu").Body.String(); !strings.Contains(menu, "复制路径") || strings.Contains(menu, "另存图片") {
			t.Error("图片文件丢失了文件操作")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if get(url).Code != 404 || !strings.Contains(get("/fragments/preview?id="+id).Body.String(), filepath.Base(dir)) {
			t.Error("删除文件后未保留路径或仍返回旧图片")
		}
	}
}

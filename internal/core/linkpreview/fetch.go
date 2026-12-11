package linkpreview

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type Result struct {
	Title string
	Icon  []byte
}

const (
	maxHTML  = 256 << 10
	maxImage = 2 << 20
)

var client = &http.Client{
	Transport: &http.Transport{DialContext: dialPublic, ForceAttemptHTTP2: true, MaxResponseHeaderBytes: 32 << 10, IdleConnTimeout: 15 * time.Second, MaxIdleConns: 4},
	Timeout:   18 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return errors.New("link preview redirect limit")
		}
		req.Header.Del("Referer")
		_, err := Normalize(req.URL.String())
		return err
	},
}

func Fetch(ctx context.Context, normalized string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 48*time.Second)
	defer cancel()
	result, err := fetch(ctx, client, normalized)
	if ctx.Err() == nil && IsTimeout(err) {
		return fetch(ctx, client, normalized)
	}
	return result, err
}

func IsTimeout(err error) bool {
	var networkError net.Error
	return errors.As(err, &networkError) && networkError.Timeout()
}

func get(ctx context.Context, c *http.Client, raw string) (*http.Response, error) {
	safe, err := Normalize(raw)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, safe, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, errors.New("link preview request failed")
	}
	return resp, nil
}

func fetch(ctx context.Context, c *http.Client, raw string) (Result, error) {
	resp, err := get(ctx, c, raw)
	if err != nil {
		return Result{}, err
	}
	meta, err := readPage(resp)
	if err != nil {
		return Result{}, err
	}
	result := Result{Title: meta.title}
	base := resp.Request.URL
	if meta.icon == "" {
		meta.icon = "/favicon.ico"
	}
	result.Icon = fetchImage(ctx, c, base, meta.icon, 48)
	if len(result.Icon) == 0 && meta.icon != "/favicon.ico" {
		result.Icon = fetchImage(ctx, c, base, "/favicon.ico", 48)
	}
	if result.Title == "" && len(result.Icon) == 0 {
		return Result{}, errors.New("page has no title or site icon")
	}
	return result, nil
}

func readPage(resp *http.Response) (pageMeta, error) {
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	typ, _, _ := mime.ParseMediaType(ct)
	if typ != "" && typ != "text/html" && typ != "application/xhtml+xml" {
		return pageMeta{}, errors.New("expected HTML")
	}
	r, err := charset.NewReader(io.LimitReader(resp.Body, maxHTML), ct)
	if err != nil {
		return pageMeta{}, err
	}
	return metadata(io.LimitReader(r, maxHTML))
}

type pageMeta struct{ title, icon string }

func metadata(r io.Reader) (pageMeta, error) {
	values := map[string]string{}
	z := html.NewTokenizer(r)
	inTitle := false
	var icon string
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			if err := z.Err(); err != io.EOF {
				return pageMeta{}, err
			}
			break
		}
		t := z.Token()
		if kind == html.EndTagToken && t.Data == "head" || kind == html.StartTagToken && t.Data == "body" {
			break
		}
		if kind == html.TextToken && inTitle && values["title"] == "" {
			values["title"] = summary(t.Data, 240)
		}
		if kind == html.EndTagToken && t.Data == "title" {
			inTitle = false
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		switch t.Data {
		case "title":
			inTitle = true
		case "meta":
			key := strings.ToLower(attr(t, "property"))
			if key == "" {
				key = strings.ToLower(attr(t, "name"))
			}
			if values[key] != "" {
				continue
			}
			switch key {
			case "og:title", "twitter:title":
				values[key] = summary(attr(t, "content"), 240)
			}
		case "link":
			if icon == "" && slices.Contains(strings.Fields(strings.ToLower(attr(t, "rel"))), "icon") {
				icon = attr(t, "href")
			}
		}
	}
	return pageMeta{title: cmp.Or(values["title"], values["og:title"], values["twitter:title"]), icon: icon}, nil
}

func attr(t html.Token, name string) string {
	for _, a := range t.Attr {
		if a.Key == name {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}
func summary(s string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	return string(runes[:min(len(runes), limit)])
}

func fetchImage(ctx context.Context, c *http.Client, base *url.URL, ref string, edge int) []byte {
	target, err := base.Parse(ref)
	if err != nil {
		return nil
	}
	resp, err := get(ctx, c, target.String())
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImage+1))
	if err != nil || len(data) > maxImage {
		return nil
	}
	return thumbnail(data, edge)
}

func thumbnail(data []byte, edge int) []byte {
	if bytes.HasPrefix(data, []byte{0, 0, 1, 0}) {
		return iconThumbnail(data, edge)
	}
	return rasterThumbnail(data, edge)
}

func rasterThumbnail(data []byte, edge int) []byte {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !slices.Contains([]string{"png", "gif", "jpeg", "webp"}, format) || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 4_000_000 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return encodeThumbnail(img, edge)
}

func encodeThumbnail(img image.Image, edge int) []byte {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	long := max(width, height)
	if long > edge {
		dst := image.NewNRGBA(image.Rect(0, 0, max(1, width*edge/long), max(1, height*edge/long)))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = dst
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil {
		return nil
	}
	return out.Bytes()
}

package linkpreview

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	for _, raw := range []string{"ftp://example.com/", "http://user:pass@example.com", "http://LOCALHOST.", "http://printer.office.local", "http://db.corp.internal", "https://127.0.0.1", "https://[::ffff:10.1.1.1]", "https://100.64.0.1", "https://169.254.169.254", "http://[fc00::1]", "http://[fe80::1]", "http://[64:ff9b::1]", "http://[2002::1]", "http://[2001:db8::1]", "https://example.com/?%61pi_key=something", "https://example.com/path/ghp_" + strings.Repeat("z", 40)} {
		if _, err := Normalize(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for raw, want := range map[string]string{"www.Example.com": "https://www.example.com/", "https://EXAMPLE.com.:443/a%2Fb?x=1#top": "https://example.com/a%2Fb?x=1", "https://[2606:4700:4700::1111]": "https://[2606:4700:4700::1111]/"} {
		if got, err := Normalize(raw); err != nil || got != want {
			t.Errorf("%s: %q %v", raw, got, err)
		}
	}
}

func TestDialResolved(t *testing.T) {
	public := netip.MustParseAddr("1.1.1.1")
	local := netip.MustParseAddr("127.0.0.1")
	var dialed string
	dial := func(_ context.Context, _, addr string) (net.Conn, error) { dialed = addr; return nil, nil }
	if _, err := dialResolved(context.Background(), "tcp", "443", []netip.Addr{public, local}, dial); err == nil || dialed != "" {
		t.Fatal("mixed DNS response allowed")
	}
	if _, err := dialResolved(context.Background(), "tcp", "443", []netip.Addr{public}, dial); err != nil || dialed != "1.1.1.1:443" {
		t.Fatal("public IP was not pinned")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFetch(t *testing.T) {
	var src bytes.Buffer
	if err := png.Encode(&src, image.NewNRGBA(image.Rect(0, 0, 448, 224))); err != nil {
		t.Fatal(err)
	}
	var hits int
	c := &http.Client{CheckRedirect: client.CheckRedirect, Transport: transport(func(r *http.Request) (*http.Response, error) {
		hits++
		body := src.Bytes()
		status := 200
		h := make(http.Header)
		switch r.URL.Path {
		case "/":
			h.Set("Location", "/articles/info")
			status = 302
		case "/articles/info":
			h.Set("Content-Type", "text/html;charset=utf-8")
			body = []byte(`<head><title>fallback</title><meta name="twitter:title" content="twitter"><meta property="og:title" content="雪 &amp; 云"><meta name="description" content="a   description"><meta property="og:site_name" content="example"><link rel="shortcut icon" href="../logo"><meta property="og:image" content="cover"></head><meta property="og:title" content="body">`)
		case "/logo", "/articles/cover":
		default:
			t.Fatalf("unexpected URL %s", r.URL)
		}
		return &http.Response{Request: r, Header: h, StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})}
	result, err := fetch(context.Background(), c, "https://example.com")
	if err != nil || result.Title != "雪 & 云" || result.Description != "a description" || result.SiteName != "example" || hits != 4 {
		t.Fatalf("metadata extraction: %q %q %q, hits %d, error %v", result.Title, result.Description, result.SiteName, hits, err)
	}
	for edge, data := range map[int][]byte{48: result.Icon, 224: result.Image} {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != edge || cfg.Height != edge/2 {
			t.Errorf("thumbnail %d: %v %v", edge, cfg, err)
		}
	}
}

func TestBlockedRedirectAndImages(t *testing.T) {
	c := &http.Client{CheckRedirect: client.CheckRedirect, Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "example.com" {
			t.Fatalf("blocked target was requested")
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"http://127.0.0.1"}}, Body: http.NoBody, Request: r}, nil
	})}
	if _, err := fetch(context.Background(), c, "https://example.com"); err == nil {
		t.Fatal("followed redirect")
	}
	for _, data := range [][]byte{[]byte("<svg/>"), {0, 0, 1, 0, 255, 255}, {'G', 'I', 'F', '8', '9', 'a', 255, 255, 255, 255, 0, 0, 0}} {
		if thumbnail(data, 48) != nil {
			t.Fatal("invalid image accepted")
		}
	}
}

func TestTitleFallback(t *testing.T) {
	for raw, want := range map[string]string{"<title> A &amp; B </title>": "A & B", `<title>x</title><meta name="twitter:title" content="y">`: "y"} {
		m, err := metadata(strings.NewReader(raw))
		if err != nil || m.title != want {
			t.Errorf("got %q, %v", m.title, err)
		}
	}
}

func TestPreviewReadLimits(t *testing.T) {
	page := strings.NewReader(strings.Repeat(" ", maxHTML) + "<title>past limit</title>")
	resp := &http.Response{Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: io.NopCloser(page)}
	m, err := readPage(resp)
	if err != nil || m.title != "" || page.Len() != len("<title>past limit</title>") {
		t.Fatalf("HTML limit: %+v %v (%d bytes left)", m, err, page.Len())
	}

	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	b.Write(make([]byte, maxImage))
	src := bytes.NewReader(b.Bytes())
	c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Request: r, Body: io.NopCloser(src)}, nil
	})}
	base, err := http.NewRequest(http.MethodGet, "https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := fetchImage(context.Background(), c, base.URL, "/big.png", 48); got != nil || src.Len() == 0 {
		t.Fatal("image read limit not applied")
	}
}

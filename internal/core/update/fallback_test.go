package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

const (
	envHost    = "127.0.0.1:8881"
	systemHost = "127.0.0.1:8882"
)

func proxyClient(t *testing.T, system string, send func(*http.Request, string) (*http.Response, error)) (Client, *[]string) {
	t.Helper()
	clearProxyEnv(t)
	t.Setenv("HTTPS_PROXY", envHost)
	c, err := Configured()
	if err != nil {
		t.Fatal(err)
	}
	var attempts []string
	tr := updateTransport(func(ctx context.Context, u *url.URL) (*url.URL, error) {
		if system == "" {
			t.Fatalf("不应查询系统代理 %s", u.Host)
		}
		return url.Parse("http://" + system)
	}).(*http.Transport)
	c.HTTP.Transport = transport(func(r *http.Request) (*http.Response, error) {
		p, err := tr.Proxy(r)
		if err != nil {
			return nil, err
		}
		dest := "direct"
		if p != nil {
			dest = p.Host
		}
		attempts = append(attempts, dest)
		if len(attempts) > 30 {
			t.Fatal("网络切换未终止")
		}
		return send(r, dest)
	})
	return c, &attempts
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestUpdateFallbackOrder(t *testing.T) {
	for _, tc := range []struct {
		name, system, success string
		want                  []string
	}{
		{"首选成功", "", envHost, []string{envHost}},
		{"系统成功", systemHost, systemHost, []string{envHost, systemHost}},
		{"直连成功", systemHost, "direct", []string{envHost, systemHost, "direct"}},
		{"相同代理只试一次", envHost + "/", "direct", []string{envHost, "direct"}},
		{"全部失败", systemHost, "", []string{envHost, systemHost, "direct"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, attempts := proxyClient(t, tc.system, func(_ *http.Request, dest string) (*http.Response, error) {
				if dest == tc.success {
					return response(200, "[]"), nil
				}
				if dest == systemHost {
					return response(502, ""), nil
				}
				return nil, errors.New("network down")
			})
			_, err := c.CheckChannels(t.Context(), "0.1.0", false, false)
			if (err == nil) != (tc.success != "") || !slices.Equal(*attempts, tc.want) {
				t.Fatal(*attempts, err)
			}
		})
	}
}

func TestUpdateFallbackStopsOnRejection(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests} {
		c, attempts := proxyClient(t, "", func(_ *http.Request, _ string) (*http.Response, error) {
			return response(code, ""), nil
		})
		if _, err := c.CheckChannels(t.Context(), "0.1.0", false, false); err == nil || len(*attempts) != 1 {
			t.Fatal(code, *attempts, err)
		}
	}
}

func TestUpdateFallbackRedirectAndTruncatedInstaller(t *testing.T) {
	const content = "complete package"
	const start = "https://github.com/installer"
	const redirect = "https://release-assets.githubusercontent.com/installer?signature=signed"
	c, attempts := proxyClient(t, systemHost, func(req *http.Request, dest string) (*http.Response, error) {
		switch req.URL.String() {
		case start:
			if dest == envHost {
				return response(407, ""), nil
			}
			res := response(302, "")
			res.Header = http.Header{"Location": {redirect}}
			return res, nil
		case redirect:
			if dest == envHost {
				res := response(200, "")
				res.Body = io.NopCloser(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF)))
				return res, nil
			}
			if dest == systemHost {
				return nil, errors.New("unreachable")
			}
			return response(200, content), nil
		default:
			t.Fatalf("重试必须保留下载签名: %v", req.URL)
			return nil, errors.New("unexpected URL")
		}
	})
	c.Target = "windows-amd64"
	v := Release{Version: "1.2.3", Assets: map[string]Asset{c.Target: {start, fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}}}
	dir := t.TempDir()
	path, err := c.Download(t.Context(), v, dir)
	if err != nil || !slices.Equal(*attempts, []string{envHost, systemHost, envHost, systemHost, "direct"}) {
		t.Fatal(*attempts, path, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != content {
		t.Fatal(string(data), err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestUpdateFallbackNeverRetriesInvalidInstaller(t *testing.T) {
	c, attempts := proxyClient(t, "", func(*http.Request, string) (*http.Response, error) {
		return response(200, "tampered"), nil
	})
	v := Release{Version: "1.2.3", Assets: map[string]Asset{c.Target: {"https://github.com/installer", strings.Repeat("ab", 32)}}}
	if _, err := c.Download(t.Context(), v, t.TempDir()); err == nil || !strings.Contains(err.Error(), "checksum mismatch") || len(*attempts) != 1 {
		t.Fatal(*attempts, err)
	}
}

func TestUpdateFallbackTimeoutAndCancel(t *testing.T) {
	for _, cancelParent := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 900*time.Millisecond)
		c, attempts := proxyClient(t, systemHost, func(req *http.Request, dest string) (*http.Response, error) {
			if dest == envHost {
				if cancelParent {
					cancel()
				}
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			return response(200, "[]"), nil
		})
		_, err := c.CheckChannels(ctx, "0.1.0", false, false)
		cancel()
		if cancelParent {
			if !errors.Is(err, context.Canceled) || !slices.Equal(*attempts, []string{envHost}) {
				t.Fatal(*attempts, err)
			}
		} else if err != nil || !slices.Equal(*attempts, []string{envHost, systemHost}) {
			t.Fatal(*attempts, err)
		}
	}
}

func TestUpdateFallbackKeepsRedirectLimit(t *testing.T) {
	c, attempts := proxyClient(t, systemHost, func(_ *http.Request, dest string) (*http.Response, error) {
		if dest == envHost {
			return nil, errors.New("unreachable")
		}
		res := response(302, "")
		res.Header = http.Header{"Location": {"https://github.com/repeat"}}
		return res, nil
	})
	_, err := c.CheckChannels(t.Context(), "0.1.0", false, false)
	if err == nil || !strings.Contains(err.Error(), "unsafe update redirect") || len(*attempts) != 18 {
		t.Fatal(*attempts, err)
	}
}

// 使用两个回环代理拒绝 CONNECT，确认最终的 HTTPS 直连仍校验证书。
func TestUpdateFallbackRealConnections(t *testing.T) {
	clearProxyEnv(t)
	seen := make(chan string, 6)
	proxy := func(name string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "CONNECT" || r.Host != "example.com:443" {
				t.Errorf("unexpected proxy request: %s %s", r.Method, r.Host)
			}
			seen <- name
			w.WriteHeader(http.StatusBadGateway)
		}))
		t.Cleanup(s.Close)
		return s
	}
	first, second := proxy("env"), proxy("system")
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "" {
			t.Error("直连请求携带了代理认证头")
		}
		seen <- "direct"
		io.WriteString(w, "complete")
	}))
	defer target.Close()
	t.Setenv("HTTPS_PROXY", strings.Replace(first.URL, "://", "://user:pass@", 1))
	tr := updateTransport(func(context.Context, *url.URL) (*url.URL, error) {
		return url.Parse(second.URL)
	}).(*http.Transport)
	defer tr.CloseIdleConnections()
	tr.TLSClientConfig = target.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		switch address {
		case "example.com:443":
			address = target.Listener.Addr().String()
		case first.Listener.Addr().String(), second.Listener.Addr().String():
		default:
			return nil, fmt.Errorf("unexpected address: %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	c := Client{HTTP: &http.Client{Transport: tr, CheckRedirect: checkRedirect}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := c.readMetadata(ctx, "https://example.com/release", 128)
	if err != nil || string(got) != "complete" || len(seen) != 3 ||
		<-seen != "env" || <-seen != "system" || <-seen != "direct" {
		t.Fatal(string(got), err, "预期先尝试两个代理，最后直连")
	}
}

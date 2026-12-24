package update

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
}

func TestConfiguredUpdateProxy(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("HTTPS_PROXY", "127.0.0.1:8001")
	c, err := Configured()
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := c.HTTP.Transport.(*http.Transport)
	if !ok || tr == http.DefaultTransport || tr.Proxy == nil {
		t.Fatal("更新请求应使用独立的代理设置")
	}
	req, _ := http.NewRequest("GET", "https://api.github.com/", nil)
	if p, err := tr.Proxy(req); err != nil || p == nil || p.Host != "127.0.0.1:8001" {
		t.Fatal(p, err)
	}
}

// 在 Windows 或 macOS 桌面上指定预期的系统代理地址或 DIRECT，只查询，不访问目标站点。
func TestNativeUpdateProxy(t *testing.T) {
	want := os.Getenv("VITROPASTE_TEST_SYSTEM_PROXY")
	if want == "" {
		t.Skip("请设置 VITROPASTE_TEST_SYSTEM_PROXY，例如 http://127.0.0.1:7890 或 DIRECT")
	}
	clearProxyEnv(t)
	c, err := Configured()
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://api.github.com/repos/"+githubRepo+"/releases", nil)
	p, err := c.HTTP.Transport.(*http.Transport).Proxy(req)
	if err != nil {
		t.Fatal(err)
	}
	got := "DIRECT"
	if p != nil {
		got = p.Scheme + "://" + p.Host
	}
	if got != want {
		t.Fatalf("系统代理解析结果为 %s，预期 %s", got, want)
	}
}

func TestUpdateProxySelection(t *testing.T) {
	for _, tc := range []struct {
		name, env, bypass, host, want string
		lookup                        bool
	}{
		{"系统代理", "", "", "api.github.com", "http://127.0.0.1:8000", true},
		{"系统直连", "", "", "direct.example", "", true},
		{"显式代理", "proxy.example:8888", "", "api.github.com", "http://proxy.example:8888", false},
		{"绕过系统代理", "", ".github.com", "api.github.com", "", false},
		{"绕过环境变量代理", "proxy.example:8888", "github.com:443", "github.com", "", false},
		{"全部绕过", "", "*", "github.com", "", false},
		{"回环", "", "", "[::1]", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearProxyEnv(t)
			t.Setenv("https_proxy", tc.env)
			t.Setenv("no_proxy", tc.bypass)
			called := false
			tr := updateTransport(func(ctx context.Context, u *url.URL) (*url.URL, error) {
				called = true
				if u.Host == "direct.example" {
					return nil, nil
				}
				return url.Parse("http://127.0.0.1:8000")
			}).(*http.Transport)
			req, _ := http.NewRequest("GET", "https://"+tc.host+"/", nil)
			p, err := tr.Proxy(req)
			if err != nil || called != tc.lookup || (p == nil) != (tc.want == "") || p != nil && p.String() != tc.want {
				t.Fatalf("proxy=%v, lookup=%v, err=%v", p, called, err)
			}
		})
	}
}

func TestUpdateUsesSystemProxyForEveryHost(t *testing.T) {
	clearProxyEnv(t)
	c, err := Configured()
	if err != nil {
		t.Fatal(err)
	}
	// 模拟系统按主机选用不同的代理，在拨号处截断，避免依赖外网或本机代理。
	proxies := map[string]string{
		"api.github.com":                       "127.0.0.1:8010",
		"github.com":                           "127.0.0.1:8011",
		"release-assets.githubusercontent.com": "127.0.0.1:8012",
	}
	tr := updateTransport(func(ctx context.Context, u *url.URL) (*url.URL, error) {
		if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			t.Errorf("代理脚本不应收到下载签名等参数")
		}
		return url.Parse("http://" + proxies[u.Host])
	}).(*http.Transport)
	c.HTTP.Transport = tr
	blocked := errors.New("proxy unavailable")
	dialed := make(chan string, 4)
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dialed <- address
		return nil, blocked
	}
	check := func(host string, err error) {
		t.Helper()
		if !errors.Is(err, blocked) || len(dialed) != 2 {
			t.Fatalf("%s: %v, dials=%d", host, err, len(dialed))
		}
		if got := <-dialed; got != proxies[host] {
			t.Fatalf("%s: dialed %s", host, got)
		}
		if got := <-dialed; got != host+":443" {
			t.Fatalf("最后一次应直连 %s，实际连接 %s", host, got)
		}
	}
	_, err = c.CheckChannels(t.Context(), "0.1.0", false, false)
	check("api.github.com", err)
	r := published("v0.2.0", "windows-amd64-setup.exe", "SHA256SUMS")
	r.Assets[0].Digest = ""
	_, err = c.githubChecksum(t.Context(), r, &r.Assets[0])
	check("github.com", err)
	c.Target = "windows-amd64"
	v := Release{Version: "0.2.0", Assets: map[string]Asset{c.Target: {r.Assets[0].URL, strings.Repeat("ab", 32)}}}
	_, err = c.Download(t.Context(), v, t.TempDir())
	check("github.com", err)
	c.HTTP.Transport = transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "github.com" {
			return &http.Response{
				StatusCode: 302,
				Header:     http.Header{"Location": {"https://release-assets.githubusercontent.com/file?sig=test#part"}},
				Body:       http.NoBody,
			}, nil
		}
		return tr.RoundTrip(req)
	})
	_, err = c.Download(t.Context(), v, t.TempDir())
	check("release-assets.githubusercontent.com", err)
}

func TestUpdateProxyLookupFailure(t *testing.T) {
	clearProxyEnv(t)
	failed := errors.New("lookup failed")
	tr := updateTransport(func(ctx context.Context, u *url.URL) (*url.URL, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("代理查询缺少超时限制")
		}
		return nil, failed
	}).(*http.Transport)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/", nil)
	if p, err := tr.Proxy(req); err != nil || p != nil {
		t.Fatalf("系统代理查询失败时应直连: %v, %v", p, err)
	}
	cancel()
	if _, err := tr.Proxy(req); !errors.Is(err, context.Canceled) {
		t.Fatalf("应停止查询已取消的请求: %v", err)
	}
}

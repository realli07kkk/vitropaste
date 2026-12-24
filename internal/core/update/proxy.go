package update

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
)

type proxyStage uint8

const (
	environmentProxy proxyStage = iota
	systemProxy
	direct
)

type proxyKey struct{}

// 每个 GET 独享状态。重定向从首选方式开始，重试只重发失败的那一跳。
type proxyRequest struct {
	req       *http.Request
	redirects int
	stage     proxyStage
	proxy     *url.URL
	previous  *url.URL
	cancel    context.CancelFunc
	timer     *time.Timer
	idle      time.Duration
}

func (s *proxyRequest) stopTimer() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

func checkRedirect(r *http.Request, via []*http.Request) error {
	s, _ := r.Context().Value(proxyKey{}).(*proxyRequest)
	if r.URL.Scheme != "https" || len(via) > 8 || s != nil && s.redirects >= 8 {
		return errors.New("unsafe update redirect")
	}
	if s != nil {
		s.redirects++
		s.req = r
		s.stage, s.proxy, s.previous = environmentProxy, nil, nil
	}
	return nil
}

// 为后续代理和直连保留时间。只限制代理连接和连续无数据的时间，不截短正常下载。
func proxyTimeout(ctx context.Context) time.Duration {
	const limit = 10 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		return min(limit, time.Until(deadline)/3)
	}
	return limit
}

func updateTransport(lookup func(context.Context, *url.URL) (*url.URL, error)) http.RoundTripper {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}
	tr := base.Clone()
	// 使用独立的占位地址匹配 NO_PROXY，避免把未配置或无效的环境变量误判为直连规则。
	bypass := (&httpproxy.Config{
		HTTPSProxy: "http://system.invalid",
		NoProxy:    cmp.Or(os.Getenv("NO_PROXY"), os.Getenv("no_proxy")),
	}).ProxyFunc()
	env := (&httpproxy.Config{HTTPSProxy: cmp.Or(os.Getenv("HTTPS_PROXY"), os.Getenv("https_proxy"))}).ProxyFunc()
	tr.Proxy = func(r *http.Request) (*url.URL, error) {
		ctx := r.Context()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s, _ := ctx.Value(proxyKey{}).(*proxyRequest)
		if s == nil {
			s = &proxyRequest{}
		}
		// net/http 重用的空闲连接过期时，可能会为同一次请求重新调用 Proxy。
		if s.proxy != nil {
			return s.proxy, nil
		}
		s.stopTimer()
		if p, _ := bypass(r.URL); p == nil || s.stage == direct {
			s.stage, s.proxy = direct, nil
			return nil, nil
		}
		var p *url.URL
		if s.stage == environmentProxy {
			p, _ = env(r.URL)
		}
		if p == nil {
			s.stage = systemProxy
			// 不把下载重定向中的临时签名交给 PAC 脚本。
			u := r.URL
			query, cancel := context.WithTimeout(ctx, proxyTimeout(ctx))
			defer cancel()
			var err error
			p, err = lookup(query, &url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath})
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil || p == nil || sameProxy(s.previous, p) {
				s.stage, s.proxy = direct, nil
				return nil, nil
			}
		}
		s.proxy = p
		if s.cancel != nil {
			s.idle = proxyTimeout(ctx)
			s.timer = time.AfterFunc(s.idle, s.cancel)
		}
		return p, nil
	}
	return tr
}

func sameProxy(a, b *url.URL) bool {
	return a != nil && a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host) && a.User.String() == b.User.String()
}

// 区分响应体读取失败和本地写入、大小限制、摘要校验失败。
type responseReader struct {
	io.Reader
	request *proxyRequest
	readErr error
}

func (r *responseReader) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if err != nil {
		r.request.stopTimer()
		if err != io.EOF {
			r.readErr = err
		}
	} else if n > 0 && r.request.timer != nil {
		r.request.timer.Reset(r.request.idle)
	}
	return n, err
}

func (s *proxyRequest) attempt(ctx context.Context, client *http.Client, consume func(io.Reader) error) (bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	defer cancel()
	defer s.stopTimer()
	resp, err := client.Do(s.req.WithContext(context.WithValue(ctx, proxyKey{}, s)))
	if err != nil {
		// CheckRedirect 拒绝的跳转会同时返回响应和错误。
		return resp == nil, err
	}
	defer resp.Body.Close()
	if code := resp.StatusCode; code != http.StatusOK {
		retry := code == http.StatusProxyAuthRequired || code == http.StatusRequestTimeout || code >= 500 && code < 600
		return retry, fmt.Errorf("update server returned %d", code)
	}
	if s.timer != nil {
		s.timer.Reset(s.idle)
	}
	reader := &responseReader{Reader: resp.Body, request: s}
	err = consume(reader)
	return reader.readErr != nil && errors.Is(err, reader.readErr), err
}

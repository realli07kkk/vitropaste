package linkpreview

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

var proxyRange = netip.MustParsePrefix("198.18.0.0/15")

func onlyProxyAddresses(ips []netip.Addr) bool {
	for _, ip := range ips {
		if !proxyRange.Contains(ip.Unmap()) {
			return false
		}
	}
	return len(ips) > 0
}

// 使用独立客户端，避免解析 DNS 服务本身时递归进入预览拨号器。
var dnsClient = &http.Client{
	Transport:     &http.Transport{ForceAttemptHTTP2: true, MaxIdleConns: 2, IdleConnTimeout: 30 * time.Second},
	Timeout:       10 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
}

func resolveProxyHost(ctx context.Context, host string) ([]netip.Addr, error) {
	for _, record := range []string{"A", "AAAA"} {
		query := url.Values{"name": {host}, "type": {record}}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://cloudflare-dns.com/dns-query?"+query.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := dnsClient.Do(req)
		if err != nil {
			return nil, err
		}
		ips, err := dnsAnswers(resp)
		resp.Body.Close()
		if err != nil || len(ips) > 0 {
			return ips, err
		}
	}
	return nil, errAddress
}

func dnsAnswers(resp *http.Response) ([]netip.Addr, error) {
	var answer struct {
		Status int
		TC     bool
		Answer []struct {
			Type int
			Data string
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errAddress
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&answer); err != nil {
		return nil, err
	}
	if answer.Status != 0 || answer.TC {
		return nil, errAddress
	}
	var ips []netip.Addr
	for _, rr := range answer.Answer {
		if rr.Type != 1 && rr.Type != 28 {
			continue
		}
		ip, err := netip.ParseAddr(rr.Data)
		if err != nil || !public(ip) {
			return nil, errAddress
		}
		ips = append(ips, ip)
	}
	return ips, nil
}

// Package linkpreview 仅为用户启用预览的公开网页提取展示信息。
package linkpreview

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
	"golang.org/x/net/idna"
)

var errAddress = errors.New("ineligible link preview address")

// IANA 特殊用途地址中，补足 netip 自带分类与 IPv6 全球单播范围未覆盖的前缀。
var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.31.196.0/24"), netip.MustParsePrefix("192.52.193.0/24"),
	netip.MustParsePrefix("192.175.48.0/24"), netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2620:4f:8000::/48"), netip.MustParsePrefix("3fff::/20"),
}
var ipv6Global = netip.MustParsePrefix("2000::/3")

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || ip.Is6() && !ipv6Global.Contains(ip) {
		return false
	}
	for _, block := range excluded {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

// Normalize 返回缓存键使用的规范 URL。域名解析留到连接前执行。
func Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 8192 || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return "", errAddress
	}
	if strings.HasPrefix(strings.ToLower(raw), "www.") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", errAddress
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	decoded, err := url.QueryUnescape(raw)
	if err != nil || clipboard.ContainsSecret(raw) || clipboard.ContainsSecret(decoded) {
		return "", errAddress
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", errAddress
	}
	for key := range query {
		switch strings.ToLower(key) {
		case "token", "access_token", "refresh_token", "auth_token", "api_key", "apikey", "password", "passwd", "client_secret", "signature", "x-amz-signature", "x-goog-signature":
			return "", errAddress
		}
	}
	if !strings.Contains(host, ":") {
		host, err = idna.Lookup.ToASCII(host)
		if err != nil {
			return "", errAddress
		}
		host = strings.TrimSuffix(host, ".")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !public(ip) {
			return "", errAddress
		}
		host = ip.Unmap().String()
	} else {
		if !strings.Contains(host, ".") || strings.ContainsAny(host, "%:[]") {
			return "", errAddress
		}
		for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa", ".onion"} {
			if strings.HasSuffix(host, suffix) {
				return "", errAddress
			}
		}
	}
	port := u.Port()
	if port != "" && !(u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443") {
		u.Host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	} else {
		u.Host = host
	}
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

func dialPublic(ctx context.Context, network, addr string) (net.Conn, error) {
	// Transport 可让在途连接独立于请求取消，给 DNS 与拨号本身设定上限。
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		// 使用绝对 DNS 名，避免系统追加本机搜索域。
		ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host+".")
		if err != nil {
			return nil, err
		}
		if onlyProxyAddresses(ips) {
			ips, err = resolveProxyHost(ctx, host)
			if err != nil {
				return nil, err
			}
		}
	}
	return dialResolved(ctx, network, port, ips, (&net.Dialer{Timeout: 4 * time.Second}).DialContext)
}

func dialResolved(ctx context.Context, network, port string, ips []netip.Addr, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	for _, ip := range ips {
		if !public(ip) {
			return nil, errAddress
		}
	}
	last := errAddress
	for _, ip := range ips {
		// 直接连接已校验 IP，TLS 仍由 Transport 对原域名验证。
		conn, err := dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

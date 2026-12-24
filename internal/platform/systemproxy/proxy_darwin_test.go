package systemproxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-macos/objc"
)

func TestCFNetworkProxySettings(t *testing.T) {
	c, err := loadCFNetwork()
	if err != nil {
		t.Fatal(err)
	}
	const script = `function FindProxyForURL(url, host) {
		return host === "api.github.com" ? "PROXY 127.0.0.1:8181" : "DIRECT";
	}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ns-proxy-autoconfig")
		io.WriteString(w, script)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	objc.AutoreleasePool(func() {
		settings := objc.ClassID("NSMutableDictionary").Send(objc.Sel("dictionary"))
		set := func(key string, value id) {
			settings.Send(objc.Sel("setObject:forKey:"), value, objc.NSString(key))
		}
		number := func(n int32) id {
			return objc.ClassID("NSNumber").Send(objc.Sel("numberWithInt:"), n)
		}
		check := func(host, want string) {
			t.Helper()
			u := &url.URL{Scheme: "https", Host: host, Path: "/"}
			got, err := c.lookup(ctx, u, settings)
			if err != nil || (got == nil) != (want == "") || got != nil && got.String() != want {
				t.Errorf("%s: got %v, %v; want %q", host, got, err, want)
			}
		}
		check("api.github.com", "")
		set("HTTPSEnable", number(1))
		set("HTTPSProxy", objc.NSString("127.0.0.1"))
		set("HTTPSPort", number(8080))
		set("ExceptionsList", objc.ClassID("NSArray").Send(objc.Sel("arrayWithObject:"), objc.NSString("github.com")))
		check("api.github.com", "http://127.0.0.1:8080")
		check("github.com", "")
		settings.Send(objc.Sel("removeAllObjects"))
		set("SOCKSEnable", number(1))
		set("SOCKSProxy", objc.NSString("::1"))
		set("SOCKSPort", number(1080))
		check("api.github.com", "socks5://[::1]:1080")
		settings.Send(objc.Sel("removeAllObjects"))
		set("ProxyAutoConfigEnable", number(1))
		set("ProxyAutoConfigJavaScript", objc.NSString(script))
		check("api.github.com", "http://127.0.0.1:8181")
		check("github.com", "")
		settings.Send(objc.Sel("removeAllObjects"))
		set("ProxyAutoConfigEnable", number(1))
		set("ProxyAutoConfigURLString", objc.NSString(server.URL+"/proxy.pac"))
		check("api.github.com", "http://127.0.0.1:8181")
		check("github.com", "")
	})
}

package systemproxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/go-macos/objc"
)

type id = objc.ID

type cfNetwork struct {
	settings                                        func() id
	proxies                                         func(id, id) id
	executeURL, executeScript                       func(id, id, uintptr, *streamContext) id
	currentLoop                                     func() id
	addSource                                       func(id, id, id)
	runLoop                                         func(id, float64, bool) int32
	invalidate, release                             func(id)
	callback                                        uintptr
	kind, host, port, pacURL, script                id
	direct, http, https, socks, autoURL, autoScript id
}

// 仅缓存系统函数和常量，不缓存网络切换或代理软件开关前的代理配置。
var loadCFNetwork = sync.OnceValues(func() (*cfNetwork, error) {
	if err := objc.Load(objc.Foundation); err != nil {
		return nil, err
	}
	h, err := objc.Open("/System/Library/Frameworks/CFNetwork.framework/CFNetwork")
	if err != nil {
		return nil, err
	}
	c := new(cfNetwork)
	purego.RegisterLibFunc(&c.settings, h, "CFNetworkCopySystemProxySettings")
	purego.RegisterLibFunc(&c.proxies, h, "CFNetworkCopyProxiesForURL")
	purego.RegisterLibFunc(&c.executeURL, h, "CFNetworkExecuteProxyAutoConfigurationURL")
	purego.RegisterLibFunc(&c.executeScript, h, "CFNetworkExecuteProxyAutoConfigurationScript")
	purego.RegisterLibFunc(&c.currentLoop, purego.RTLD_DEFAULT, "CFRunLoopGetCurrent")
	purego.RegisterLibFunc(&c.addSource, purego.RTLD_DEFAULT, "CFRunLoopAddSource")
	purego.RegisterLibFunc(&c.runLoop, purego.RTLD_DEFAULT, "CFRunLoopRunInMode")
	purego.RegisterLibFunc(&c.invalidate, purego.RTLD_DEFAULT, "CFRunLoopSourceInvalidate")
	purego.RegisterLibFunc(&c.release, purego.RTLD_DEFAULT, "CFRelease")
	var symbol func(uintptr, string) *id
	purego.RegisterLibFunc(&symbol, purego.RTLD_DEFAULT, "dlsym")
	for key, dest := range map[string]*id{
		"kCFProxyTypeKey": &c.kind, "kCFProxyHostNameKey": &c.host, "kCFProxyPortNumberKey": &c.port,
		"kCFProxyAutoConfigurationURLKey": &c.pacURL, "kCFProxyAutoConfigurationJavaScriptKey": &c.script,
		"kCFProxyTypeNone": &c.direct, "kCFProxyTypeHTTP": &c.http, "kCFProxyTypeHTTPS": &c.https,
		"kCFProxyTypeSOCKS": &c.socks, "kCFProxyTypeAutoConfigurationURL": &c.autoURL,
		"kCFProxyTypeAutoConfigurationJavaScript": &c.autoScript,
	} {
		p := symbol(h, key)
		if p == nil {
			return nil, errors.New("missing CFNetwork symbol: " + key)
		}
		*dest = *p
	}
	c.callback = purego.NewCallback(func(result *pacResult, list, failure id) {
		result.list = list.Send(objc.Sel("retain"))
		result.code = int(failure.Send(objc.Sel("code")))
		result.done = true
	})
	return c, nil
})

func Lookup(ctx context.Context, target *url.URL) (proxy *url.URL, err error) {
	c, err := loadCFNetwork()
	if err != nil {
		return nil, err
	}
	objc.AutoreleasePool(func() {
		settings := c.settings()
		if settings == 0 {
			return
		}
		defer c.release(settings)
		proxy, err = c.lookup(ctx, target, settings)
	})
	return proxy, err
}

func (c *cfNetwork) lookup(ctx context.Context, target *url.URL, settings id) (*url.URL, error) {
	u := objc.ClassID("NSURL").Send(objc.Sel("URLWithString:"), objc.NSString(target.String()))
	if u == 0 {
		return nil, errors.New("invalid proxy lookup URL")
	}
	list := c.proxies(u, settings)
	if list == 0 {
		return nil, nil
	}
	defer c.release(list)
	return c.selectProxy(ctx, u, list)
}

func (c *cfNetwork) selectProxy(ctx context.Context, target, list id) (*url.URL, error) {
	for i := range uintptr(list.Send(objc.Sel("count"))) {
		item := list.Send(objc.Sel("objectAtIndex:"), i)
		get := func(key id) id { return item.Send(objc.Sel("objectForKey:"), key) }
		kind := get(c.kind)
		is := func(t id) bool { return objc.Send[bool](kind, objc.Sel("isEqual:"), t) }
		scheme := "http"
		switch {
		case is(c.direct):
			return nil, nil
		case is(c.autoURL), is(c.autoScript):
			if target == 0 {
				continue
			}
			execute, input := c.executeURL, get(c.pacURL)
			if is(c.autoScript) {
				execute, input = c.executeScript, get(c.script)
			}
			if input == 0 {
				continue
			}
			return c.runPAC(ctx, func(client *streamContext) id {
				return execute(input, target, c.callback, client)
			})
		case is(c.socks):
			scheme = "socks5"
		case is(c.http), is(c.https):
			// 系统“安全网页代理 (HTTPS)”指用 HTTP CONNECT 建立隧道。
		default:
			continue
		}
		host := strings.Trim(objc.GoString(get(c.host)), "[]")
		port := int(get(c.port).Send(objc.Sel("integerValue")))
		if host != "" && port > 0 && port <= 65535 {
			return &url.URL{Scheme: scheme, Host: net.JoinHostPort(host, strconv.Itoa(port))}, nil
		}
	}
	return nil, errors.New("no usable system proxy")
}

type pacResult struct {
	list id
	code int
	done bool
}

// 对应 CFStreamClientContext。回调与调用者在同一线程的专用 RunLoop 模式中执行。
type streamContext struct {
	version                      uintptr
	info                         *pacResult
	retain, release, description uintptr
}

func (c *cfNetwork) runPAC(ctx context.Context, start func(*streamContext) id) (*url.URL, error) {
	var result pacResult
	var pin runtime.Pinner
	pin.Pin(&result)
	defer pin.Unpin()
	source := start(&streamContext{info: &result})
	if source == 0 {
		return nil, errors.New("cannot start system proxy script")
	}
	defer c.release(source)
	defer c.invalidate(source)
	mode := objc.NSString("VitroPasteProxyLookup")
	c.addSource(c.currentLoop(), source, mode)
	for !result.done {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if c.runLoop(mode, 0.05, true) == 1 { // kCFRunLoopRunFinished
			break
		}
	}
	if result.list == 0 {
		return nil, fmt.Errorf("system proxy script failed (CFNetwork %d)", result.code)
	}
	defer c.release(result.list)
	return c.selectProxy(ctx, 0, result.list)
}

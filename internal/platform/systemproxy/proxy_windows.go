package systemproxy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
	"github.com/zzl/go-winrtapi/winrt"
)

// 让 Windows 按当前用户的网络设置为目标 URI 解析手动代理、例外和自动配置。
func Lookup(ctx context.Context, target *url.URL) (*url.URL, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr := win32.RoInitialize(win32.RO_INIT_MULTITHREADED); hr < 0 {
		return nil, fmt.Errorf("initialize proxy lookup: HRESULT %#x", uint32(hr))
	}
	defer win32.RoUninitialize()

	factory, err := activationFactory[winrt.IUriRuntimeClassFactory]("Windows.Foundation.Uri", &winrt.IID_IUriRuntimeClassFactory)
	if err != nil {
		return nil, err
	}
	defer factory.Release()
	address := winrt.NewHStr(target.String())
	defer address.Dispose()
	uri, err := object[winrt.IUriRuntimeClass](factory, factory.Vtbl().CreateUri, address.Ptr)
	if err != nil {
		return nil, err
	}
	defer uri.Release()
	network, err := activationFactory[winrt.INetworkInformationStatics]("Windows.Networking.Connectivity.NetworkInformation", &winrt.IID_INetworkInformationStatics)
	if err != nil {
		return nil, err
	}
	defer network.Release()
	op, err := object[winrt.IAsyncOperation[*winrt.IProxyConfiguration]](network, network.Vtbl().GetProxyConfigurationAsync, uintptr(unsafe.Pointer(uri)))
	if err != nil {
		return nil, err
	}
	defer op.Release()
	var info *winrt.IAsyncInfo
	if hr := op.QueryInterface(&winrt.IID_IAsyncInfo, unsafe.Pointer(&info)); hr < 0 {
		return nil, fmt.Errorf("query proxy operation: HRESULT %#x", uint32(hr))
	}
	defer info.Release()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for info.Get_Status() == winrt.AsyncStatus_Started {
		select {
		case <-ctx.Done():
			info.Cancel()
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
	defer info.Close()
	cfg, err := object[winrt.IProxyConfiguration](op, op.Vtbl().GetResults)
	if err != nil {
		return nil, err
	}
	defer cfg.Release()
	uris, err := object[winrt.IVectorView[*winrt.IUriRuntimeClass]](cfg, cfg.Vtbl().Get_ProxyUris)
	if err != nil {
		return nil, err
	}
	defer uris.Release()
	for i := range uris.Get_Size() {
		item, err := object[winrt.IUriRuntimeClass](uris, uris.Vtbl().GetAt, uintptr(i))
		if err != nil {
			return nil, err
		}
		p, err := url.Parse(item.Get_AbsoluteUri())
		item.Release()
		if err != nil || p.Hostname() == "" {
			continue
		}
		switch p.Scheme {
		case "socks":
			p.Scheme = "socks5"
		case "http", "https", "socks5", "socks5h":
		default:
			continue
		}
		return p, nil
	}
	if cfg.Get_CanConnectDirectly() {
		return nil, nil
	}
	return nil, errors.New("no usable system proxy")
}

func activationFactory[T any](class string, iid *syscall.GUID) (*T, error) {
	name := winrt.NewHStr(class)
	defer name.Dispose()
	var out *T
	if hr := win32.RoGetActivationFactory(name.Ptr, iid, unsafe.Pointer(&out)); hr < 0 {
		return nil, fmt.Errorf("%s: HRESULT %#x", class, uint32(hr))
	}
	return out, nil
}

// go-winrtapi 的对象返回值会自动加入当前 COM scope。更新线程独立于 UI，
// 直接检查 HRESULT 并由调用方释放对象，避免接入 UI 线程的生命周期。
func object[T any](owner win32.IUnknownObject, method uintptr, args ...uintptr) (*T, error) {
	var out *T
	var pin runtime.Pinner
	pin.Pin(&out)
	defer pin.Unpin()
	params := append([]uintptr{uintptr(unsafe.Pointer(owner.GetIUnknown()))}, args...)
	params = append(params, uintptr(unsafe.Pointer(&out)))
	hr, _, _ := syscall.SyscallN(method, params...)
	if int32(hr) < 0 || out == nil {
		return nil, fmt.Errorf("system proxy lookup: HRESULT %#x", uint32(hr))
	}
	return out, nil
}

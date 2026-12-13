package backup

import (
	"os"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

var mapView = func() func(windows.Handle, uint32, uint32, uint32, uintptr) *byte {
	var fn func(windows.Handle, uint32, uint32, uint32, uintptr) *byte
	purego.RegisterFunc(&fn, windows.NewLazySystemDLL("kernel32.dll").NewProc("MapViewOfFile").Addr())
	return fn
}()

func mapPayload(f *os.File, size int) ([]byte, func(), error) {
	h, err := windows.CreateFileMapping(windows.Handle(f.Fd()), nil, windows.PAGE_READWRITE, 0, 0, nil)
	if err != nil {
		return nil, nil, err
	}
	defer windows.CloseHandle(h)
	// 保留映射的原生指针类型，视图的生命周期一直延续到调用方显式解除映射。
	// 映射失败时必须在同一个系统线程读取错误码。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	addr := mapView(h, windows.FILE_MAP_WRITE, 0, 0, uintptr(size))
	if addr == nil {
		err := windows.GetLastError()
		if err == nil {
			err = windows.ERROR_GEN_FAILURE
		}
		return nil, nil, os.NewSyscallError("MapViewOfFile", err)
	}
	return unsafe.Slice(addr, size), func() { _ = windows.UnmapViewOfFile(uintptr(unsafe.Pointer(addr))) }, nil
}

//go:build unix

package backup

import (
	"os"

	"golang.org/x/sys/unix"
)

func mapPayload(f *os.File, size int) ([]byte, func(), error) {
	data, err := unix.Mmap(int(f.Fd()), 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, nil, err
	}
	// 即使进程在认证过程中退出，也不保留可读的临时载荷。
	_ = os.Remove(f.Name())
	return data, func() { _ = unix.Munmap(data) }, nil
}

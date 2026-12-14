package paths

import "golang.org/x/sys/windows"

func Desktop() (string, error) {
	// 桌面可能已被重定向到 OneDrive 或其他磁盘。
	return windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
}

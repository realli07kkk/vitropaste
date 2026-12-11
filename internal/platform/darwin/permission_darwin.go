//go:build !cgo

package darwin

const (
	pastePrivacyPane = "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
	privacySettings  = "x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension"
)

type PermissionResult struct {
	Granted        bool `json:"granted"`
	SettingsOpened bool `json:"settingsOpened"`
}

// 系统可能只在第一次请求时显示提示。重复点击仍应帮助用户找到授权开关。
func (i *Input) GuidePastePermission() PermissionResult {
	return guidePermission(i.Permitted, i.RequestPermission, func(address string) bool { return OpenTarget(address, false) })
}

func guidePermission(check, request func() bool, open func(string) bool) PermissionResult {
	if !check() {
		request()
		if !check() {
			return PermissionResult{SettingsOpened: open(pastePrivacyPane) || open(privacySettings)}
		}
	}
	return PermissionResult{Granted: true}
}

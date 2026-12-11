//go:build !cgo

package darwin

import (
	"github.com/go-macos/objc"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
)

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

// 从系统隐私设置扩展获取当前系统的栏目名称，保持主面板和偏好页用词一致。
func PastePrivacyPaneName(lang i18n.Language) string {
	fallback := lang.Text("辅助功能", "Accessibility")
	bundle := send(class("NSBundle"), "bundleWithPath:", objc.NSString("/System/Library/ExtensionKit/Extensions/SecurityPrivacyExtension.appex"))
	selector := objc.Sel("localizedStringForKey:value:table:localizations:")
	if bundle != 0 && objc.Send[bool](bundle, objc.Sel("respondsToSelector:"), selector) {
		tag := lang.Text("zh-Hans", "en")
		locales := send(class("NSArray"), "arrayWithObject:", objc.NSString(tag))
		name := objc.GoString(bundle.Send(selector, objc.NSString("ACCESSIBILITY"), objc.NSString(fallback), objc.NSString("Localizable"), locales))
		if name != "" {
			return name
		}
	}
	return fallback
}

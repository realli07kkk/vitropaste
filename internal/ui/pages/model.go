package pages

import (
	"slices"
	"strconv"

	"github.com/realli07kkk/vitropaste/internal/core/buildinfo"
	"github.com/realli07kkk/vitropaste/internal/core/i18n"
	"github.com/realli07kkk/vitropaste/internal/core/settings"
	"github.com/realli07kkk/vitropaste/internal/core/vision"
	"github.com/realli07kkk/vitropaste/internal/plugins"
	"github.com/realli07kkk/vitropaste/internal/shell"
	"github.com/realli07kkk/vitropaste/internal/storage"
)

type Screen struct {
	Build                     buildinfo.Info
	Vision                    vision.Config
	VisionReady, HasKey       bool
	Plugins                   plugins.Snapshot
	L                         i18n.Language
	Label                     shell.WindowLabel
	Config                    settings.Settings
	Groups                    []storage.Group
	Root, BackupPath, Version string
	OfflineRoot               string
	Paused                    bool
}

func (s Screen) T(zh, en string) string { return s.L.Text(zh, en) }

type ImageAI struct {
	Index                     int
	Text                      string
	Busy, Available, Multiple bool
}

func (a ImageAI) Action() string {
	if a.Multiple {
		return "visionManage"
	}
	if a.Busy {
		return "visionCancel"
	}
	if a.Text != "" {
		return "visionManage"
	}
	return "visionStart"
}
func (a ImageAI) Label(s Screen) string {
	switch a.Action() {
	case "visionCancel":
		return s.T("取消图片理解", "Cancel image analysis")
	case "visionManage":
		return s.T("查看和管理 AI 描述", "Manage image descriptions")
	default:
		return s.T("AI 图片理解", "Describe image with AI")
	}
}

type FileChip struct {
	AI                         ImageAI
	Path, Name, IconURL, Image string
	Directory                  bool
}
type Card struct {
	AI                                                        ImageAI
	Title, Subtitle, SiteIcon                                 string
	DetailMeta, Context                                       string
	Monospace                                                 bool
	Color                                                     string
	Files                                                     []FileChip
	ExtraFiles                                                int
	Actions                                                   []Command
	SubKind                                                   string
	ID, Kind, KindLabel, Source, Time, Summary, Meta          string
	Image, Icon, Note                                         string
	Pinned, Favorite, Sensitive, DeleteAllowed, DeleteConfirm bool
}
type List struct {
	Screen
	Cards          []Card
	Total          int64
	Offset, Height int
	EmptyFilter    string
}

// 文字和链接直接在列表展示。被遮盖的记录仍需保留按住查看原文的入口。
func (s Screen) CanPreview(c Card) bool {
	return c.Kind == "image" || c.Kind == "files" || (c.Sensitive && s.Config.Clipboard.Sensitive.RedactSecrets)
}

type Detail struct {
	Masked       bool
	MarkupSource string
	Screen
	Card                               Card
	Body, Original, Mode, GroupID, Tab string
}
type Choice struct{ Value, Label string }

const loupePath = "M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6M7 10h6M10 7v6"
const cropPath = "M6 2v14a2 2 0 0 0 2 2h14M2 6h2m4 0h8a2 2 0 0 1 2 2v8m0 4v2"

func (d Detail) MultiplePictures() bool {
	found := false
	for _, f := range d.Card.Files {
		if f.Image != "" {
			if found {
				return true
			}
			found = true
		}
	}
	return false
}

type Field struct {
	Path, Label, Type, Value string
	Choices                  []Choice
}
type Section struct {
	Title  string
	Fields []Field
}

func (s Screen) Fields() []Section {
	c := s.Config
	cb := c.Clipboard
	t := s.T
	check := func(key, label string, v bool) Field {
		return Field{Path: key, Label: label, Type: "checkbox", Value: strconv.FormatBool(v)}
	}
	number := func(key, label string, v uint32) Field {
		return Field{Path: key, Label: label, Type: "number", Value: strconv.FormatUint(uint64(v), 10)}
	}
	shortcut := func(key, label, v string) Field { return Field{Path: key, Label: label, Type: "shortcut", Value: v} }
	choose := func(key, label, v string, values ...string) Field {
		f := Field{Path: key, Label: label, Type: "select", Value: v}
		for i := 0; i < len(values); i += 2 {
			f.Choices = append(f.Choices, Choice{values[i], values[i+1]})
		}
		return f
	}
	sections := []Section{
		{t("外观与启动", "Appearance & startup"), []Field{
			choose("appearance.theme", t("外观", "Appearance"), c.Appearance.Theme, "auto", t("跟随系统", "System"), "light", t("浅色", "Light"), "dark", t("深色", "Dark")),
			choose("appearance.language", t("语言", "Language"), c.Appearance.Language, "zh-CN", "简体中文", "en-US", "English"),
			check("general.autoStart", t("登录时启动", "Start at login"), c.General.AutoStart),
			check("general.trayIcon", t("显示菜单栏或托盘图标", "Show menu bar or tray icon"), c.General.TrayIcon),
			check("general.dockIcon", t("显示 Dock 或任务栏图标", "Show Dock or taskbar icon"), c.General.DockIcon),
			check("clipboard.feedback.copySound", t("复制提示音", "Copy sound"), cb.Feedback.CopySound),
		}},
		{t("采集与隐私", "Capture & privacy"), []Field{
			check("clipboard.capture.text", t("纯文本", "Plain text"), cb.Capture.Text), check("clipboard.capture.html", "HTML", cb.Capture.HTML), check("clipboard.capture.rtf", "RTF", cb.Capture.RTF),
			check("clipboard.capture.image", t("图片", "Images"), cb.Capture.Image), check("clipboard.capture.files", t("文件", "Files"), cb.Capture.Files),
			number("clipboard.capture.maxTextMb", t("文本上限（MB，0 为不限）", "Text limit (MB, 0 for unlimited)"), cb.Capture.MaxTextMB),
			number("clipboard.capture.maxImageMb", t("图片上限（MB，0 为不限）", "Image limit (MB, 0 for unlimited)"), cb.Capture.MaxImageMB),
			check("clipboard.sensitive.collectSecrets", t("收录敏感文本", "Keep sensitive text"), cb.Sensitive.CollectSecrets),
			check("clipboard.sensitive.redactSecrets", t("遮盖敏感内容", "Mask sensitive content"), cb.Sensitive.RedactSecrets),
		}},
		{t("快捷键与复用", "Shortcuts & reuse"), []Field{
			shortcut("shortcuts.openClipboard", t("呼出剪贴板", "Open clipboard"), c.Shortcuts.OpenClipboard), shortcut("shortcuts.openPreference", t("打开偏好设置", "Open preferences"), c.Shortcuts.OpenPreference),
			check("clipboard.content.copyPlain", t("复制为纯文本", "Copy as plain text"), cb.Content.CopyPlain), check("clipboard.content.pastePlain", t("粘贴为纯文本", "Paste as plain text"), cb.Content.PastePlain),
			check("clipboard.content.pasteFilesAsPath", t("将文件粘贴为路径", "Paste files as paths"), cb.Content.PasteFilesAsPath),
			check("clipboard.content.copyThenHideWindow", t("复制后隐藏面板", "Hide panel after copying"), cb.Content.CopyThenHideWindow),
			check("clipboard.content.autoFavorite", t("复用时收藏", "Favorite on reuse"), cb.Content.AutoFavorite), check("clipboard.content.updateOnReuse", t("复用时刷新使用时间", "Update time on reuse"), cb.Content.UpdateOnReuse),
			choose("clipboard.content.autoPaste", t("点击记录", "Record activation"), cb.Content.AutoPaste, "disabled", t("仅选中", "Select only"), "doubleClickPaste", t("双击粘贴", "Double click to paste"), "singleClickPaste", t("单击粘贴", "Click to paste"), "doubleClickCopy", t("双击复制", "Double click to copy"), "singleClickCopy", t("单击复制", "Click to copy")),
		}},
		{t("历史与预览", "History & preview"), []Field{
			choose("clipboard.content.sort", t("排序", "Sort by"), cb.Content.Sort, "updatedAtDesc", t("最近使用", "Last used"), "createdAtDesc", t("创建时间", "Created"), "useCountDesc", t("使用次数", "Use count")),
			number("clipboard.history.maxCount", t("最多保留条数（0 为不限）", "Record limit (0 for unlimited)"), cb.History.MaxCount),
			number("clipboard.history.retention.value", t("保留时长", "Retention period"), cb.History.Retention.Value),
			choose("clipboard.history.retention.unit", t("保留单位", "Retention unit"), cb.History.Retention.Unit, "forever", t("永久", "Forever"), "hours", t("小时", "Hours"), "days", t("天", "Days"), "weeks", t("周", "Weeks"), "months", t("月", "Months")),
			number("clipboard.history.cleanupIntervalHours", t("定时清理间隔（小时，0 为自动）", "Cleanup interval (hours, 0 for automatic)"), cb.History.CleanupIntervalHours),
			check("clipboard.content.fetchLinkMetadata", t("联网获取公开链接的网页标题和站点图标", "Fetch titles and site icons for public links online"), cb.Content.FetchLinkMetadata),
			check("clipboard.preview.imageHoverEnabled", t("悬停预览图片", "Hover to preview images"), cb.Preview.ImageHoverEnabled),
			check("clipboard.preview.spaceEnabled", t("空格预览", "Space to preview"), cb.Preview.SpaceEnabled),
			check("clipboard.content.deleteConfirm", t("删除前确认", "Confirm deletion"), cb.Content.DeleteConfirm), check("clipboard.content.deletePinnedItems", t("允许手动删除置顶项", "Allow deleting pinned items"), cb.Content.DeletePinnedItems), check("clipboard.content.deleteFavoriteItems", t("允许手动删除收藏项", "Allow deleting favorites"), cb.Content.DeleteFavoriteItems),
		}},
	}
	controls := []Field{
		choose("clipboard.window.position", t("呼出位置", "Panel position"), cb.Window.Position, "center", t("屏幕中央", "Center"), "remember", t("记住位置", "Remember"), "followCursor", t("跟随鼠标", "Near cursor")),
		check("clipboard.search.defaultFocus", t("呼出时聚焦搜索", "Focus search on open"), cb.Search.DefaultFocus),
		check("clipboard.search.clearOnHide", t("隐藏时清空搜索", "Clear search on hide"), cb.Search.ClearOnHide),
		check("clipboard.window.scrollToTopOnOpen", t("呼出时回到顶部", "Scroll to top on open"), cb.Window.ScrollToTopOnOpen),
		check("clipboard.window.lightweightMode", t("释放空闲窗口", "Release idle windows"), cb.Window.LightweightMode),
		number("clipboard.window.idleDestroySeconds", t("空闲秒数", "Idle seconds"), cb.Window.IdleDestroySeconds),
		choose("clipboard.window.selectRangeOnOpen", t("打开时的范围", "Range on open"), cb.Window.SelectRangeOnOpen, "preserve", t("记忆", "Remember"), "all", t("全部", "All"), "favorite", t("收藏", "Favorites")),
		choose("clipboard.window.selectCategoryOnOpen", t("打开时的类别", "Category on open"), cb.Window.SelectCategoryOnOpen, "preserve", t("记忆", "Remember"), "all", t("全部", "All"), "text", t("文本", "Text"), "image", t("图片", "Images"), "link", t("链接", "Links"), "files", t("文件", "Files")),
	}
	group := choose("clipboard.window.selectGroupOnOpen", t("打开时的分组", "Group on open"), cb.Window.SelectGroupOnOpen, "preserve", t("记忆", "Remember"), "all", t("全部", "All"))
	for _, g := range s.Groups {
		if !g.Hidden {
			group.Choices = append(group.Choices, Choice{"group:" + g.ID, g.Name})
		}
	}
	if !slices.ContainsFunc(group.Choices, func(o Choice) bool { return o.Value == group.Value }) {
		group.Value = "all"
	}
	controls = append(controls, group)
	sections = append(sections, Section{t("窗口与导航", "Panel & navigation"), controls})
	sections = append(sections, Section{t("显示与操作", "Display & actions"), []Field{
		number("clipboard.display.textMaxLines", t("摘要行数", "Summary lines"), uint32(cb.Display.TextMaxLines)),
		number("clipboard.display.imageMaxHeight", t("缩略图最大高度（受行高限制）", "Maximum thumbnail height (within row)"), uint32(cb.Display.ImageMaxHeight)),
		number("clipboard.display.fileMaxCount", t("文件展示数量", "Visible files"), uint32(cb.Display.FileMaxCount)),
		choose("clipboard.preview.hoverDelayMs", t("预览延迟", "Preview delay"), cb.Preview.HoverDelayMS, "ms300", "300 ms", "ms500", "500 ms", "ms1000", "1000 ms"),
		choose("clipboard.content.middleClick", t("中键行为", "Middle click"), cb.Content.MiddleClick, "disabled", t("仅选中", "Select only"), "singleClickPaste", t("粘贴", "Paste"), "singleClickCopy", t("复制", "Copy"), "singleClickPastePlain", t("粘贴纯文本", "Paste plain text"), "singleClickCopyPlain", t("复制纯文本", "Copy plain text")),
		check("clipboard.content.deleteFavoriteConfirm", t("删除收藏时确认", "Confirm deletion of favorites"), cb.Content.DeleteFavoriteConfirm),
		check("clipboard.content.deletePinnedConfirm", t("删除置顶时确认", "Confirm deletion of pinned records"), cb.Content.DeletePinnedConfirm),
		check("clipboard.content.deleteFavoriteItemsOnlyInFavoriteGroup", t("仅在收藏分类删除收藏项", "Delete favorites only from Favorites"), cb.Content.DeleteFavoriteItemsOnlyInFavoriteGroup),
	}})
	return sections
}

type Command struct {
	Action, Label, Value string
	Plain, Confirm       bool
}

func (s Screen) Commands(c Card, tab string) []Command {
	t := s.T
	all := map[string]Command{
		"paste": {Action: "paste", Label: t("粘贴", "Paste")}, "copy": {Action: "copy", Label: t("复制", "Copy")},
		"pastePlain": {Action: "paste", Label: t("粘贴纯文本", "Paste plain text"), Plain: true},
		"pastePath":  {Action: "paste", Label: t("粘贴路径", "Paste paths"), Plain: true},
		"copyPlain":  {Action: "copy", Label: t("复制纯文本", "Copy plain text"), Plain: true},
		"openLink":   {Action: "openLink", Label: t("打开链接", "Open link")}, "sendEmail": {Action: "sendEmail", Label: t("写邮件", "Email")},
		"reveal": {Action: "reveal", Label: t("显示位置", "Reveal file")}, "note": {Action: "editNote", Label: t("备注", "Note")},
		"pinItem": {Action: "pin", Label: pinHint(s, c.Pinned), Value: strconv.FormatBool(!c.Pinned)},
		"delete":  {Action: "delete", Label: t("删除", "Delete"), Confirm: s.Config.Clipboard.Content.DeleteConfirm},
	}
	opts := s.Config.Clipboard.Content
	allowed, confirm := opts.DeletePolicy(c.Pinned, c.Favorite, tab)
	if !allowed {
		delete(all, "delete")
	} else {
		del := all["delete"]
		del.Confirm = confirm
		all["delete"] = del
	}
	if c.Sensitive && s.Config.Clipboard.Sensitive.RedactSecrets {
		delete(all, "note")
	}
	if c.Kind != "files" {
		delete(all, "pastePath")
	}
	if c.Kind != "text" {
		delete(all, "pastePlain")
		delete(all, "copyPlain")
	}
	if c.SubKind != "url" {
		delete(all, "openLink")
	}
	if c.SubKind != "email" {
		delete(all, "sendEmail")
	}
	if c.Kind != "files" && c.Kind != "image" && c.SubKind != "path" {
		delete(all, "reveal")
	}
	var list []Command
	for _, action := range opts.ItemActionOrder {
		if cmd, ok := all[action]; ok && slices.Contains(opts.ItemActions, action) {
			list = append(list, cmd)
		}
	}
	return list
}

func configurableActions(items []string) []string {
	return slices.DeleteFunc(slices.Clone(items), func(a string) bool { return a == "star" })
}

func pinHint(s Screen, pinned bool) string {
	if pinned {
		return s.T("取消置顶", "Unpin")
	}
	return s.T("置顶", "Pin")
}

func favoriteHint(s Screen, active bool) string {
	if active {
		return s.T("取消收藏", "Remove from favorites")
	}
	return s.T("收藏", "Add to favorites")
}

func confirmText(s Screen, confirm bool) string {
	if confirm {
		return s.T("删除这条记录？", "Delete this record?")
	}
	return ""
}

func numericMin(path string) string {
	if path == "clipboard.window.idleDestroySeconds" {
		return "5"
	}
	return "0"
}
func numericMax(path string) string {
	switch path {
	case "clipboard.display.textMaxLines", "clipboard.display.fileMaxCount":
		return "255"
	case "clipboard.display.imageMaxHeight":
		return "65535"
	}
	return "4294967295"
}

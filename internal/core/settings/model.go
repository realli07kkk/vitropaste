package settings

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/realli07kkk/vitropaste/internal/core/clipboard"
)

type Settings struct {
	General    General    `json:"general"`
	Appearance Appearance `json:"appearance"`
	Shortcuts  Shortcuts  `json:"shortcuts"`
	Clipboard  Clipboard  `json:"clipboard"`
	Onboarding Onboarding `json:"onboarding"`
	Update     Update     `json:"update"`
}

type General struct {
	AutoStart  bool `json:"autoStart"`
	RunAsAdmin bool `json:"runAsAdmin"`
	TrayIcon   bool `json:"trayIcon"`
	DockIcon   bool `json:"dockIcon"`
}

type Appearance struct {
	Theme            string `json:"theme"`
	Language         string `json:"language"`
	GlassStyle       string `json:"glassStyle"`
	RegularGlassTint uint8  `json:"regularGlassTint"`
	ClearGlassTint   uint8  `json:"clearGlassTint"`
}

type Shortcuts struct {
	OpenClipboard  string `json:"openClipboard"`
	OpenPreference string `json:"openPreference"`
	WinV           bool   `json:"winV"`
}

type Onboarding struct {
	Completed    bool         `json:"completed"`
	LastStep     uint32       `json:"lastStep"`
	LegacyImport LegacyImport `json:"legacyImport"`
}

type LegacyImport struct {
	Checked     bool     `json:"checked"`
	Imported    bool     `json:"imported"`
	ImportTypes []string `json:"importTypes"`
	ImportedAt  *string  `json:"importedAt"`
}

type Update struct {
	AutoCheck      bool    `json:"autoCheck"`
	Frequency      string  `json:"frequency"`
	IncludeBeta    bool    `json:"includeBeta"`
	IncludeNightly bool    `json:"includeNightly"`
	LastCheckedAt  *string `json:"lastCheckedAt"`
	SkippedVersion *string `json:"skippedVersion"`
}

type Clipboard struct {
	Capture   Capture   `json:"capture"`
	Content   Content   `json:"content"`
	Display   Display   `json:"display"`
	Sensitive Sensitive `json:"sensitive"`
	History   History   `json:"history"`
	Search    Search    `json:"search"`
	Window    Window    `json:"window"`
	Preview   Preview   `json:"preview"`
	Feedback  Feedback  `json:"feedback"`
	Filters   Filters   `json:"filters"`
}

type Capture struct {
	Text       bool     `json:"text"`
	HTML       bool     `json:"html"`
	RTF        bool     `json:"rtf"`
	Image      bool     `json:"image"`
	Files      bool     `json:"files"`
	MaxTextMB  uint32   `json:"maxTextMb"`
	MaxImageMB uint32   `json:"maxImageMb"`
	Order      []string `json:"order"`
}

type Content struct {
	FetchLinkMetadata                      bool     `json:"fetchLinkMetadata"`
	AutoPaste                              string   `json:"autoPaste"`
	MiddleClick                            string   `json:"middleClick"`
	CopyPlain                              bool     `json:"copyPlain"`
	CopyThenHideWindow                     bool     `json:"copyThenHideWindow"`
	PastePlain                             bool     `json:"pastePlain"`
	PasteFilesAsPath                       bool     `json:"pasteFilesAsPath"`
	ShowOriginalPreview                    bool     `json:"showOriginalPreview"`
	DeleteConfirm                          bool     `json:"deleteConfirm"`
	DeleteFavoriteItems                    bool     `json:"deleteFavoriteItems"`
	DeleteFavoriteConfirm                  bool     `json:"deleteFavoriteConfirm"`
	DeletePinnedItems                      bool     `json:"deletePinnedItems"`
	DeletePinnedConfirm                    bool     `json:"deletePinnedConfirm"`
	DeleteFavoriteItemsOnlyInFavoriteGroup bool     `json:"deleteFavoriteItemsOnlyInFavoriteGroup"`
	AutoFavorite                           bool     `json:"autoFavorite"`
	UpdateOnReuse                          bool     `json:"updateOnReuse"`
	Sort                                   string   `json:"sort"`
	ItemActions                            []string `json:"itemActions"`
	ItemActionOrder                        []string `json:"itemActionOrder"`
}

// DeletePolicy 同时供列表、右键菜单及最终删除校验使用。
func (c Content) DeletePolicy(pinned, favorite bool, tab string) (allowed, confirm bool) {
	if pinned && !c.DeletePinnedItems || favorite && (!c.DeleteFavoriteItems || c.DeleteFavoriteItemsOnlyInFavoriteGroup && tab != "favorite") {
		return false, false
	}
	return true, c.DeleteConfirm || pinned && c.DeletePinnedConfirm || favorite && c.DeleteFavoriteConfirm
}

type Display struct {
	TextMaxLines   uint8  `json:"textMaxLines"`
	ImageMaxHeight uint16 `json:"imageMaxHeight"`
	FileMaxCount   uint8  `json:"fileMaxCount"`
}

type Sensitive struct {
	CollectSecrets bool `json:"collectSecrets"`
	RedactSecrets  bool `json:"redactSecrets"`
}

type History struct {
	Retention            Retention `json:"retention"`
	MaxCount             uint32    `json:"maxCount"`
	CleanupIntervalHours uint32    `json:"cleanupIntervalHours"`
}

type Retention struct {
	Value uint32 `json:"value"`
	Unit  string `json:"unit"`
}

type Search struct {
	DefaultFocus bool `json:"defaultFocus"`
	ClearOnHide  bool `json:"clearOnHide"`
}

type Window struct {
	Position             string `json:"position"`
	ScrollToTopOnOpen    bool   `json:"scrollToTopOnOpen"`
	SelectRangeOnOpen    string `json:"selectRangeOnOpen"`
	SelectCategoryOnOpen string `json:"selectCategoryOnOpen"`
	SelectGroupOnOpen    string `json:"selectGroupOnOpen"`
	LightweightMode      bool   `json:"lightweightMode"`
	IdleDestroySeconds   uint32 `json:"idleDestroySeconds"`
}

type Preview struct {
	HoverDelayMS      string `json:"hoverDelayMs"`
	ImageHoverEnabled bool   `json:"imageHoverEnabled"`
	SpaceEnabled      bool   `json:"spaceEnabled"`
}

type Feedback struct {
	CopySound bool `json:"copySound"`
}

type Filters struct {
	ExcludedAppIDs []string `json:"excludedAppIds"`
}

var formats = []string{"files", "image", "html", "rtf", "text"}
var actions = []string{"paste", "pastePlain", "pastePath", "copy", "copyPlain", "openLink", "sendEmail", "reveal", "note", "star", "pinItem", "delete"}

func Defaults(locale string) Settings {
	language := "zh-CN"
	if locale != "" && !strings.HasPrefix(strings.ToLower(locale), "zh") {
		language = "en-US"
	}
	excluded := []string{}
	if runtime.GOOS == "darwin" {
		excluded = []string{"com.apple.keychainaccess", "com.apple.Passwords"}
	}
	return Settings{
		General:    General{TrayIcon: true},
		Appearance: Appearance{Theme: "auto", Language: language, GlassStyle: "regular", RegularGlassTint: 20, ClearGlassTint: 65},
		Shortcuts:  Shortcuts{OpenClipboard: "Alt+C", OpenPreference: "Alt+X"},
		Onboarding: Onboarding{LegacyImport: LegacyImport{ImportTypes: []string{}}},
		Update:     Update{AutoCheck: true, Frequency: "daily"},
		Clipboard: Clipboard{
			Capture:   Capture{Text: true, HTML: true, RTF: true, Image: true, Files: true, MaxTextMB: 4, MaxImageMB: 100, Order: slices.Clone(formats)},
			Sensitive: Sensitive{CollectSecrets: true, RedactSecrets: true}, Filters: Filters{ExcludedAppIDs: excluded},
			Content: Content{FetchLinkMetadata: true, AutoPaste: "doubleClickPaste", MiddleClick: "disabled", ShowOriginalPreview: true, DeleteConfirm: true, DeleteFavoriteConfirm: true, DeletePinnedConfirm: true, DeleteFavoriteItemsOnlyInFavoriteGroup: true, UpdateOnReuse: true, Sort: "updatedAtDesc", ItemActions: []string{"copy", "pinItem", "delete"}, ItemActionOrder: slices.DeleteFunc(slices.Clone(actions), func(a string) bool { return a == "star" })},
			Display: Display{TextMaxLines: 3, ImageMaxHeight: 64, FileMaxCount: 3}, History: History{Retention: Retention{Unit: "forever"}},
			Search: Search{ClearOnHide: true}, Window: Window{Position: "center", ScrollToTopOnOpen: true, SelectRangeOnOpen: "preserve", SelectCategoryOnOpen: "preserve", SelectGroupOnOpen: "preserve", LightweightMode: true, IdleDestroySeconds: 60},
			Preview:  Preview{HoverDelayMS: "ms500", ImageHoverEnabled: true, SpaceEnabled: true},
			Feedback: Feedback{CopySound: true},
		},
	}
}

func (c Capture) OrderedKinds() []string {
	var order []string
	for _, list := range [][]string{c.Order, formats} {
		for _, k := range list {
			if !slices.Contains(order, k) {
				order = append(order, k)
			}
		}
	}
	return order
}
func (s Settings) TextPolicy() clipboard.TextPolicy {
	c := s.Clipboard.Capture
	p := clipboard.TextPolicy{MaxBytes: uint64(c.MaxTextMB) << 20, CollectSecrets: s.Clipboard.Sensitive.CollectSecrets}
	for _, k := range c.OrderedKinds() {
		if k == "text" && c.Text || k == "html" && c.HTML || k == "rtf" && c.RTF {
			p.Order = append(p.Order, clipboard.TextFormat(k))
		}
	}
	return p
}
func (s Settings) validate() error {
	c := s.Clipboard
	if s.Appearance.RegularGlassTint > 100 || s.Appearance.ClearGlassTint > 100 {
		return fmt.Errorf("glass tint must be between 0 and 100")
	}
	enums := []struct {
		value   string
		choices string
	}{
		{s.Appearance.Theme, "auto light dark"}, {s.Appearance.Language, "zh-CN en-US"}, {s.Update.Frequency, "daily weekly monthly"},
		{s.Appearance.GlassStyle, "regular clear frosted"},
		{c.Window.Position, "center remember followCursor"}, {c.Window.SelectRangeOnOpen, "preserve all favorite"},
		{c.Window.SelectCategoryOnOpen, "preserve all text image link files"}, {c.Preview.HoverDelayMS, "ms300 ms500 ms1000"},
		{c.History.Retention.Unit, "forever hours days weeks months"}, {c.Content.Sort, "updatedAtDesc createdAtDesc useCountDesc"},
		{c.Content.AutoPaste, "disabled singleClickPaste doubleClickPaste singleClickCopy doubleClickCopy"},
		{c.Content.MiddleClick, "disabled singleClickPaste singleClickPastePlain singleClickCopy singleClickCopyPlain"},
	}
	for _, e := range enums {
		if !slices.Contains(strings.Fields(e.choices), e.value) {
			return fmt.Errorf("unknown setting choice %q", e.value)
		}
	}
	for _, group := range []struct{ values, choices []string }{{c.Capture.Order, formats}, {c.Content.ItemActions, actions}, {c.Content.ItemActionOrder, actions}, {s.Onboarding.LegacyImport.ImportTypes, []string{"normal", "favorite"}}} {
		for _, v := range group.values {
			if !slices.Contains(group.choices, v) {
				return fmt.Errorf("unknown setting choice %q", v)
			}
		}
	}
	g := c.Window.SelectGroupOnOpen
	if g != "all" && g != "preserve" && !(strings.HasPrefix(g, "group:") && strings.TrimSpace(g[6:]) != "") {
		return fmt.Errorf("invalid open group selection")
	}
	seen := map[string]bool{}
	for _, binding := range []string{s.Shortcuts.OpenClipboard, s.Shortcuts.OpenPreference} {
		var keys []string
		for key := range strings.SplitSeq(binding, "+") {
			if key = strings.ToLower(strings.TrimSpace(key)); key != "" {
				keys = append(keys, key)
			}
		}
		key := strings.Join(keys, "+")
		if key == "" {
			continue
		}
		if seen[key] {
			return fmt.Errorf("duplicate global shortcut %q", binding)
		}
		seen[key] = true
	}
	return nil
}

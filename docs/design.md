# VitroPaste 界面设计契约

本文档定义 VitroPaste 跨平台（macOS / Windows）界面的视觉、几何、材质、卡片形态与交互契约。后续涉及页面结构、样式、窗口玻璃或交互反馈的改动均应以此为基准；若有意调整既有设计约定，必须在同一变更中同步更新本文档。

关联代码入口：
- 窗口半径与规格：`internal/shell/shell.go`
- 原生玻璃着色与合成：`internal/shell/darwin/app_darwin.go`、`internal/shell/darwin/glass_darwin.go`、`internal/shell/windows/compositor_windows.go`、`internal/shell/windows/glass_effect_windows.go`、`internal/shell/windows/animation_windows.go`、`internal/shell/windows/motion.go`
- 窗口定位、外部收起与非激活导航：`internal/shell/darwin/position_darwin.go`、`internal/shell/darwin/outside_darwin.go`、`internal/shell/windows/position_windows.go`、`internal/shell/windows/navigation_windows.go`
- 页面结构、卡片派生与安全预览：`internal/ui/pages/screens.templ`、`internal/ui/pages/model.go`、`internal/ui/router.go`、`internal/ui/card.go`、`internal/ui/link_preview.go`、`internal/core/richtext/render.go`
- 样式与交互：`internal/ui/assets/glass.css`、`internal/ui/assets/app.js`

---

## 1. 设计定位与核心原则

VitroPaste 采用 **原生玻璃浮窗极简列表**（macOS Spotlight / Liquid Glass 与 Windows Fluent Acrylic 统一语义）：

1. **内容直接呼吸在玻璃上**：主列表摒弃“灰底板 + 实白厚卡片”的盒中盒结构，常态记录透明落底、仅以极细分割线区分，激活或悬停时再浮起高光玻璃层。
2. **同心圆角与严格对齐**：所有嵌套容器遵循同心圆角与统一边距基准，避免圆角曲率冲突与错位。
3. **内容优先、常态零噪声**：正文永远是第一视觉焦点；元信息降权、操作按钮按需显现，不铺满常驻线框图标。
4. **双端单套实现**：macOS 与 Windows 共用同一套 HTML DOM 与主 CSS，仅通过 `data-platform` 覆盖少量材质对比度 Token 与原生标题栏避让规则，不维护两套平行 UI。

---

## 2. 窗口规格、几何与同心圆角契约

### 2.1 窗口规格与职责

全部 7 个窗口标签定义在 `internal/shell/shell.go`：

| 窗口标签 | 路由 | 默认尺寸（CSS px） | `Focusable` | `FitsContent` | 用途与备注 |
| --- | --- | --- | --- | --- | --- |
| `clipboard` | `/` | `966 × 595` | `false` | `false` | 主剪贴板浮窗；支持缩放（macOS 可调整窗口边框；Windows 右下角 `16×16` `HTBOTTOMRIGHT` 热区） |
| `clipboard-preview` | `/preview` | `360 × 310` | `false` | `true` | 保留的独立预览窗口路由；当前主面板默认使用面板内居中 `#preview` 浮层 |
| `preference` | `/preference` | `760 × 610` | `true` | `false` | 偏好设置（`.dialog-page`） |
| `onboarding` | `/onboarding` | `620 × 470` | `true` | `false` | 首次引导（`.dialog-page.onboarding`） |
| `update` | `/update` | `500 × 360` | `true` | `false` | 软件更新（`.dialog-page`） |
| `context-menu` | `/context-menu` | `240 × 350` | `false` | `true` | 记录右键/更多操作菜单，按内容尺寸同步原生玻璃 |
| `context-submenu` | `/context-submenu` | `220 × 260` | `false` | `true` | 移至分组二级菜单，按内容尺寸同步原生玻璃 |

### 2.2 圆角与对齐基准

| 要素 | 约定值 | 说明 |
| --- | --- | --- |
| 主窗口圆角 | `22px`（`shell.PanelRadius`） | 原生窗口裁切（macOS 启用 `continuous` 曲率）与 `main` 保持一致 |
| 确认弹窗圆角 | `16px` | `dialog` 模态确认框 |
| 预览浮层 / 原生浮窗圆角 | `14px`（`shell.PreviewRadius`） | 主面板内联 `#preview`、右键菜单 `.menu`，以及 `FitsContent` 窗口原生 `SyncPreviewGlass` 裁切半径 |
| 主面板水平内边距 | `10px` | `.toolbar`（`10px 10px 9px`）与 `#scroll`（`6px 10px 14px`）左右对齐一致 |
| 内层容器圆角 | `12px` | 严格满足 `innerRadius = 22 - 10 = 12`（适用于 `.search-field`、`.record`、`.card`、`details`） |
| 提示条圆角 | `10px` | 底部浮层 `#notice` |
| 表单输入 / 录制按钮 / 预览图圆角 | `9px` | `input`、`select`、`textarea`、`.shortcut-capture`、`.preview-image` |
| 工具按钮 / 菜单项 / 拖拽标 / 色块圆角 | `8px` | `.tool-icon`、`.menu button`（`14 - 6 = 8` 同心圆角）、`.brand-mark`、`.color-swatch` |
| 行操作 / 缩略图 / 清除键圆角 | `7px` | `.record-actions button`、`.search-clear`、`.shortcut-clear`、`.record-image` |
| 键帽 / 语义图标 / 来源图标圆角 | `6px` / `5px` / `3px` | `.shortcut-keys kbd` / `.semantic-icon` / `.meta-main img` |
| 胶囊按钮与标签圆角 | `999px` | 通用 `button`、`.group-clear`、`.note-pill`、`.file-chip`、`.detail-meta` |

### 2.3 几何与虚拟滚动硬性约束

- **禁止使用 `corner-shape: squircle`**（WebKit 与 Chromium 支持不一致），禁止内层元素圆角大于外层容器圆角。
- **虚拟滚动行高契约**：`.record` 的总占高（`height + margin-bottom`）必须精确等于 `--row-height`（CSS 为 `calc(var(--row-height, 106px) - 2px)` 与 `margin: 0 0 2px`；`app.js` 初始回退 `rangeHeight = 106`，首次 `layout()` 统一写入服务端下发的 `data-height`），并与 `router.go` 的行高公式同步：
  ```go
  max(80, 46+int(TextMaxLines)*20)
  ```
  - 列表密度复用 `TextMaxLines`。紧凑 2 行、标准 3 行、宽松 4 行，分别对应 `86px`、`106px`、`126px`，也可自定义行数。默认 `TextMaxLines = 3` 对应 `106px`。行内边距 `8px 12px`、主副区 `gap: 5px`、页脚 `.meta` 固定 `22px`，因此 `.record-body` 实际可用高度约为 `rowHeight - 45px`（默认约 `61px`）。
  - 缩略图（`.record-image`）受 `max-height: min(100%, var(--image-height, 64px))` 与 `max-width: 44%` 双重限制，不会撑破行高。
  - 虚拟滚动单批分页默认 `limit = 30`；滚动接近当前窗口顶部（`first < offset + 2`）或底部（`first + visible > offset + count - 3`）时，向后/向前以 `max(0, first - 6)` 重新拉取片段并维持当前选中态。
- **Windows 独立穿透伴随阴影窗**：无边框 `WS_EX_NOREDIRECTIONBITMAP` 主窗口保持与可见面板一致的尺寸，外投影托管在紧贴主窗口 Z-order 正下方的独立伴随窗口（`WS_EX_NOREDIRECTIONBITMAP | WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW`，主窗口四周外扩 `28/22/28/38 DIP`，`FitsContent` 浮窗外扩 `20/14/20/26 DIP`），保证大半径连续圆角外投影完整呈现，同时阴影区域 100% 跨进程鼠标穿透给底层应用窗口。

---

## 3. 玻璃材质与双端对比度契约

原生层负责实时背景模糊与折射，CSS 层只做干净的中性雾面、镜面高光与语义分层，**禁止在浅色模式下叠加重度灰蓝蒙层压死原生通透感**。

### 3.1 原生层着色与合成
- **macOS**（`app_darwin.go`、`glass_darwin.go`）
  - macOS 26 起，偏好设置的「外观与启动」提供三段单选控件。新装和旧配置缺少 `appearance.glassStyle` 时使用标准玻璃。切换样式在原有 `NSGlassEffectView` 上完成，保留窗口几何、焦点和缩放状态。跟随系统时由 WebKit 的 `glassTint` 回报实际明暗。
  - 标准玻璃（`regular`）使用 Regular，浅色向 sRGB(0.96, 0.97, 0.99) 着色，深色向 sRGB(0.07, 0.07, 0.08) 着色。`appearance.regularGlassTint` 默认为 20%。
  - 通透玻璃（`clear`）使用 Clear，浅色使用纯白，深色使用纯黑。`appearance.clearGlassTint` 默认为 65%，用来保护反差较大的窗后背景上的正文。两个滑块均允许 0–100，0 恢复系统着色。拖动仅预览偏好窗口，提交后同步所有窗口，包括隐藏的主面板。
  - 磨砂玻璃（`frosted`）沿用旧版 Regular，浅色为 sRGB(0.96, 0.97, 0.99, 0.06)，深色保持 `nil`，保留原有 CSS 底雾。旧系统或原生玻璃创建失败时使用 `NSVisualEffectView`（`material = 13` HUDWindow、`blendingMode = 0` behindWindow、`state = 1` active），不显示不可用的样式控件，不覆盖已保存偏好。
  - 原生层分别检测私有选择器。标准玻璃用 `set_subduedState:` 抑制聚焦增亮，其他两种样式恢复 0。通透或有着色的标准玻璃用 `_setForceMainAppearance:` 保持非激活面板的着色。停用时只撤回本应用设置的覆盖。接口缺失时沿用系统外观。
  - `WKWebView` 关闭背景绘制（`drawsBackground = false`）并使用 `nonPersistentDataStore`；外观随偏好同步为 `NSAppearanceNameAqua`、`NSAppearanceNameDarkAqua` 或系统默认（`nil`）。
- **Windows**（`glass_effect_windows.go`、`compositor_windows.go`、`webview_windows.go`）：
  - 使用 `Windows.UI.Composition` 采样窗后内容。`vibrancy` 模式使用 `GaussianBlur(18 × DPI，限幅 16~44px)`、饱和度（浅色 1.85 / 深色 1.75）和预乘 Alpha 的 `ColorMatrix`（浅色斜率 `0.48`、偏置 `0.41/0.42/0.435` 为纯白背景预留顶部余量；深色红通道 `0.46×背景 + 0.04`）。浅色 6% / 深色 12% 的着色由独立子视觉绘制，与背景共用圆角裁切。透明 WebView2 在两者之上绘制文字和控件。
  - 完整效果创建或绑定失败时，`blur` 模式单独模糊宿主背景，并使用浅色 50% / 深色 62% 的着色维持可读性。RDP、系统关闭透明、宿主采样不可用或基础模糊也失败时，`solid` 模式使用不透明冷银灰（`0xf2eae6ff`）或炭灰（`0x2b2421ff`）。窗口显示时复查会话策略，系统设置、合成器、DPI 或主题变化时更新材质。日志 `window backdrop` 记录窗口标签与选用模式。
  - 系统允许采样但意外降级时，重显窗口才尝试恢复。每次至少间隔 30 秒，同一环境最多重试 3 次。环境变化或恢复完整材质后重置次数。日志包含笔刷绑定模式、策略、主题、缩放和重试次数，画面效果仍需真机验证。
  - 实验开关 `VITROPASTE_EDGE_OPTICS=1` 仅对主面板的 `vibrancy` 生效，默认关闭。在着色层下用两个中空九宫格复用同一背景笔刷，外侧 3 DIP 的目标缩放为 1.08，向内到 8 DIP 为 1.02，中心及 WebView 保持不变。边缘创建或绑定异常时独立停用。启用前需在 100%、125%、150%、200% 缩放验证接缝、可读性与跨屏拖动，拖动帧耗时 P95 增幅目标不超过 10%。
  - 独立穿透的伴随窗用双层 `DropShadow` 绘制外阴影。主窗口环境影模糊半径为 `26 × DPI`、垂直偏移为 `+8 × DPI`，接触影为 `6/+1.5`，`FitsContent` 浮窗分别为 `18/+5` 与 `4/+1`。阴影透明度随深浅色同步切换。实心圆角蒙版使用固定小尺寸 `ICompositionVisualSurface`，源笔刷显式设置 `Stretch = Fill`，经 `ICompositionNineGridBrush` 拉伸。仅在物理圆角半径变化时刷新纹理，不可用时回退全尺寸或内缩阴影。
  - 两层投影模糊后，伴随窗通过 `SetWindowRgn` 从外框中扣除玻璃圆角区域，防止自身投影进入实时背景。普通窗口按目标窗口尺寸扣除，浮窗按实际内容位置与尺寸扣除，均使用物理像素。仅平移时复用裁切区域。裁切失败时隐藏伴随窗，主窗口的玻璃和输入区域保持不变。
  - Windows 在窗口创建时禁用 DWM 默认过渡（`DWMWA_TRANSITIONS_FORCEDISABLED`），预置暗色框架属性（`DWMWA_USE_IMMERSIVE_DARK_MODE`）。显示时复查系统动画开关（`SPI_GETCLIENTAREAANIMATION`）和远程会话状态，禁用动效时直接设置终态。
  - **首帧与交互**。每次打开都有独立编号。`ready` 表示消息通道可用，原生发送携带编号的 `visible` 请求准备内容。页面排好首批记录、空状态或浮层后，在下一次绘制机会发送 `frameReady`，隐藏的 WebView 暂停绘制时用 `32ms` 定时器兜底。该消息只表示布局就绪。Windows 在收到当前编号的就绪消息后才显示窗口并启用输入，普通窗口等待上限 `200ms`。`FitsContent` 浮窗最多等待 `1s`，没有有效几何就取消。收起会使未完成的打开请求、计时器和动画回调失效。
  - **显隐动效**。同一 `ICompositor` 驱动主窗和伴随阴影窗的透明度。缩放和位移仅作用于玻璃容器 `panel` 和 `shadowRoot`，WebView2 的文字、按钮和命中区域保持原位。主窗和次级窗入场 `150ms`（`Scale 0.968 → 1`、`Offset.Y +8×DPI → 0`、`Opacity 0 → 1`），普通退场 `95ms`。`followCursor` 以光标为锚点，阴影补偿非对称外扩量，退场和反向打断沿用同一锚点。`FitsContent` 浮窗锚定左上角，入场 `115ms`、退场 `85ms`。同一窗口复用关键帧，DPI 改变后重建。
  - **退场**。立即停止接收操作，临时添加 `WS_EX_LAYERED`、`WS_EX_TRANSPARENT` 和 `WS_EX_NOACTIVATE` 以便下层窗口接收点击。设置失败时立即隐藏。粘贴路径冻结尚未完成的缩放和位移，执行 `60ms` 纯淡出，焦点恢复和粘贴无需等待动画。每个成功创建的 `CompositionScopedBatch` 都显式结束，由 `Completed` 或超时回调完成隐藏。次级 WebView2 在退场结束后暂停渲染，主面板保持常驻。
  - 用 `VITROPASTE_MOTION_TRACE=1` 启动 Windows 应用可在日志中查看 `window timing`。按窗口和打开编号关联 `requested`、`frame_ready` 或 `frame_timeout`、`interactive`、`write_requested`、`published`、`hide_requested`、`paste_sent` 和 `hidden`。`elapsed_us` 是从发起打开起算的微秒数，`paste_sent` 只表示已发送按键。实际呈现帧间隔需结合 DWM 跟踪确认。默认关闭，计时事件不含剪贴板内容、记录 ID 或目标应用信息。
  - **拖动和缩放**。自定义拖动只保留最新坐标，优先在后台等待 `DCompositionWaitForCompositorClock`，不可用时按当前显示器刷新率（`EnumDisplaySettingsW`）等待本帧剩余时间。跨屏时重新取样，松开鼠标立即提交最终坐标。主窗和阴影按帧批量移动，提交失败时按主窗实际位置校准阴影。原生 `HTCAPTION` 和缩放经 `WM_WINDOWPOSCHANGING` 提前同步阴影。尺寸和 DPI 未变时复用已有布局，拖动和缩放期间暂停实验性边缘折射。

### 3.2 CSS 平台 Token 与对比度分层
- **面板底雾（`--panel`）**：
  - **macOS 标准与通透**仅在原生层通过 `glassStyle` 确认实际样式后启用，对应 `data-glass-style="regular"` 或 `"clear"`。浅色只保留 8% 黑色底层给选中行与搜索框留出亮度差，深色外壳完全透明。白底回归测试中，所有样式的未选中区域 RGB 均值应在 225–240 之间，选中后至少提高 6。
  - **macOS 磨砂、HUD 及尚未确认样式时**，浅色使用左上 `12%` 白色径向高光与中性银灰渐变（`rgb(188 196 206 / 32%)` → `rgb(176 184 196 / 30%)`）。深色叠加 `7%` 微亮径向与 `32% → 40%` 暗雾。
  - **Windows（`:root[data-platform="windows"]`）**：原生层确认已绑定实时笔刷后，浅色面板使用左上 `14%` 高光与 `8%` 白 → `10%` 冷雾，避免白底网页过曝同时保留窗后色彩透出。实色回退层使用 `46%` 高光与 `24% → 16%` 白雾。深色使用 `26% → 34%` 暗雾，实时玻璃的高光为 `4%`，实色回退为 `10%`。
- **选中行玻璃层（`--row-selected`）**：
  - 浅色 macOS 标准与通透为 `44% → 32%`（悬停 `10%`），磨砂为 `54% → 32%`（悬停 `12%`）。Windows 实时玻璃使用 `50% → 28%`（普通悬停 `18%`），冷银实色底上的选中行使用 `92% → 78%`。
  - 深色 macOS 标准与通透为 `12% → 7%`（悬停 `4%`），磨砂为 `15.5% → 9.5%`（悬停 `5.5%`）。Windows 实时玻璃为 `8% → 5%`，普通悬停为 `2.5%`，实色回退为 `17% → 10%`。
- **文本与信息层级阶梯**：
  - 浅色（macOS）：`--ink` `88%` > `--source-ink` `72%` > `--timestamp` `62%` > `--muted` `50%` > `--muted-soft` `38%`（均为黑色不透明度）；Windows 端为补偿透明合成下的灰度抗锯齿分别上调至 `90% / 78% / 66% / 58% / 50%`，并将正文与次级文本字重统一为 `400`、标题强调为 `600`，避免 `Segoe UI Variable` 可变字重与微软雅黑粗细割裂。
  - 深色（macOS）：`--ink` `92%` > `--source-ink` `80%` > `--timestamp` `68%` > `--muted` `54%` > `--muted-soft` `38%`（均为白色不透明度）；Windows 端分别微调至 `93% / 82% / 70% / 58% / 46%`。
  - 类型文字使用独立的 `--type-ink`，搜索占位符和统计信息使用 `--hint-ink`。macOS 标准和磨砂浅色分别为 56% 和 54%，深色为 62% 和 60%。Windows 浅色分别为 62% 和 60%，深色为 66% 和 64%。分隔点保留弱对比。
  - 通透玻璃适当提高小字对比。来源、时间、类型、提示和次级文字在浅色时分别为 82%、74%、68%、66%、64% 黑色，深色时分别为 88%、80%、74%、72%、70% 白色。
- **次级浮层与独立窗口底面**：
  - `--island` 用于浮层、菜单、弹窗与折叠组（浅色 `90% → 84%` 亮磨砂，深色 `74% → 64%` 暗磨砂）；
  - `--chrome-top` / `--chrome-bottom` 仅用于独立次级窗口（`.dialog-page`）的 `header` / `footer`（分别配合 `blur(22px)` / `blur(20px)`），主面板 `.toolbar` 保持完全透明底面。
- **镜面边缘** 在 macOS 标准和通透模式由系统绘制，保留透明的 1px 边框占位，关闭 CSS 壳体高光。选中行的顶部内高光为浅色 44%、深色 16%。磨砂、HUD 和 Windows 由窗口外框的 `1px` `--outer-edge` 与 `main::after`（`z-index: 4`）的 `1px` 镂空渐变 `--shell-rim` 勾勒。卡片和选中行通过 `::before` 镂空 `--rim` 勾勒。macOS 磨砂及 HUD 的浅色选中行使用 72% 顶部内高光、20% 强调色细边和 10% 冷灰投影。Windows 实时浅色顶部内高光为 76%，镜面边缘从 88% 过渡到中段 30% 并补强 12% 冷灰底边，外框与壳体镜面边分别使用 16% 与 11% 冷灰反差以在纯白背景上保持轮廓，实色回退保留 96% 的顶部高光。

### 3.3 语义色
- 主强调色 `--accent`：浅色 `#007AFF` / 深色 `#0A84FF`（焦点环、选中态微光、置顶态、菜单高亮、分组激活、暂停态）。
- 收藏色 `--star`：浅色 `#E59A00` / 深色 `#FFB82E`。
- 危险操作色 `--danger`：浅色 `#E53935` / 深色 `#FF5B52`，辅以 `--danger-bg`（浅色 `11%` / 深色 `16%` 红色柔底，仅在删除按钮或快捷键清除按钮悬停/聚焦及右键删除项激活时显现）。

---

## 4. 顶栏、次级窗口头尾与图标契约

### 4.1 主面板顶栏（`.toolbar`）
- **搜索框优先**：顶栏以 `.search-field`（高 `34px`，内置 `.search-icon` 与按需显示的极简 `.search-clear` 清除按钮，隐藏浏览器原生 `::-webkit-search-cancel-button` 保持双端一致）为绝对视觉主角；常态为极轻内凹透明底（`--search-bg`），聚焦时浮起为清透亮面（`--search-focus`）并叠加柔和 `--search-ring`。浅色聚焦时 macOS 标准和通透白底 44%，磨砂与 HUD 白底 56%，Windows 实时玻璃 72%，实色 88%。搜索图标和两侧留白均可点击聚焦，不触发拖动。顶栏底部分割线通过 `.toolbar::after` 绘制左右内缩 `14px` 的 `1px` `--divider`。
- **拖拽入口**：左侧仅放置 `28×28` 极简层叠矢量标 `.brand-mark`（非 `<button>`），不在主面板顶栏放厚重文字 Logo；`.brand-mark` 及 `.toolbar` 任意非交互空白区域左键按下均触发 `dragPanel` 拖动窗口。
- **筛选区与控制区**：
  - 筛选区包含「只看收藏」切换按钮（`.favorite-toggle`，激活时 `--star` 实心填充）与「自定义分组」选择器（`.filter-icon`，透明 `<select>` 覆盖在文件夹图标上；选中具体分组时显示 `--accent` 高亮、`--control-active` 底色及底部 `3.5px` 指示圆点）。
  - 仅在分类生效时显示可独立清除的类别胶囊。收藏临时覆盖类别，退出后恢复之前的类别。分组可独立叠加，隐藏或已删除的默认分组回退至全部。分组与筛选更改立即刷新一次，搜索输入才使用防抖，组合输入期间不执行查询。
  - 选中自定义分组后，紧随其后显示可清除短名称胶囊 `.group-clear`（`{分组名} ×`，`max-width: min(19vw, 115px)` 单行省略，点击清除分组并重聚焦搜索框）。
  - 筛选区与控制区（暂停/恢复采集、偏好设置）之间以 `1px × 14px` `.toolbar-divider` 分隔。
  - 搜索、分组、收藏或分类筛选无结果时，空状态按当前条件显示专属文案并提供「清除筛选」按钮；完全无历史记录时仅展示引导文案，不显示清除按钮。

### 4.2 独立次级窗口（`.dialog-page`）
- 偏好设置、首次设置、软件更新窗口沿用 `@brand`（纯 CSS 层叠标 `.brand::before` + `VitroPaste` + `.window-title`）与三段式 `header / section / footer` 布局，`section` 不加滚动边缘渐隐。
- 偏好设置在标题栏与滚动区之间固定显示「应用设置」和「构建信息」页签，外圆角 `12px`、内边距 `3px`、按钮圆角 `9px`。默认显示应用设置，支持点击、左右方向键和 Home / End 切换。两个面板独立滚动，切换时保留表单内容和折叠状态，底部操作始终可用。构建信息只读，完整 Git 提交编号可选取，构建时间带本地时区偏移。
- 在偏好设置点击「检查更新」时打开软件更新窗口并立即查询。检查进度、结果和纯文本发布说明显示在当前版本下方，保留换行。检查和下载期间禁用重复操作。手动检查完成时不重新激活窗口。新安装默认每天自动检查一次正式版，只在发现未跳过的可用更新时弹窗。
- 偏好设置底部的「收集日志」在两个页签都可用。点击后在后台将最近 14 天内仍保留的运行日志压缩为 ZIP，保存到桌面。收集期间与备份、导入和迁移共用忙碌状态，完成后通过底部提示条显示文件名或失败原因。
- **平台标题栏适配**：macOS 下 `.dialog-page header` 固定 `padding-left: 82px` 避让系统红黄绿窗口按钮，并隐藏内置 `[data-action=close]`；Windows 下显示内置 `×` 关闭按钮。两端的 `.dialog-page header` 空白区均支持 `dragPanel` 拖拽。

### 4.3 图标一致性契约
禁止混用风格冲突的粗线框或 emoji 图标。全站矢量图标按尺寸与语义遵循如下光学规范：

| 类别 | `viewBox` | 尺寸 | 笔触 / 填充约定 |
| --- | --- | --- | --- |
| 顶栏功能标（`.brand-mark`、`.tool-icon`） | `0 0 24 24` | `16px` / `15.5px` | 圆角端点 `1.5px` 线框；暂停双竖线补偿为 `1.85px`；暂停后播放三角 `.resume-mark` 与激活收藏星标为实心填充 |
| 搜索放大镜（`.search-icon`） | `0 0 24 24` | `15px` | 线框补偿 `1.65px` |
| 行内操作按钮（`.record-actions svg`） | `0 0 24 24` | `14px` | 线框 `1.5px`；更多按钮 `.dots-icon` 为三圆点实心；已收藏/已置顶按钮实心填充 |
| 语义卡片矢量标（`.semantic-icon`） | `0 0 24 24` | `22px`（宽容器 `28px`） | 线框 `1.5px`（链接 / 邮箱 / 路径）；链接有缓存站点图标时替换为 `<img>` |
| 小号状态与清除标（`.meta-lock` / `.search-clear` / `.shortcut-clear`） | `0 0 24 24` | `11.5px` / `13px` | 线框补偿 `1.7px` |
| 非激活静态标识（`.status-dot`） | `0 0 24 24` | `12px` | 实心填充，置顶针脚单独保留描边 |
| 文件胶囊兜底图标（`.file-chip svg`） | `0 0 20 20` | `14px` | 实心填充（`fill: var(--muted)`），优先展示系统提取的 `/file-icon` 位图 |

---

## 5. 列表项布局、内容形态与交互契约

### 5.1 内容优先与空间平衡
- 每条 `.record` 声明 `container-type: inline-size`，采用 **`justify-content: center`** 垂直居中排布，`.record-body` 在上、`.meta` 在下，避免单行短文本下方出现大面积空白。
- 正文字号 `13.5px`、行高 `1.44`、字重 `430`、字距 `-0.01em`、最大可读宽度 `82ch`（`white-space: pre-wrap; overflow-wrap: anywhere`）；代码、结构化文本、路径副标与色值使用系统等宽字体 `12.5px`。
- 页脚 `.meta` 固定 `22px` 高、字号 `11.5px`：来源图标（`14×14`）、来源名 `.meta-source` 字重 `500`（`--source-ink`）、类型标签 `.meta-kind` 字重 `400`（`--type-ink`）、时间戳 `.meta-time` 使用独立 `--timestamp` 提高对比度，数字统一开启 `font-variant-numeric: tabular-nums`。

### 5.2 内容形态与容器响应式契约（`@container (min-width: 560px)`）
主列表根据记录类型与语义派生 6 种卡片主体，窄容器（`< 560px`）纵向紧凑排布，宽容器（`≥ 560px`）切为水平主副分栏并解锁 `.wide-detail` 与 `.detail-meta`：

1. **普通文本与结构化文本**：多行截断展示（`-webkit-line-clamp: var(--lines, 3)`）。对 10/13 位 Unix 时间戳（旁显本地格式化时间）、JSON 对象（旁显键数）与数组、JWT（旁显 `JWT`）、标准 5 字段 Cron（旁显简明调度释义）及常见代码/命令前缀自动启用 `.monospace`；旁显语境 `.record-context` 仅在宽容器右侧展示（`max-width: 28%`）。
2. **图片记录（`.image-row`）**：左侧缩略图（`/image/{id}?thumbnail=1`），右侧 `.image-info` 展示规格标题（如 `1920 × 1080 · PNG · 248 KiB`）、宽容器下展示方向副标（横向/纵向/正方形）及备注胶囊。空间不足时优先保留规格和备注，80px 行高采用横排，低于 86px 或有备注且低于 126px 时隐藏方向，未遮盖的图片可在预览中阅读完整备注。
3. **颜色记录（`.color-row`）**：棋盘格透明底纹 `.color-swatch`（窄 `32×26px` / 宽 `44×32px`）通过 CSSOM `--swatch` 填充校验后色值，旁显原色值 `<code>`；宽容器右侧通过浏览器 Canvas 实时换算显示等价格式 `.color-equivalents`（Hex / RGB / HSL 互转，多色渐变不生成单值等价）。
4. **文件记录**。普通文件按 `Display.FileMaxCount`（默认 3）展示 `.file-chip` 胶囊，超出部分以 `+N` 折叠。宽容器右侧 `.record-context` 显示总项数与公共目录（家目录缩写为 `~`）。
   - 单个图片文件沿用 `.image-row` 的缩略图、行高和备注布局，标题为文件名，宽容器副标题为所在目录。多文件保留原顺序和胶囊布局，图片胶囊内用 `20×20px`、圆角 `5px` 的缩略图替换文件图标。
   - 文件图片从同源 `/file-image/{id}/{index}` 按记录和文件序号读取，列表使用 `?thumbnail=1`。原文件不可用、超过图片大小设置或无法解码时，回退到普通文件胶囊与路径预览。
5. **语义结构化记录（`.semantic-row`：链接 / 邮箱 / 本地路径）**。宽布局的元信息栏随标题缩进 39px。
   - **链接（`url`）**：默认展示缓存网页标题与站点图标（`/link-icon/{id}`），未命中缓存或关闭联网加载时回退为精简域名/路径标题与矢量链接标；副标题展示自动剔除 `utm_*`、`fbclid`、`gclid` 追踪参数后的网址。
   - **邮箱（`email`）**：矢量信封标 + 邮箱地址。
   - **本地路径（`path`）**：矢量文件夹标 + 文件名主标 + 精简等宽目录副标，宽容器右侧 `.record-context` 补充大写扩展名。
6. **备注胶囊与敏感遮盖**：
   - 备注（`.note-pill`）在窄容器下置于正文下方，文本记录自动压缩行数 `max(1, var(--lines) - 1)`，语义记录自动隐藏副标题；宽容器下移至右侧（`max-width: 28%`）并恢复完整行数与语义副标题。
   - 开启「遮盖敏感内容」（`redactSecrets`）时，敏感记录在列表、卡片派生、图片路由与链接缓存中全面遮盖，搜索仅允许备注命中，遮盖期间禁止编辑备注且不生成来源图标 URL（仅显示「敏感内容已遮盖」，不派生任何标题、色块、文件胶囊、备注或锁图标）；关闭 `redactSecrets` 时正常显示内容，并在 `.meta-main` 中常驻展示 `.meta-lock` 锁图标提醒。

### 5.3 元信息降噪规则
- 列表、预览和类别筛选统一使用「文本」「图片」「链接」「文件」。整段纯文本为单个网址时归入链接。Markdown、富文本、邮箱、颜色和纯文本路径归入文本。原生文件列表归入文件，图片文件也保留「文件」标签、复制路径、粘贴和拖出行为。直接复制的图像内容归入图片。
- 列表时间戳按本地时间分层格式化：当日显示 `HH:MM`，当年非当日显示 `MM-DD HH:MM`，跨年显示 `YYYY-MM-DD HH:MM`；列表中 `Card.Meta` 保留完整 `类型 · 来源 · MM-DD HH:MM` 供兼容使用，预览浮层仅在非图片记录顶部显示类型标签。
- 扩展信息 `.detail-meta`（行数、字数、复用次数 `×N`、未按该分组筛选时的所属分组名）在宽容器（`≥ 560px`）以极轻圆角胶囊紧随元信息展示（`max-width: 44%`）。

### 5.4 分割线、选中态、按需操作区与键鼠交互
- **分割线**：常态 `.record::after` 绘制左右内缩 `12px` 的 `1px` `--row-divider`；末尾项、悬停/选中项以及紧邻悬停/选中项上方的一项自动隐藏分割线，保证高光玻璃层边界干净。
- **选中态与指针边光**。独立 `.record-fill` 通过透明度过渡，进入 120ms，退出 90ms。镜面边缘 130ms，阴影 150ms。指针光仅沿选中行上缘显示，随横向指针移动，纵向位置从上至下对应 72 至 100px 的径向范围和 100% 至 30% 的峰值比例。离开时用 100ms 淡出。按键拖动、确认框、隐藏、切换选择和减少动态效果时停止跟随。
- **悬停与键盘选中**：
  - 鼠标移到记录上即选中并更新粘贴目标，且不抢走搜索框输入焦点（若原焦点在另一条记录上则移回 `#scroll`）；重新呼出时用第一次指针事件重建坐标基线，键盘 `↑` / `↓` 导航后以最近的指针位置为基线，移动 ≥ 4px 才恢复悬停选中。
  - `↑` / `↓` 切换选中并支持跨虚拟滚动页加载（切换后聚焦目标行；若搜索框持有焦点则向 `#selection-status` 播报新记录摘要）。
  - 冷启动合并列表初始化和呼出时的同一查询。重开时仅在查询、分页和日期一致，且历史、设置和分组均未失效时复用现有列表。失效时先隐藏旧内容，收到当前查询的结果后再显示。同页刷新时复用模板内容未变的记录，文件缩略图和站点图标等可变资源仍随刷新更新。
  - 回到顶部时选中结果首条，记忆模式保留位置和选择。离屏操作第一次按键只重新定位，按键重复不触发操作。目标已不存在时定位到相邻项且不沿用旧操作。首次加载和再次呼出都应用默认类别、收藏范围、分组及焦点偏好。未要求聚焦搜索时，键盘焦点交给滚动区。查询条件变化后禁用旧结果的行操作。搜索排队的回车遇到后台刷新时，复查查询和选中 ID，目标变化时提示用户重新确认。隐藏、请求失败或条件变化时取消。
  - `Enter` 和双击预览需要指向同一条有效记录。
  - `Space` 切换预览（受 `preview.spaceEnabled` 控制，输入态与按钮聚焦态不拦截）；`Delete` / `Backspace` 与行内、菜单共同遵循删除权限和确认偏好；`Esc` 优先关闭预览浮层，否则隐藏面板；`⌘F` / `Ctrl+F` 或非编辑态 `/` 聚焦搜索框。
  - 键盘焦点环向内错开镜面边（`.record:focus-visible` `outline-offset: -3px`，`.record-actions button:focus-visible` `outline-offset: -2px`），非选中行的 `.record-actions` 设置 `inert`，不进入 Tab 顺序和辅助功能树。窄窗按实际可用宽度从右往左折叠可选操作，给元信息、收藏、适用的 AI 按钮和更多菜单留位。折叠的动作可从更多菜单访问。
- **操作按钮按需显现**：`.record-actions` 常态 `opacity: 0; pointer-events: none; transform: translateX(3px)`，仅在 `.record.selected` 或 `:focus-within` 时淡入归位（进入 120ms，退出 90ms），且不触发行内布局抖动。按钮由前置「收藏」（兼容旧 `star`，不开放排序）+ 可配置动作集（按 `itemActions` 与 `itemActionOrder` 过滤排序并按类型动态裁剪）+ 后置「更多菜单」组成。
- **静态状态标识**：非激活行右侧通过 `.status-marks` 展示极简已置顶/已收藏实心小图标，激活时与 `.record-actions` 交叉淡入淡出。
- **点击、右键与原生拖放**：单击/双击行为遵循 `autoPaste`，中键遵循 `middleClick`，右键打开原生 `ContextMenu`（可展开 `ContextSubmenu` 改分组及内联编辑备注）。两级菜单均绑定本次打开编号和记录 ID，复用时先禁用旧按钮，片段与目标匹配后再允许操作，原生层执行前再次核对。拖动 `.record` 拦截 HTML5 拖拽并触发原生系统拖放（向外部应用传递文本、文件列表或图片文件）。

---

## 6. 滚动、浮层、窗口交互与约束边界

### 6.1 边缘渐隐与滚动条
- `#scroll` 通过滚动事件与 `ResizeObserver` 动态维护 `data-above` / `data-below`，仅在对应方向仍有未展示内容时分别启用顶部最多 `18px` / 底部最多 `24px` 边缘渐隐。选中行靠近边缘时按剩余距离扣除 6px 安全留白后收缩渐隐，键盘滚动同时留出 6px 空间。
- `#scroll`、`#preview` 与 `.dialog-page section` 使用双端一致的 `8px` 透明轨道 + `4px` 视觉宽度的圆角悬浮滑块（常态透明、容器悬停显现）。

### 6.2 预览浮层与联网链接元数据
- **主面板内联居中预览（`#preview`）**：居中悬浮于主面板内（`width: min(540px, calc(100% - 32px))`，`max-height: calc(100% - 48px)`，`border-radius: 14px`，`backdrop-filter: blur(30px) saturate(160%)`）；不放置通用底部复制/关闭按钮，双击非控件区域直接粘贴当前预览记录。
- **主动预览**。空格和菜单只为图片、文件和被遮盖的记录提供预览入口。移过列表不会切换主动预览。方向键在可见的图片和文件间切换预览，切到文本、链接或被遮盖的记录时直接收起。点击浮层外的列表、滚出可见区域、关闭窗口或按 Esc 会收起预览并终止旧请求。点击记录仍遵循原有复制、粘贴偏好。
- **图片预览**。图片记录和带有图片缩略图的文件记录支持鼠标悬停延迟预览（受 `preview.imageHoverEnabled` 与 `300 / 500 / 1000 ms` 延迟配置控制，悬停操作按钮区不触发；指针移出记录后延迟 `240ms` 收起，移入 `#preview` 保持、移出即关；滚动或面板隐藏时立即关闭）。图片预览自动按图像尺寸收缩容器（`padding: 6px`、隐藏类型 `<small>`，`.preview-image` 上限 `min(640px, calc(100vw - 48px)) × calc(100vh - 60px)`）。单张图片文件只展示图片和备注，多文件预览按原顺序保留各项路径并就地显示可预览的图片。文件图片由系统后台解码，缩略图最长边 300px，预览最长边 1280px，不在历史库另存原图。
- **文本和链接**直接在列表展示，不弹出格式化、原文或 Markdown 预览，不显示原文预览设置。保留旧配置字段 `showOriginalPreview` 以兼容历史设置和备份。
- **敏感记录**被遮盖时仍可主动打开预览，按住「显示原文（`#reveal`）」的左键或 `Space`/`Enter` 时仅对当前选中项发起 `?reveal=1&id=...` 瞬时显示，松开、失焦、切项或隐藏窗口立即还原并中止请求。列表刷新后若同一记录变为遮盖状态，立即清除原有预览、描述草稿和辅助播报的原文。
- **链接元数据边界**：公开非敏感链接默认在卡片中后台抓取并缓存网页标题与站点图标（内容哈希 PNG，经 `/link-icon/{id}` 同源输出），用户可在「历史与预览」关闭联网加载；关闭后立即取消抓取队列且相关路由返回 `404`。临时刷新失败时保留最近成功的标题和图标，并延迟重试。

### 6.2.1 AI 图片理解

- 偏好设置使用独立的「AI 图片理解」折叠组。首次配置默认选中 Responses，预填 `https://api.deepseek.com` 和 `deepseek-flash`，保留用户已保存的配置。显式保存启用状态、接口、地址、密钥、模型、图文粘贴方式和提示词。密钥仅在本机 `vision.json` 保存，读取设置时只展示已配置状态。测试连接使用内置样图。等待状态仅由同一请求的结果结束。配置变化后忽略旧响应。未配置和敏感记录不显示生成入口。
- 仅在已启用且配置可用时，为新收录的非敏感图片及本地图片文件后台生成 AI 专用缩略图。按内容共享，旧哈希失去最后一个引用时回收，定期清理时按生成时间淘汰超出 256 MiB 的缓存。保留全图比例，长边最多 2048px，重新编码为 PNG 或 JPEG，包含 Base64 的最终请求体最多 3,000,000 字节。列表与预览仍使用原有路由。用户明确点击才发起单图请求，不上传路径、原始文件或历史上下文。
- 星光按钮位于收藏之后，遵循行操作区的显示、键盘焦点与描边规范。多文件行的星光按钮打开预览，图片胶囊内的按钮按原始文件序号单独操作。理解过程中可取消。已有描述时，单图行在原副标题位置显示带 AI 标记的截断摘要，不增加行高。紧凑行在空间有限时优先保留 AI 摘要和备注。
- 图片预览可展开完整纯文本描述，并提供重新理解、取消、编辑、复制描述、仅粘贴原内容和移除描述。操作区仅在已配置或有描述时显示，与备注分开。编辑时预览保持打开，后台刷新不覆盖草稿。按 UTF-8 检查 64 KiB 上限，保存失败时显示原因并保留输入。文件离线时仍可操作已有描述，并显示原文件不可用的提示。描述跟随历史记录，支持关键词查找和备份导入，原始指纹不变。
- 启用时，已有描述的记录默认分步粘贴原始图片或原文件列表和描述，按文件序号排列。首步成功后用独立定时器在约 220 ms 后尝试第二步，写入前复核目标、剪贴板序列与历史库。第二步失败提示在面板下次呼出时可见。两次写入均防重，只记一次复用，不自动发送。可选 HTML 图文同时提供原始表示和纯文本。混合文件、不可内嵌格式或总原图超过 32 MiB 时回退到分步粘贴。显式纯文本、路径、仅原内容与拖放操作不附加说明。

### 6.2.2 图片标注

- 主面板内非敏感的「图片」预览将「标注图片」与「AI 图片理解」按此顺序放在图片下方同一行，等高、右对齐，按钮间距 `6px`。已有描述时管理按钮也放在这一行，空间不足时横向滚动。编辑 AI 描述时隐藏整行，显示保存与取消。文件预览不提供标注。
- 进入标注会固定当前预览，暂停悬停切换和列表导航。同一记录的后台刷新保留标注，关闭面板或记录消失、被遮盖时清除草稿。切换历史库后拒绝旧草稿写回。
- 标注对话框 `#markup` 四周留 `8px`，圆角 `14px`，使用 `--island` 和原有明暗色层级。工具栏和画布距边缘 `6px`，内圆角 `8px`。工具采用 `24×24` 视口、`16px` 大小、`1.5px` 圆角描边，马赛克用实心棋盘格。工具组与七色、三档线宽或字号控件在窄窗换行。底栏左侧依次提供撤销、重做、删除和「还原原图」，右侧为取消、复制和粘贴。
- 「还原原图」在画布没有标注时禁用，窄窗只显示图标并保留提示。点击后清除全部标注和马赛克，保留画布和原图，不写入剪贴板。还原只占一步撤销记录，支持重做。无标注时复制或粘贴直接写回经校验的原始 PNG，不重新编码、不附加 AI 描述。
- 画布等比适配窗口，标注使用原图像素坐标。支持矩形、椭圆、箭头、画笔、文字和马赛克，选择工具可移动和缩放标注，方向键逐像素微调。双击文字重新编辑，输入态保留输入法按键，回车完成输入、Shift+回车换行。画布按回车粘贴，Esc 退出标注。保留最近 50 步撤销，草稿不落盘。
- Fabric.js 7.4.0 在首次标注时从同源资源按需加载。原图与马赛克预览不进入透明标注 PNG。Go 在后台核对原图指纹、记录及库版本，先对原图应用马赛克，再按原尺寸叠加标注。单边最多 16384 像素，面积最多 33554432 像素，透明 PNG 上限 8 MiB。只写回合成图，按成品指纹防重，对原记录记一次复用，不附加 AI 描述。合成或写回失败时保留仍有效的编辑现场。

### 6.3 次级浮层与提示一致性
- `#preview`、`dialog` 确认框、`#notice` 底部提示条、`.menu` 右键菜单与设置页折叠组 `details` 统一使用 `--island` 磨砂玻璃语义（其中 `dialog`/`#notice`/`.menu`/`details` 共用 `blur(24px) saturate(150%)` 与 `--card-shadow`）；`#preview`（125ms 位移淡入，不对带 `backdrop-filter` 的容器做缩放）、`#notice`（140ms）与 `dialog[open]`（150ms）使用纯合成层入场过渡，并在 `prefers-reduced-motion: reduce` 下关闭。
- 右键菜单悬停与键盘聚焦态采用系统强调色白字（普通项 `--accent`，删除项 `--danger`）。
- `#notice` 居中悬浮于底部 `10px`，默认 `5s` 自动消失；macOS 粘贴权限被拒时附加「打开授权设置」快捷按钮。
- 收录外部复制、从历史复制或将插件图片写入剪贴板时，每次成功复制播放一声短促的快门音。启动时读取已有内容和监听到应用自己的写回时保持安静。「偏好设置 → 外观与启动 → 复制提示音」控制所有复制音效，新安装默认开启。

### 6.4 快捷键录制器（`.shortcut-recorder`）
- 偏好设置与首次引导页中的全局快捷键均采用按键录制交互（不再手填文本）；macOS 以紧凑符号键帽（`⌃ ⌥ ⇧ ⌘`）呈现，Windows 以文字键帽（`Ctrl + Alt + Shift + Win`）呈现，引导页底部摘要同步按当前平台键帽语义渲染。
- 录制态高亮 `--accent` 焦点环并通知原生壳（`shortcutRecord`）临时挂起全局热键，防止已注册快捷键截断录制；按住修饰键时实时展示当前修饰键帽 + `…`。
- 按键捕获使用 `KeyboardEvent.code`（规避 macOS Option 死键与输入法干扰），仅允许 `A–Z`、`0–9`、`Space`、`F1–F12`（除 `F1–F12` 外必须带至少一个修饰键）；支持 `Esc` 取消、`Backspace`/`Delete` 或清除按钮清空、同页快捷键去重校验，并在窗口失焦、隐藏或切换语言时自动退出录制并恢复热键绑定。

原生注册和配置持久化均成功后才确认新键帽。任一步失败均尝试恢复旧绑定，并在控件旁持续显示错误。内置和插件快捷键使用同一冲突校验，Windows 的 Win+V 也随录制挂起、恢复。

「插件」沿用偏好设置的折叠组与快捷键录制器。目录选择使用系统文件夹面板；仅为启用且适配当前平台的命令展示执行按钮和快捷键录制器。重新扫描后局部刷新插件列表，保留当前设置页和折叠组的打开状态。

### 6.5 窗口定位、非激活焦点与生命周期
- **定位策略**：支持屏幕中央（`center`）、记住位置与尺寸（`remember`）、跟随鼠标（`followCursor`），均按光标所在显示器的可用工作区裁剪边界。
- **焦点与外部点击收起**：
  - 两端打开或再次唤起偏好设置、首次引导、软件更新等可聚焦窗口时，先收起置顶的剪贴板面板及其子浮窗，再激活目标窗口。
  - macOS：`clipboard` 与 `context-menu` 使用非激活 `VitroPasteKeyPanel`（`makeKeyWindow` 支持悬停跟踪与搜索键入而不抢占前台应用激活态）；面板可见期间注册本地 + 全局 `NSEvent` monitor，点击剪贴板家族窗体之外即收起面板及子浮窗。
  - Windows：`clipboard` 为 `WS_EX_NOACTIVATE` 非激活浮窗，常态通过 `WH_KEYBOARD_LL` 转发导航键、通过 `WH_MOUSE_LL` 监测外部点击收起，并通过 `EVENT_SYSTEM_FOREGROUND` 持续追踪最近外部应用窗口（过滤任务栏与系统壳窗口）以保证托盘呼出及右键菜单粘贴准确命中目标应用；次级窗口标题栏（避开右侧关闭按钮）与主面板左侧拖拽标/上缘留白直走原生 `HTCAPTION` 拖动，工具栏其余空白区由非模态鼠标捕获接管；点击或聚焦输入控件时通过 `editBegin` / `editEnd` 切换编辑态。
- 非激活的 Windows 主面板支持 `Ctrl+F` 和无修饰的 `/` 进入编辑态。两端在开始写回前锁定有效的外部目标。Windows 在后台准备图片、富文本和系统内存，发布前复核任务、库版本、记录、目标和剪贴板序号。等待 Alt 释放或焦点切换时以及发送 Ctrl+V 前复核写回序号。发生变化或超时则取消粘贴。原生粘贴失败时重新显示面板并明确内容是否已经复制。中键按下、释放和按键状态一并转发。
- **轻量模式**：开启 `lightweightMode` 时，除主面板外的窗口隐藏满 `idleDestroySeconds`（最小 `5s`，默认 `60s`）后自动释放（macOS 销毁窗体，Windows 释放 WebView2 控制器）。后台备份、导入、迁移或收集日志期间保留发起窗口，完成后恢复空闲回收。自定义目录不可用时，面板和偏好页显示临时位置及恢复指引。

### 6.6 安全与无障碍边界
- 严守既有 CSP（`default-src 'self'; object-src 'none'; base-uri 'none'; frame-src 'none'; form-action 'none'`、`X-Content-Type-Options: nosniff`、`Cache-Control: no-store`、HTMX `allowEval: false`），无内联样式与内联脚本；双端内存资源处理器严格校验同源（`vitropaste://app` / `https://vitropaste.local`）。
- 动态色值必须先经服务端正则与安全字符校验，再通过 CSSOM（`--swatch`）设置；所有图片与图标均经同源路由提供。
- 所有交互控件必须支持键盘导航与 `:focus-visible` 焦点环，状态反馈使用 `aria-live="polite"`；`prefers-reduced-motion: reduce` 下禁用全部 CSS 过渡动画并关闭指针边光追踪。

---

## 7. 变更与同步流程

1. 调整界面视觉、圆角、行高、材质透明度、卡片形态或交互行为时，先核对本契约，避免破坏同心几何、双端对比度与常态降噪原则。
2. 如需修改契约本身，在同一次提交中更新 `docs/design.md` 的对应章节与数值表。
3. 改动 `internal/ui/pages/screens.templ` 后必须执行 `make generate`，提交前执行 `make check` 验证双端四架构构建与测试。

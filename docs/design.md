# VitroPaste 界面设计契约

本文档定义 VitroPaste 跨平台（macOS / Windows）界面的视觉、几何、材质与交互契约。后续涉及页面结构、样式、窗口玻璃或交互反馈的改动均应以此为基准；若有意调整既有设计约定，必须在同一变更中同步更新本文档。

关联代码入口：
- 窗口半径与规格：`internal/shell/shell.go`
- 原生玻璃着色与合成：`internal/shell/darwin/app_darwin.go`、`internal/shell/windows/compositor_windows.go`、`internal/shell/windows/glass_effect_windows.go`
- 页面结构与模板：`internal/ui/pages/screens.templ`、`internal/ui/pages/model.go`、`internal/ui/router.go`
- 样式与交互：`internal/ui/assets/glass.css`、`internal/ui/assets/app.js`

---

## 1. 设计定位与核心原则

VitroPaste 采用 **原生玻璃浮窗极简列表**（macOS Spotlight / Liquid Glass 与 Windows Fluent Acrylic 统一语义）：

1. **内容直接呼吸在玻璃上**：主列表摒弃“灰底板 + 实白厚卡片”的盒中盒结构，常态记录透明落底、仅以极细分割线区分，激活或悬停时再浮起高光玻璃层。
2. **同心圆角与严格对齐**：所有嵌套容器遵循同心圆角与统一边距基准，避免圆角曲率冲突与错位。
3. **内容优先、常态零噪声**：正文永远是第一视觉焦点；元信息降权、操作按钮按需显现，不铺满常驻线框图标。
4. **双端单套实现**：macOS 与 Windows 共用同一套 HTML DOM 与主 CSS，仅通过 `data-platform` 覆盖少量材质对比度 Token，不维护两套平行 UI。

---

## 2. 几何、对齐与同心圆角契约

| 要素 | 约定值 | 说明 |
| --- | --- | --- |
| 主窗口圆角 | `22px`（`shell.PanelRadius`） | 原生窗口裁切与 `main` 保持一致 |
| 预览/浮层圆角 | `14px`（`shell.PreviewRadius`） | 与原生 `SyncPreviewGlass` 几何同步 |
| 主面板水平内边距 | `10px` | `.toolbar` 与 `#scroll` 左右对齐一致 |
| 内层容器圆角 | `12px` | 严格满足 `innerRadius = 22 - 10 = 12`（适用于 `.search-field` 与 `.record`） |
| 工具按钮 / 操作按钮圆角 | `8px` / `7px` | 轻盈圆润，避免与外框形成尖锐反差 |

硬性约束：
- **禁止使用 `corner-shape: squircle`**（WebKit 与 Chromium 支持不一致），禁止内层元素圆角大于外层容器圆角。
- **虚拟滚动行高契约**：`.record` 的总占高（`height + margin-bottom`）必须精确等于 `--row-height`（当前为 `calc(var(--row-height, 104px) - 2px)` 与 `margin: 0 0 2px`），并与 `router.go` 的行高公式及 `app.js` 的虚拟滚动计算同步：
  ```go
  max(80, 46+int(TextMaxLines)*20)
  ```
- 缩略图在行内受内容区高度和缩略图高度设置共同限制。默认三行文字对应 106px。
- **Windows 边缘光学折射安全区**：`compositor_windows.go` 在窗体四周绘制 `15 * scale` 折射带，列表左右留白与行内边距之和需保证文字不压在折射外缘。

---

## 3. 玻璃材质与双端对比度契约

原生层负责实时背景模糊与折射，CSS 层只做干净的中性雾面、镜面高光与语义分层，**禁止在浅色模式下叠加重度灰蓝蒙层压死原生通透感**。

### 3.1 原生层着色
- **macOS**（`app_darwin.go`）：`NSGlassEffectView` 浅色 `tintColor` 使用纯净亮雾 `(0.98, 0.99, 1.0, 0.14)`，深色保持 `nil`；回退环境使用 `NSVisualEffectView`。
- **Windows**（`glass_effect_windows.go`）：`GaussianBlur(26)` + `Saturation(1.42)` + 中性 tint（浅色 `0xfcfaf838`、深色 `0x18151244`）；无桌面采样时自动以 `0xb0` 不透明度兜底。

### 3.2 CSS 平台 Token 分层
- **macOS（默认 `:root` / `:root[data-theme="dark"]`）**：依托系统自适应 vibrancy，`--panel` 保持轻薄清透中性雾层（浅色约 `28%~36%` 纯白雾，深色约 `32%~40%` 暗雾）。
- **Windows（`:root[data-platform="windows"]`）**：因合成器为固定模糊与固定着色、无系统自适应调光，适度提高 `--panel` 中性雾面不透明度（浅色约 `52%~58%`，深色约 `58%~64%`），确保背后为纯黑编辑器或纯白网页时文字对比度稳定。
- **镜面边缘与测试约束**：窗口外框以极轻 `--outer-edge` 与 `main::after` 的 `1px` `--shell-rim` 勾勒。渐变方向可单独调校。

### 3.3 语义色
- 主强调色 `--accent`：浅色 `#007AFF` / 深色 `#0A84FF`（焦点环、选中态微光、置顶态、菜单高亮、分组激活）。
- 收藏色 `--star`：浅色 `#E59A00` / 深色 `#FFB82E`。
- 危险操作色 `--danger`：浅色 `#E53935` / 深色 `#FF5B52`（仅在删除按钮悬停/聚焦或右键菜单删除项激活时显现）。

---

## 4. 顶栏与图标契约

- **搜索框优先**：顶栏以 `.search-field`（高 `34px`，内置放大镜图标）为绝对视觉主角；常态为极轻内凹透明底（`--search-bg`），聚焦时浮起为清透亮面并叠加柔和 `--search-ring`。
- 已选分组以可清除的短名称显示；搜索、分组或收藏无结果时提供清除筛选入口。
- **拖拽入口**：左侧仅放置 `28×28` 极简层叠矢量标 `.brand-mark`（非 `<button>`，保留 `dragPanel` 窗口拖拽能力），不在主面板顶栏放厚重文字 Logo；独立设置/引导/更新窗口仍使用 `@brand`。
- **功能分组**：筛选区（收藏过滤、自定义分组）与控制区（暂停采集、偏好设置）之间以 `1px × 14px` `.toolbar-divider` 分隔。
- **图标一致性**：全部功能 SVG 统一 `viewBox="0 0 24 24"`、圆角端点与 `1.5px` 光学笔触（暂停双竖线 `1.85px` 保持同等视觉重量，更多按钮为三圆点实心），禁止混用过粗线条或 emoji 图标。

---

## 5. 列表项布局、层级与交互契约

### 5.1 内容优先与空间平衡
- 每条 `.record` 采用 **`justify-content: center`** 垂直居中排布，`.record-body` 在上、`.meta` 在下，避免单行短文本下方出现大面积空白。
- 正文字号 `13.5px`、行高 `1.44`、字重 `430`；代码/路径/色值使用系统等宽字体 `12.5px`。
- 页脚 `.meta` 固定 `22px` 高、字号 `11.5px`：来源名 `.meta-source` 字重 `500`（`--source-ink`，对比度高于时间），类型与时间字重 `400`，时间使用独立的 `--timestamp` 提高对比度，数字统一开启 `font-variant-numeric: tabular-nums`。

### 5.2 元信息降噪规则
- 有来源应用名（`Card.Source != ""`）时，普通文本省略冗余的 `文本 ·` 前缀；图片、文件或无来源记录保留类型标签。
- 列表时间戳按本地时间分层格式化：当日显示 `HH:MM`，当年非当日显示 `MM-DD HH:MM`，跨年显示 `YYYY-MM-DD HH:MM`；完整 `Card.Meta` 继续保留供预览浮层与兼容场景使用。
- 扩展信息 `.detail-meta`（行数、字数、格式、复用次数、分组）在宽容器（`@container (min-width: 560px)`）以极轻圆角标签紧随元信息展示。

### 5.3 分割线、选中态与按需操作区
- **分割线**：常态 `.record::after` 绘制左右内缩 `12px` 的 `1px` `--row-divider`；末尾项、悬停/选中项以及紧邻悬停/选中项上方的一项自动隐藏分割线，保证高光玻璃层边界干净。
- **选中态**：`.record.selected` 浮起通透玻璃高光（浅色 `--row-selected` + `0.5px` 系统蓝微光与轻阴影；深色半透明亮玻璃层），浅色中央填充为 39% 至 19%。指针光仅在选中行的上边缘移动，离开后清除，减少动态效果时保持静态边光。鼠标移到记录上即选中并更新粘贴目标，保留搜索框输入焦点；方向键也能改选，跨页后继续聚焦或播报新记录。键盘焦点环向内错开镜面边，只有选中行的操作按钮进入 Tab 顺序。
- **操作按钮按需显现**：`.record-actions` 常态 `opacity: 0; pointer-events: none`，仅在 `.record.selected`、`:hover` 或 `:focus-within` 时平滑淡入，且不触发行内布局抖动。
- **静态状态标识**：非激活行右侧通过 `.status-marks` 展示极简已置顶/已收藏小图标，激活时与 `.record-actions` 交叉淡入淡出；敏感记录锁图标留在 `.meta-main` 中常驻可见。

---

## 6. 滚动、浮层与约束边界

- **边缘渐隐与滚动条**：`#scroll` 仅在对应方向还有未展示内容时使用柔和的边缘渐隐；所有滚动区域使用双端一致的 `8px` 透明轨道 + `4px` 视觉宽度的圆角悬浮滑块（悬停显现）。
- 仅图片记录支持悬停预览。链接记录默认在胶囊中直接展示网页标题、站点图标与网址；用户可在「历史与预览」关闭联网加载。
- **次级浮层一致性**：`#preview` 预览浮层、`.menu` 右键菜单、`dialog` 确认框、`#notice` 提示条与设置页分组 `details` 统一使用 `--island` 磨砂玻璃语义；右键菜单悬停态采用系统强调色（普通项 `--accent`，删除项 `--danger`）。
- **快捷键录制器**：偏好设置与首次引导页中的全局快捷键均采用 `.shortcut-recorder` 按键录制交互（不再手填文本）；macOS 以紧凑符号键帽（`⌃ ⌥ ⇧ ⌘`）呈现，Windows 以文字键帽（`Ctrl + Alt + Shift + Win`）呈现。录制态高亮 `--accent` 焦点环并通知原生壳（`shortcutRecord`）临时挂起全局热键，防止已注册快捷键截断录制；按键捕获使用 `KeyboardEvent.code`（规避 macOS Option 死键与输入法干扰），支持 `Esc` 取消、`Backspace/Delete` 或清除按钮清空。
- **安全与无障碍**：
  - 严守既有 CSP（无内联样式、无内联脚本），动态色值必须经校验后通过 CSSOM（`--swatch`）设置，图片走同源路由。
  - 所有交互控件必须支持键盘导航与 `:focus-visible` 焦点环；`prefers-reduced-motion: reduce` 下禁用全部过渡动画。

---

## 7. 变更与同步流程

1. 调整界面视觉、圆角、行高、材质透明度或新增组件形态时，先核对本契约，避免破坏同心几何、双端对比度与常态降噪原则。
2. 如需修改契约本身，在同一次提交中更新 `docs/design.md` 的对应章节与数值表。
3. 改动 `internal/ui/pages/screens.templ` 后必须执行 `make generate`，提交前执行 `make check` 验证双端四架构构建与测试。

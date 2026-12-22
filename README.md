<img src="build/icon.svg" alt="VitroPaste" width="96" height="96">

# VitroPaste

VitroPaste 1.1.0 是一款本地剪贴板管理器，支持 macOS 和 Windows。呼出无色玻璃面板可以查找、预览、复制和粘贴历史记录。支持纯文本、HTML、RTF、图片和文件列表，以及中文、全拼和首字母检索。

## 安装与使用

- **macOS 13 及以上**。将 DMG 中的 VitroPaste 拖到“应用程序”。通用二进制同时包含 Apple Silicon 和 Intel 架构。从「偏好设置 → 粘贴权限」检查授权。尚未获准时会打开系统设置，在「隐私与安全性」的「设备控制和数据访问」或「辅助功能」列表中启用应用。
- **macOS 26 及以上、支持实时玻璃的 Windows 11**。在「偏好设置 → 外观与启动 → 玻璃样式」切换标准玻璃、通透玻璃或磨砂玻璃。默认使用标准玻璃。通透玻璃保留更多窗后细节，磨砂玻璃沿用原版底色。标准与通透各自记住着色强度，拖动滑块可在偏好窗口预览，松开后应用到所有窗口。较早的 macOS 沿用磨砂效果。Windows 在远程桌面、关闭系统透明效果或显卡无法提供完整效果时会显示当前可用的基础模糊或不透明背景，恢复后沿用已保存的玻璃设置。
- 着色滑块下方的刻度标出当前样式的默认值。拖到刻度附近会吸附，可用方向键逐档微调，或点右侧「默认」恢复该样式的默认值。独立开关可用空格切换。
- **Windows**。运行匹配处理器架构的安装器。应用安装在当前用户目录，附带同架构的 WebView2Loader.dll，需要已安装 Microsoft Edge WebView2 Runtime。[微软运行时说明](https://developer.microsoft.com/microsoft-edge/webview2/)
- 新安装默认每天自动检查一次正式版，升级时保留已保存的更新偏好。点击「偏好设置 → 检查更新」可立即查询 [GitHub Releases](https://github.com/realli07kkk/vitropaste/releases)，查看最新版本和发布说明，也可调整频率、关闭自动检查或启用 Beta、Nightly。跳过某个版本后，手动检查仍可查看它。
- 点击「偏好设置 → 收集日志」，将最近 14 天内仍保留的运行日志打包为 `VitroPaste-Logs-*.zip` 并保存到桌面。应用只在本机打包，不会自动上传，也不会附带剪贴板数据库、图片或配置文件。日志中可能包含本机路径，分享前请先检查。
- 在「偏好设置 → 构建信息」可查看应用版本、构建时间、完整 Git 提交编号、源码状态、Go 版本、构建平台和目标平台。构建时间按本地时区显示。macOS 通用包的目标平台显示当前运行的架构。
- 默认按 **Alt+C**（Mac 上为 Option+C）呼出面板，**Alt+X** 打开偏好。点击面板外会收起剪贴板和关联浮窗。输入关键词筛选记录，方向键选择，回车粘贴。记录菜单提供收藏、置顶、备注、分组和删除。拖动卡片可向外部应用传递文本或文件。
- 文本和链接直接在列表查看。图片和文件可按空格预览，再按空格、Esc 或点击浮层外的列表即可收起。方向键切到文本或链接时会关闭预览。被遮盖的记录仍可主动按空格后按住「显示原文」查看。
- 在面板内点击复制按钮，写入成功后按钮短暂显示对勾。开启「复制后隐藏面板」时仍直接收起。系统启用「减少动态效果」后保留选中状态和结果提示。
- 预览非敏感图片时，点击放大镜依次切换 2 倍、3 倍和关闭。移动指针查看局部，也可在放大镜按钮聚焦时用方向键移动。放大期间双击图片不会粘贴，Esc 先关闭放大镜。多图文件列表可以用左右箭头按钮逐张查看，粘贴仍保留原文件列表。
- 「显示与操作」提供紧凑、标准、宽松和自定义密度。滚动离开所选记录后，第一次按回车只会重新定位。收藏切换保留原有类别。
- 历史类别包括文本、图片、链接和文件。从访达或资源管理器复制的图片文件归入「文件」，支持缩略图、悬停和空格预览，粘贴或拖出时保留原文件。预览依赖原文件和系统解码能力。原图移走或无法读取时，仍可查看路径，复制、编辑或移除之前保存的描述。
- 公开链接默认在记录中直接显示网页标题、站点图标和网址，可按网页标题搜索。在「偏好设置 → 历史与预览」可关闭联网加载。敏感记录跳过联网加载。当系统 DNS 对域名仅返回 198.18.0.0/15 代理虚拟地址时，通过 Cloudflare 加密 DNS 复核主机名，只连接校验过的公网 IP。
- 用户可选择暂停记录、排除来源应用或跳过高置信敏感文本。保留的敏感记录默认在列表和预览中遮盖。普通清理保护收藏和置顶记录。设置条数上限后，收录和取消保护时会触发检查。清理间隔为 0 且设置了保留时长时，每小时检查一次。

## 图片裁切与标注

选中截图等「图片」记录，按空格预览。点击放大镜旁的「裁切图片」，在图片上拖出要保留的区域。拖动边角调整大小，拖动框内移动选区，也可在顶部输入像素宽度和高度。画布聚焦时，方向键每次移动一个像素。

选好后可直接复制或粘贴。要继续标注，点击「应用裁切」或按回车。按 Esc 取消本次调整。标注工具栏也有「裁切图片」，可以重新调整范围，点「全图」再应用可恢复完整画面并保留标注。

点击「标注图片」可以画矩形、椭圆、箭头，用画笔涂写、添加文字或框选马赛克区域。切换到选择工具后可以拖动、缩放标注，双击文字可重新编辑。输入文字时按回车结束输入，按 Shift+回车换行。按 ⌘Z / Ctrl+Z 撤销，按 ⇧⌘Z / Ctrl+Shift+Z 重做，按 Delete 或退格键删除选中的标注。

工具栏的放大镜可辅助定位笔尖。添加标注后，点击「对照标注」并拖动分界线，或聚焦滑块后按左右方向键。左侧显示标注前的画面，右侧显示标注效果，两侧都保留马赛克。再次点击对照按钮或按 Esc 返回编辑。复制、粘贴始终使用完整成品。

点击底栏「还原原图」可一次清除裁切、标注和马赛克，留在画布继续编辑。误点时按 ⌘Z / Ctrl+Z 可一次恢复全部编辑。还原后直接复制或粘贴会使用原始 PNG。

点击「粘贴」或在标注画布按回车，将成品粘贴到之前的应用。也可点击「复制」只写入系统剪贴板。输出按原始像素保留选区，不受窗口缩放影响。两种操作都保留历史原图，不额外收录成品，不附带 AI 描述。编辑只在本机处理，退出编辑或收起面板后不保存草稿。敏感记录和「文件」记录不提供裁切或标注。

## AI 图片理解

在「偏好设置 → AI 图片理解」中启用功能，填写 DeepSeek API Key 后保存配置。默认使用 [DeepSeek Responses API](https://api-docs.deepseek.com/zh-cn/guides/responses_api/)，API Base URL 为 `https://api.deepseek.com`，模型 ID 为 `deepseek-flash`。应用自动拼接 `/responses`。也可以切换到 Chat Completions 或自定义服务与模型。测试连接会向所选服务发送一张内置色块，调用一次模型。密钥与 AI 配置以明文存放在本机当前环境的 `vision.json` 中，不随历史备份导出。更换地址需要重新填写密钥，本机回环地址可留空。远端服务请使用 HTTPS。

启用并配置好图片理解后，应用才会在收录截图和本地图片文件时生成专用缩略图。缓存按内容共享，后台清理时会回收失效文件，并将可重建的缩略图控制在 256 MiB 以内。选中记录并点击星光按钮才会把这张缩略图和提示词发给模型。整个请求体不超过 3 MB。生成时再次点击可以取消。取消无法撤回已经发出的请求。多文件记录可在预览中逐张操作。敏感记录不提供图片理解。

描述可搜索，会随历史备份保存。按空格预览可查看、编辑、重试、单独复制或移除描述。启用时，正常粘贴会先贴原图或原文件，再贴描述，不按发送键。期间切换目标窗口、重新打开面板或复制新内容会中止第二步。分步完成后系统剪贴板保留描述。可选 HTML 图文用于富文本编辑器，接收效果取决于目标应用。关闭功能或移除描述后按原方式粘贴，也可在预览中选择「仅粘贴原内容」。

## 数据管理

导出备份、恢复历史和迁移目录期间，窗口底部显示当前处理阶段。短任务可能直接结束。请以最终结果提示为准。

偏好设置中可以导出和导入 `.vitropastebak`。明文包是 ZIP，密码包使用 Argon2id 和 XChaCha20-Poly1305。备份包括一致的数据库快照、资源和设置。导出期间可以继续使用剪贴板。仅备份快照引用的托管图片，原图缺失时停止导出或恢复。合并保留本地设置和相同记录，区分纯文本、HTML、RTF 及富文本的纯文本表示。覆盖导入先在暂存目录完成迁移、外键、全文索引和 WAL 校验，再替换现用数据。准备期间如果当前库或设置发生变化，应用会取消覆盖并保留现有数据。旧历史库导入由用户在引导页显式触发。

开发和发布数据分别位于 `dev` 和 `prod` 环境。默认根目录在 macOS 的 `~/Library/Application Support/VitroPaste/` 和 Windows 的 `%LOCALAPPDATA%\VitroPaste\`。偏好设置会显示实际数据位置，可迁移到自定义目录。迁移不会覆盖目标位置已有的历史库。自定义目录暂时离线时，应用保留原路径，临时使用默认目录。若此时有新记录，请先导出备份，再接回原目录并重启，选择「合并并保留现有记录」。也可以在离线期间显式选择「迁回默认位置」，保留默认库并停止自动重连。

## 开发与验证

使用 Go 1.27.4，构建命令须设置 `CGO_ENABLED=0`。macOS 可以运行 `make run`。Windows 开发构建运行 `go build -o vitropaste.exe ./cmd/vitropaste`，然后将对应架构的 WebView2Loader.dll 放在该文件旁。双端 WebView 使用内存 Handler 加载资源，不监听 TCP 端口。

```sh
make generate
make check
CGO_ENABLED=0 go test -run '^$' -bench BenchmarkSearch50k ./internal/storage
```

`make check` 检查 darwin/arm64、darwin/amd64、windows/amd64、windows/arm64，再执行本机 vet 和测试。macOS 桌面会话可额外运行 `VITROPASTE_NATIVE_TEST=1 CGO_ENABLED=0 go test -count=1 ./internal/platform/darwin`，使用独立测试剪贴板验证读写。Windows 运行时和材质观感由首版安装包真机验收。

在已安装的 macOS 应用中验收改动时，参见[本地应用替换与回退](docs/macos-local-update.md)。

## 发布

在 macOS 安装 Go、Python 3 和 makensis 后运行 `make release`。产物位于 `dist/`，包括通用应用、DMG、两种 Windows 安装器和 SHA-256 校验文件。脚本对固定版本微软 SDK 校验摘要，只分发 loader 及许可证。已有 SDK 包可通过 `WEBVIEW2_PACKAGE` 指定。

`make release` 和 `make release-local` 在打包开始时统一记录 UTC 时间、构建平台和 Git 状态。工作区有未提交改动时，提交编号指向构建所基于的 HEAD。Go 版本和目标平台取自可执行文件内嵌的工具链信息。未通过打包脚本构建或缺少 Git 元数据时，对应字段显示「未记录」。

本地长期测试建议运行 `make release-local`，它使用钥匙串中的 Apple Development 证书签名，不进行公证或时间戳上传。后续更新应使用同一签名身份，避免先前的隐私授权因临时签名随构建变化而失效。普通 `make release` 未指定身份时仍采用 ad-hoc 签名。对外分发时可设置 `MAC_SIGN_IDENTITY` 和 `NOTARY_PROFILE` 完成 Developer ID 签名和公证。Developer ID 加固构建使用 wazero 解释器，本地开发构建使用其编译器。Windows Authenticode 可通过 `WINDOWS_PFX`、`WINDOWS_PFX_PASSWORD_FILE` 和 `WINDOWS_TIMESTAMP_URL` 配合 osslsigncode 启用。

默认更新源为本仓库的 GitHub Releases。发布时使用语义版本标签（如 `v0.2.0` 或 `0.2.0`），并上传打包脚本生成的安装器和 `SHA256SUMS`。应用跳过草稿，按版本号选取比本机更新且含匹配安装包的最高版本。`-nightly` 开头的预发布后缀归入 Nightly，其他预发布后缀或 GitHub 标记的预发布版归入 Beta。

| 运行平台 | 安装包文件名（以 0.2.0 为例） |
| --- | --- |
| macOS Apple Silicon / Intel | `VitroPaste-0.2.0-macOS.dmg`，如有 `macOS-arm64.dmg` 或 `macOS-amd64.dmg` 后缀的对应架构包则优先使用 |
| Windows x64 | `VitroPaste-0.2.0-windows-amd64-setup.exe` |
| Windows ARM64 | `VitroPaste-0.2.0-windows-arm64-setup.exe` |

应用优先使用 GitHub 提供的 SHA-256 摘要。附件没有摘要时，读取同一 Release 的 `SHA256SUMS` 中对应文件名的校验值。没有有效校验值时不提供下载。下载完成和打开安装器前都会验证摘要。

如需沿用自定义签名源，构建时注入 `VITROPASTE_UPDATE_PUBLIC_KEY`（Base64 Ed25519 公钥）和相应渠道地址 `VITROPASTE_STABLE_URL`、`VITROPASTE_BETA_URL`、`VITROPASTE_NIGHTLY_URL`。HTTPS 清单中的 `payload` 包含 `version`、`notes` 和按 `darwin-arm64` 等目标标识组织的 `assets`（各含 `url`、`sha256`）。`signature` 为对原始 payload JSON 字节签名后的 Base64 值。验证签名后才接受新版，自定义源配置或验证失败时不会切换到 GitHub。

应用图标源文件为 `build/icon.svg`。更新图标时，先将 `build/icon.svg` 栅格化为 1024×1024 透明背景的 `build/icon.png`，再运行 `go run build/icon.go build cmd/vitropaste` 重新生成 `build/icon.ico` 及 Windows 资源对象 `cmd/vitropaste/rsrc_windows_{amd64,arm64}.syso`。

### 首版验收

首次打开应用后完成引导，复制一段文本，再用呼出快捷键搜索。选中记录后复制或粘贴到自己的编辑器，确认一次复用不会产生重复行。也可检查图片预览、多文件拖出、切换采集开关、暂停记录与重启后的历史。Windows 请额外验证非聚焦面板、中文输入法、缩放和远程桌面回退。

已安装 `playwright-cli` 与 Chrome 的开发机可运行 `VITROPASTE_UI_TEST=1 CGO_ENABLED=0 go test -count=1 ./internal/ui -run TestBrowserHistory`。该测试使用临时库和模拟消息桥，设置 `VITROPASTE_UI_ARTIFACTS` 可以保存模拟背景下的布局截图。

同一命令加上 `VITROPASTE_UI_BENCH=1` 和 `-v` 可单独运行界面性能对照。记录首次显示选中行、重复呼出、滚动、键盘导航、指针跟随、列表刷新和空闲状态。对比时使用同一台机器和相同测试脚本。浏览器数据不含原生窗口合成和系统剪贴板写入。

Windows 玻璃复测先观察日志中的 `window backdrop`、`window=clipboard`、`style` 和 `mode`。`style` 对应所选的 `regular`、`clear` 或 `frosted`。仅完整模式 `vibrancy` 支持切换和预览，`blur` 是基础模糊，`solid` 是实色回退。退出托盘应用后，仅给测试进程设置 `VITROPASTE_EDGE_OPTICS=1` 可对照实验折射，恢复默认时移除变量后重新启动。该实验只作用于完整模式下使用标准或通透玻璃的主面板。

## 自定义插件

在「偏好设置 → 插件」选择本地插件父目录，启用后可从设置页、托盘或全局快捷键执行命令。插件使用语言无关的独立进程协议。清单、打包示例和图片返回格式见[插件开发契约](docs/plugins.md)。

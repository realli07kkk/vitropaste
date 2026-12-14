# VitroPaste 仓库指引

## 协作约定

- 修复前先用现有代码、测试或可复现的操作确认问题。优先小范围修改，兼顾已有历史库、设置和备份包的兼容性。

## 修改入口

- 剪贴板格式读取与写回在 `internal/platform/{darwin,windows}`，内容识别在 `internal/core/clipboard`，采集与复用策略在 `internal/desktop`。保留原文的空白及富文本源，使用纯文本识别链接、颜色和邮箱。写回防重使用与入库相同的内容。
- 历史记录与索引在 `internal/storage`，备份导入在 `internal/library`。已发布的 SQL 迁移按原文校验 SHA-384。变更表结构或索引时，在 `internal/storage/migrations/` 新增顺序编号文件，并在 `migrations.go` 注册。验证旧库升级；合并备份时保留本机设置。
- 窗口生命周期与玻璃几何在 `internal/shell/{darwin,windows}`。页面由 `internal/ui/router.go` 和 `internal/ui/pages/screens.templ` 渲染，交互和样式在 `internal/ui/assets/`。WebView 通过内存 Handler 加载同源资源。动态色值经校验后用 CSSOM 设置，图片走同源路由，保持现有 CSP。

## 设计契约

整体视觉、几何、玻璃材质与交互规范见 [界面设计契约](docs/design.md)。

- 修改界面样式、模板结构、行高计算、图标规范或双端玻璃着色时，必须参考并遵循 `docs/design.md`（包括同心圆角、内容优先布局、常态隐藏行操作区以及 macOS / Windows 对比度分层）。
- 当界面设计契约本身发生变化时，必须在同一次改动中同步更新 `docs/design.md`，保持文档与实现一致。

## 构建与验证

- Go 版本以 `go.mod` 为准。保持 `CGO_ENABLED=0`，macOS 的 Makefile 已设置该变量，Windows 在 PowerShell 中显式设置。
- `dist/` 根目录只保留最新一套标准发布产物。复测用临时目录构建，验包后更新根目录对应产物及 `SHA256SUMS`，交付链接指向根目录。
- 修改 `screens.templ` 后，macOS 执行 `make generate`，Windows 执行 `go generate ./internal/ui`，将生成的 `screens_templ.go` 一并提交。直接编辑生成文件的改动会在下次生成时丢失。
- macOS 提交前运行 `make check`。它交叉编译 macOS 和 Windows 的 amd64、arm64 四个目标，并在当前主机执行 `go vet` 和单元测试。Windows 本地构建按下节执行。
- 改动原生剪贴板时，可在 macOS 桌面会话运行 `VITROPASTE_NATIVE_TEST=1 CGO_ENABLED=0 go test -count=1 ./internal/platform/darwin`。测试使用独立命名剪贴板。涉及窗口命中、拖动、缩放或系统授权时，交付说明应区分已编译的平台和实际运行过的平台。

### Windows 本地构建（PowerShell）

Windows 本地构建无需 Make。在仓库根目录打开 PowerShell，直接用 `go build` 构建开发版。

```powershell
$env:CGO_ENABLED = "0"
go build -o .\vitropaste.exe ./cmd/vitropaste
```

- 默认构建本机架构，产物为仓库根目录的 `vitropaste.exe`，使用 `dev` 数据目录。需要指定架构时，在构建前设置 `$env:GOARCH = "amd64"` 或 `$env:GOARCH = "arm64"`。
- 仅编译无需 WebView2。启动界面前，确保已安装 Microsoft Edge WebView2 Runtime，并将同架构的 `WebView2Loader.dll` 放在 `vitropaste.exe` 旁，再运行 `.\vitropaste.exe`。
- 缺少 DLL 时，按 `build/release.sh` 中的地址和 SHA-256 下载并校验 `Microsoft.Web.WebView2` NuGet 包，按 ZIP 解压。amd64 取 `build/native/x64/WebView2Loader.dll`，arm64 取 `build/native/arm64/WebView2Loader.dll`。

## macOS 本地替换与签名

可执行步骤和回退方法见 [macOS 本地应用替换与回退](docs/macos-local-update.md)。

- **代码变更后必须直接更新本机应用**：在 macOS 上完成会影响运行时行为的代码或静态资源变更并通过 `make check` 后，直接按下列签名、校验与备份流程更新 `/Applications/VitroPaste.app` 并重新启动验收（纯文档修改除外）。

1. 替换已安装的应用前，用 `codesign -dvv -r- /Applications/VitroPaste.app` 查看身份、Team ID 和 designated requirement，用 `codesign -d --entitlements - /Applications/VitroPaste.app` 查看实际权限。
2. 本地证书签名使用 `make release-local`。当钥匙串有多个可用身份时，用 `MAC_SIGN_IDENTITY` 指定与旧版匹配的证书。分发版的 Hardened Runtime、entitlements 与公证流程见 `build/release.sh`。
3. 对新包运行 `codesign --verify --all-architectures --deep --strict`，比对新旧签名要求、entitlements 和架构。验证后备份旧包、退出旧进程、替换并确认新进程从安装路径启动。
4. 升级涉及存储迁移时，回退还需要对应的迁移前数据库快照。开发验证使用临时库或 `dev` 环境，保留用户的 `prod` 数据。

# VitroPaste

M1 开发中的 macOS / Windows 剪贴板面板。演示使用内嵌示例记录，提供明暗切换、滚动列表和独立预览窗口。

## 本机运行

使用 Go 1.27.4。macOS 运行命令如下。

```sh
CGO_ENABLED=0 go run ./cmd/vitropaste
```

Windows PowerShell 中使用下列命令构建。

```powershell
$env:CGO_ENABLED = '0'
go build -o vitropaste.exe ./cmd/vitropaste
```

Windows 需要 WebView2 Runtime，并在可执行文件旁放置同架构的 `WebView2Loader.dll`。可从 Microsoft.Web.WebView2 SDK 的 `build/native/x64` 或 `build/native/arm64` 目录获取，然后运行 `.\vitropaste.exe`。[Microsoft WebView2 分发说明](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution)

## 开发与验证

修改 `internal/ui/pages/*.templ` 后运行 `make generate`。生成的 Go 文件随源码提供。运行 `make check` 可依次构建 darwin/arm64、darwin/amd64、windows/amd64、windows/arm64，再执行本机 vet 和测试。两个目标均可编译纯 Go 宿主，运行时分别调用系统 WebKit 和 WebView2。

`WKURLSchemeHandler` 接收 `vitropaste://app/`，`WebResourceRequested` 接收 `https://vitropaste.local/`。两者在进程内调用同一个 Go Handler，返回页面、HTMX 预览片段、CSS 和脚本。演示路由支持 GET 和 HEAD。窗口事件分别通过 WebKit 的 JavaScript 回调和 WebView2 的 JSON 消息返回页面。

## M1 验收状态

- macOS 已在 Apple Silicon 上运行真实 WKWebView，检查主窗 22 pt 圆角、预览 16 pt 圆角、预览几何、资源请求和主题往返。旧版系统的 NSVisualEffectView 回退仍待实测。
- Windows 已实现非激活窗口、Composition WebView2、HostBackdrop、GaussianBlur、中性灰阶 Composite 叠层、圆角裁剪和预览局部定位。失焦采样、远程桌面回退、鼠标转发及与 macOS 的视觉对齐仍待 Windows 真机验收。
- Windows 的 14 px 边缘折射和独立阴影层尚待实现。微软将 DisplacementMapEffect 列为 Windows.UI.Composition 不支持的效果，需要另行验证折射的渲染路径。[Win2D 效果文档](https://microsoft.github.io/Win2D/WinUI2/html/T_Microsoft_Graphics_Canvas_Effects_DisplacementMapEffect.htm)

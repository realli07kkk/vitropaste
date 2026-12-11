# 自定义插件开发契约（协议 v1）

VitroPaste 在用户触发命令时启动本地可执行文件，通过标准输入发送请求，从标准输出接收一张 PNG。Go、Rust 和其他能读写二进制标准流的语言使用同一协议。宿主管理快捷键、托盘、剪贴板及历史；插件负责实现自己的命令。执行原生程序具有当前账户的系统权限，用户应只启用可信目录中的插件及其更新。

## 用示例验证接入

仓库提供一个只用 Go 标准库的[色卡插件](../examples/plugins/color-chip/main.go)和[清单](../examples/plugins/color-chip/plugin.json)。在仓库根目录执行下列命令，产物放在临时目录。插件开发者需要 Go，最终用户只需已编译的发布包。

macOS（终端）：

```sh
plugin_root=$(mktemp -d)
target="darwin-$(go env GOARCH)"
mkdir -p "$plugin_root/color-chip/bin/$target"
cp examples/plugins/color-chip/plugin.json "$plugin_root/color-chip/"
go build -o "$plugin_root/color-chip/bin/$target/color-chip" ./examples/plugins/color-chip
echo "$plugin_root"
```

Windows（PowerShell）：

```powershell
$pluginRoot = Join-Path $env:TEMP ("vitropaste-plugins-" + [guid]::NewGuid())
$target = "windows-$(go env GOARCH)"
$bin = Join-Path $pluginRoot "color-chip/bin/$target"
New-Item -ItemType Directory -Path $bin -Force | Out-Null
Copy-Item examples/plugins/color-chip/plugin.json "$pluginRoot/color-chip/"
go build -o "$bin/color-chip.exe" ./examples/plugins/color-chip
Write-Output $pluginRoot
```

1. 在「偏好设置 → 插件 → 选择目录」选择命令输出的父目录。每个直属子目录放一个插件。扫描只读清单和文件属性。
2. 启用 Color Chip，点击「生成蓝色色卡」。可以直接粘贴色卡；开启图片采集时也可以在历史中预览。已启用的命令同时出现在菜单栏或托盘，可在设置页为每条命令录制快捷键。
3. 更新插件后点「重新扫描」。同一目录下沿用相同 ID 的启用状态和快捷键。重新扫描、停用或更换目录会取消当前调用并丢弃未交付的结果。切换到其他目录会清除之前的授权和绑定。
4. 卸载时停用插件，移走对应子目录并重新扫描。清理示例前可先在设置页移除目录。插件配置保存在当前环境默认数据目录的 `plugins.json`，与历史备份、数据目录迁移相互独立。

## 发布包和清单

把清单和入口文件一起打包，以插件 ID 作为解压后的顶级文件夹名。例如：

```text
本地插件目录/
  color-chip/
    plugin.json
    bin/
      darwin-arm64/color-chip
      windows-amd64/color-chip.exe
```

| 清单字段 | v1 约定 |
|---|---|
| `protocolVersion` | 整数 `1`。不支持的协议在设置页显示原因。 |
| `id` | 与目录名相同。插件 ID 和命令 ID 均须匹配 `^[a-z0-9][a-z0-9._-]{0,63}$`。发布后保持稳定。 |
| `name`、`version` | 非空显示名称与发布版本字符串。显示名称、版本和命令标题均为单行文字，不含控制字符。插件自行管理发布版本。 |
| `entrypoints` | 以 `darwin-arm64`、`darwin-amd64`、`windows-arm64`、`windows-amd64` 为键，填写实际随包发布的目标。值使用包内相对路径和正斜线；macOS 可执行文件需要执行位，Windows 使用原生 `.exe`。通用 macOS 二进制可以被两个架构共同引用。 |
| `commands` | 1–64 条命令，每条含唯一的 `id` 和显示用 `title`。快捷键由用户分配。 |

清单使用 UTF-8 JSON，最多 64 KiB。发布包使用普通文件和目录，入口应位于包内；链接、绝对路径、上级路径均不受支持。独立仓库可以把源码和构建目录分开，让宿主指向发布包解压目录。更新前结束正在执行的命令，完整替换插件子目录，再重新扫描。分发 macOS 版本时保留执行权限，并按分发渠道处理签名、公证和插件自身使用的系统权限。

## 一次调用的完整格式

一次用户操作启动一个进程，工作目录为插件子目录。宿主不传命令行参数。标准输入是一行以 LF 结尾的 UTF-8 JSON，随后关闭输入：

```json
{"protocolVersion":1,"command":"generate"}
```

成功时，标准输出先写一行 UTF-8 JSON，以一个 LF 字节结束；紧接着写恰好 `size` 个原始 PNG 字节，然后以状态码 0 退出。下面的 512 仅表示示例长度：

```json
{"status":"ok","type":"image/png","size":512,"sourceId":"org.example.editor","sourceName":"Example Editor"}
```

- `sourceId`、`sourceName` 可省略。只有知道内容实际来源时才提供；macOS 应用使用 bundle ID，Windows 应用使用完整可执行文件路径，以便匹配用户已有的来源排除规则。省略来源时，宿主使用 `plugin:<插件 ID>` 和清单名称。
- 响应头上限 8192 字节，不含 LF；PNG 上限 32 MiB，像素数上限 25,165,824。宿主校验长度、尺寸并解码 PNG。Windows 插件也须以二进制方式写标准输出，禁止追加换行、BOM 或日志。
- 预期业务错误用以下格式返回，保留稳定的机器可读 `code`，给 `message` 填写用户可理解的原因。使用同一 ID 字符格式，输出一行后以 0 退出。进程异常、非零退出、无效响应或超时均视为执行失败。诊断文本可写标准错误，当前宿主丢弃该流。
- 宿主一次执行一条命令，时限 30 秒。命令应在退出前完成工作，避免启动脱离调用生命周期的后台进程。

```json
{"status":"error","code":"no-input","message":"请选择一项内容后重试"}
```

## 图片和历史行为

宿主在收到完整有效的成功响应后写系统剪贴板。启用图片采集并符合历史策略时，历史记录使用本次结果的来源；暂停记录、排除该来源、关闭图片采集或超过用户设置的入库大小限制时，仅复制。写剪贴板失败时不收录；复制成功但保存失败时报告部分成功。插件通过返回图片完成交付，直接改写剪贴板会另外触发系统采集。

自测应覆盖成功、业务错误、异常退出、运行超时、停用和更换目录。发布前还应在实际支持的平台验证安装后的权限和可执行文件架构。

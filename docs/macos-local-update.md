# macOS 本地应用替换与回退

维护者需要在已安装的 VitroPaste 中验收改动时，按下面的流程更新。它适用于已经用本机开发证书签名、安装在 `/Applications/VitroPaste.app` 的副本。只需迭代代码时，可以用 `make run` 在开发环境验证。

以下命令从仓库根目录运行。后续步骤沿用同一终端里的变量。

## 1. 确认旧版身份，构建候选包

```sh
installed=/Applications/VitroPaste.app
codesign -dvv -r- "$installed"
security find-identity -v -p codesigning
```

记下旧包的签名身份、Team ID 和 designated requirement（系统识别这份应用所用的签名要求）。从钥匙串选择对应的有效身份，将其指纹填入本机的 `MAC_SIGN_IDENTITY`。如果旧包是从公开发行渠道安装的 Developer ID 版本，先另行测试开发构建，直接覆盖可能影响已有授权。

```sh
# 改过 screens.templ 时，先运行 make generate
make check
```

检查通过后构建。使用空的输出目录，避免误装上次留下的同名包。

```sh
build_dir=$(mktemp -d)
candidate="$build_dir/VitroPaste.app"
MAC_SIGN_IDENTITY='<本机匹配的证书指纹>' OUT_DIR="$build_dir" make release-local
```

`release-local` 复用仓库的跨平台打包脚本，需要装好 Go、Python 3、macOS 构建工具和 `makensis`。脚本也会生成 DMG 和 Windows 安装器，本次替换使用的是 `$candidate`。[构建脚本](../build/release.sh)

## 2. 核对签名，备份旧版

```sh
for app in "$installed" "$candidate"; do
  codesign --verify --all-architectures --deep --strict "$app" || break
  lipo -archs "$app/Contents/MacOS/vitropaste"
  for arch in arm64 x86_64; do
    codesign -dvv --arch "$arch" -r- "$app"
    codesign -d --arch "$arch" --entitlements - "$app"
  done
done
```

两个包都应通过校验并包含 `arm64`、`x86_64`。逐架构比对 Identifier、签名身份、Team ID、designated requirement 和 entitlements。发现意外差异时，先检查所选证书和构建方式，保留当前安装。

```sh
backup_dir="$HOME/Library/Application Support/VitroPaste Backups"
mkdir -p "$backup_dir"
backup="$backup_dir/VitroPaste-$(date +%Y%m%d-%H%M%S).app.zip"
ditto -c -k --sequesterRsrc --keepParent "$installed" "$backup" && unzip -tq "$backup"
```

这个 ZIP 只包含应用程序。**如果改动涉及数据库迁移**，在新版首次启动之前，还要保存迁移前的数据快照。以偏好设置显示的实际数据位置为准，在旧版完全退出后备份数据库、设置和资源，以便回退到同一时间点。

## 3. 替换并验收

1. 从菜单栏退出 VitroPaste。运行 `pgrep -fl '^/Applications/VitroPaste[.]app/Contents/MacOS/vitropaste([[:space:]]|$)'`，确认旧进程已退出。
2. 运行 `open "$build_dir"`，在 Finder 中选中候选 `VitroPaste.app`，按 ⌘C，再到「应用程序」按 ⌘V，选择「替换」。构建目录中的副本用于下一步比对。
3. 运行下面的命令。签名和文件比对均通过后，才会从安装路径启动。看到安装路径对应的新 PID，即可验收本次改动。

```sh
codesign --verify --all-architectures --deep --strict "$installed" &&
  cmp "$candidate/Contents/MacOS/vitropaste" "$installed/Contents/MacOS/vitropaste" &&
  open "$installed"
pgrep -fl '^/Applications/VitroPaste[.]app/Contents/MacOS/vitropaste([[:space:]]|$)'
```

版本号可能连续多次相同，`cmp` 能确认实际安装了本次构建。按本次改动验证用户操作。例如修改预览时，可在空白编辑器中放好光标，呼出历史窗口，用测试图片验证悬停预览与移出收起，用测试文本验证空格预览、双击粘贴以及插入位置。验收通过后可清理 `$build_dir`，保留旧版备份。

## 4. 需要回退时

退出新版，将备份 ZIP 解压到空目录，对解压出的 `VitroPaste.app` 执行第 2 步的签名校验。用它作为候选包，按第 3 步替换并核对。如果新版已经执行了不兼容的数据库迁移，在启动旧版之前先保全当前数据，再恢复对应的迁移前快照。

#!/bin/sh
# 在 macOS 制作通用应用及两个 Windows 架构的每用户安装器。
set -eu
cd "$(dirname "$0")/.."
repo=$(pwd)
out=${OUT_DIR:-"$repo/dist"}
work=$(mktemp -d "${TMPDIR:-/tmp}/vitropaste-package.XXXXXX")
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"
version=1.1.0
export CGO_ENABLED=0
flags="-s -w -X github.com/realli07kkk/vitropaste/internal/core/paths.Environment=prod"
# 每次打包只采集一次，确保通用应用的两个架构和两个 Windows 安装包使用相同信息。
info=github.com/realli07kkk/vitropaste/internal/core/buildinfo
built_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
host_os=$(go env GOHOSTOS)
host_arch=$(go env GOHOSTARCH)
flags="$flags -X $info.builtAt=$built_at -X $info.host=$host_os/$host_arch"
if [ -e .git ] && commit=$(git rev-parse --verify HEAD 2>/dev/null); then
  changes=$(git status --porcelain --untracked-files=normal)
  modified=false
  if [ -n "$changes" ]; then modified=true; fi
  flags="$flags -X $info.commit=$commit -X $info.modified=$modified"
fi
for key in PublicKey StableURL BetaURL NightlyURL; do
  case "$key" in
    PublicKey) value=${VITROPASTE_UPDATE_PUBLIC_KEY:-} ;;
    StableURL) value=${VITROPASTE_STABLE_URL:-} ;;
    BetaURL) value=${VITROPASTE_BETA_URL:-} ;;
    NightlyURL) value=${VITROPASTE_NIGHTLY_URL:-} ;;
  esac
  if [ -n "$value" ]; then flags="$flags -X github.com/realli07kkk/vitropaste/internal/core/update.$key=$value"; fi
done
sdk=${WEBVIEW2_PACKAGE:-"$work/webview2.nupkg"}
if [ ! -f "$sdk" ]; then
  curl -fLsS --retry 2 -o "$sdk" https://api.nuget.org/v3-flatcontainer/microsoft.web.webview2/1.0.3856.49/microsoft.web.webview2.1.0.3856.49.nupkg
fi
python3 - "$sdk" <<'PY'
import hashlib,sys
with open(sys.argv[1],'rb') as f:
    if hashlib.sha256(f.read()).hexdigest() != 'bc0f76eb911b569838dc4aa8f8d325269b966bedb592863d26211aef3a099f1a':
        sys.exit('WebView2 package checksum mismatch')
PY
makensis=${MAKENSIS:-makensis}
command -v "$makensis" >/dev/null
# 分发的许可证覆盖两个平台实际编译进应用的依赖。
for os in darwin windows; do
  GOOS="$os" GOARCH=amd64 go list -deps -f '{{with .Module}}{{.Path}} {{.Dir}}{{end}}' ./cmd/vitropaste
done | sort -u > "$work/modules"
python3 - "$work/modules" "$work/ThirdPartyNotices.txt" <<'PY'
import pathlib,sys
out=pathlib.Path(sys.argv[2])
with out.open('w') as f:
    for line in pathlib.Path(sys.argv[1]).read_text().splitlines():
        if not line.strip(): continue
        name,folder=line.split(' ',1)
        if name=='github.com/realli07kkk/vitropaste': continue
        for p in sorted(pathlib.Path(folder).glob('LICEN[SC]E*')):
            if p.is_file(): f.write(name+'\n'+p.read_text(errors='replace')+'\n\n')
    f.write('HTMX\n'+pathlib.Path('internal/ui/assets/htmx.LICENSE').read_text())
    f.write('\n\nFabric.js 7.4.0\n'+pathlib.Path('internal/ui/assets/fabric.LICENSE').read_text())
PY
app="$out/VitroPaste.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$work/Icon.iconset"
cp build/Info.plist "$app/Contents/Info.plist"
cp LICENSE "$work/ThirdPartyNotices.txt" "$app/Contents/Resources/"
for size in 16 32 128 256 512; do
  sips -z "$size" "$size" build/icon.png --out "$work/Icon.iconset/icon_${size}x${size}.png" >/dev/null
  twice=$((size * 2))
  sips -z "$twice" "$twice" build/icon.png --out "$work/Icon.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$work/Icon.iconset" -o "$app/Contents/Resources/VitroPaste.icns"
identity=${MAC_SIGN_IDENTITY:--}
if [ "${MAC_LOCAL_DEVELOPMENT:-0}" = 1 ] && [ "$identity" = "-" ]; then
  echo "release-local requires a certificate-backed signing identity" >&2
  exit 1
fi
mac_tags=""
if [ "$identity" != "-" ] && [ "${MAC_LOCAL_DEVELOPMENT:-0}" != 1 ]; then mac_tags=vitropaste_hardened; fi
for arch in amd64 arm64; do
  GOOS=darwin GOARCH="$arch" go build -tags "$mac_tags" -buildvcs=false -trimpath -ldflags "$flags" -o "$work/mac-$arch" ./cmd/vitropaste
done
lipo -create "$work/mac-amd64" "$work/mac-arm64" -output "$app/Contents/MacOS/vitropaste"
if [ "$identity" = "-" ]; then
  codesign --force --sign - "$app"
elif [ "${MAC_LOCAL_DEVELOPMENT:-0}" = 1 ]; then
  # 本地开发使用证书签名，保持本地版原有的 WASM 编译执行模式。
  codesign --force --timestamp=none --sign "$identity" "$app"
else
  codesign --force --options runtime --entitlements build/entitlements.plist --timestamp --sign "$identity" "$app"
fi
codesign --verify --deep --strict "$app"
mkdir "$work/dmg"
ditto "$app" "$work/dmg/VitroPaste.app"
ln -s /Applications "$work/dmg/Applications"
hdiutil create -quiet -ov -volname VitroPaste -fs HFS+ -srcfolder "$work/dmg" -format UDZO "$out/VitroPaste-$version-macOS.dmg"
if [ "${MAC_LOCAL_DEVELOPMENT:-0}" != 1 ] && [ -n "${NOTARY_PROFILE:-}" ]; then
  xcrun notarytool submit "$out/VitroPaste-$version-macOS.dmg" --keychain-profile "$NOTARY_PROFILE" --wait
  xcrun stapler staple "$out/VitroPaste-$version-macOS.dmg"
fi
sign_windows() {
  if [ -n "${WINDOWS_PFX:-}" ]; then
    osslsigncode sign -pkcs12 "$WINDOWS_PFX" -readpass "$WINDOWS_PFX_PASSWORD_FILE" -h sha256 -n VitroPaste -ts "$WINDOWS_TIMESTAMP_URL" -in "$1" -out "$1.signed"
    mv "$1.signed" "$1"
  fi
}
for arch in amd64 arm64; do
  bundle="$work/windows-$arch"
  mkdir "$bundle"
  GOOS=windows GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags "$flags -H=windowsgui" -o "$bundle/vitropaste.exe" ./cmd/vitropaste
  sign_windows "$bundle/vitropaste.exe"
  dllarch="$arch"; if [ "$arch" = amd64 ]; then dllarch=x64; fi
  unzip -p "$sdk" "build/native/$dllarch/WebView2Loader.dll" > "$bundle/WebView2Loader.dll"
  unzip -p "$sdk" LICENSE.txt > "$bundle/WebView2-LICENSE.txt"
  python3 - "$bundle" "$arch" <<'PY_CHECK'
import pathlib,struct,sys
folder=pathlib.Path(sys.argv[1])
machine={'amd64':0x8664,'arm64':0xaa64}[sys.argv[2]]
for name in ('vitropaste.exe','WebView2Loader.dll'):
    raw=(folder/name).read_bytes()
    pe=struct.unpack_from('<I',raw,60)[0]
    if raw[pe:pe+4] != b'PE\0\0' or struct.unpack_from('<H',raw,pe+4)[0] != machine:
        sys.exit('architecture mismatch: '+name)
    if name.endswith('.exe') and (struct.unpack_from('<H',raw,pe+24+68)[0] != 2 or b'com.realli07kkk.vitropaste' not in raw):
        sys.exit('missing GUI subsystem or product manifest')
PY_CHECK
  cp LICENSE "$bundle/LICENSE.txt"; cp "$work/ThirdPartyNotices.txt" "$bundle/"
  "$makensis" -V2 "-DSOURCE=$repo/build" "-DBUNDLE=$bundle" "-DOUTFILE=$out/VitroPaste-$version-windows-$arch-setup.exe" build/installer.nsi
  sign_windows "$out/VitroPaste-$version-windows-$arch-setup.exe"
done
(
  cd "$out"
  dmg="VitroPaste-$version-macOS.dmg"
  x64="VitroPaste-$version-windows-amd64-setup.exe"
  arm64="VitroPaste-$version-windows-arm64-setup.exe"
  shasum -a 256 "$dmg" "$x64" "$arm64" > "$work/SHA256SUMS"
  cp "$work/SHA256SUMS" SHA256SUMS
  # 新包全部生成后才清理仓库 dist 中的旧发布包。自定义输出目录由调用方管理。
  if [ "$(pwd -P)" = "$repo/dist" ]; then
    for file in VitroPaste-[0-9]*-macOS.dmg VitroPaste-[0-9]*-windows-amd64-setup.exe VitroPaste-[0-9]*-windows-arm64-setup.exe; do
      case "$file" in "$dmg"|"$x64"|"$arm64") continue ;; esac
      if [ -f "$file" ]; then rm -f "$file"; fi
    done
  fi
)

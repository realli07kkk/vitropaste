Unicode True
!include "MUI2.nsh"
!include "nsDialogs.nsh"

!define SETUP_REVISION 1
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\VitroPaste"
Name "VitroPaste 0.1.3 R${SETUP_REVISION}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\VitroPaste"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
RequestExecutionLevel user
SetCompressor /SOLID lzma
AllowSkipFiles off
ManifestDPIAware true
ManifestDPIAwareness PerMonitorV2,PerMonitor
ManifestSupportedOS all
BrandingText " "
VIProductVersion "0.1.3.${SETUP_REVISION}"
VIAddVersionKey /LANG=1033 "ProductName" "VitroPaste"
VIAddVersionKey /LANG=1033 "FileDescription" "VitroPaste installer"
VIAddVersionKey /LANG=1033 "FileVersion" "0.1.3.${SETUP_REVISION}"
VIAddVersionKey /LANG=1033 "LegalCopyright" "VitroPaste contributors"

!define MUI_ICON "${SOURCE}/icon.ico"
!define MUI_UNICON "${SOURCE}/icon.ico"
!define MUI_BGCOLOR "F5F8FC"
!define MUI_TEXTCOLOR "202735"
!define MUI_DIRECTORYPAGE_TEXT_TOP "$(InstallIntro)"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
Page custom ShowResult
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
SetFont /LANG=${LANG_ENGLISH} "Segoe UI" 9
SetFont /LANG=${LANG_SIMPCHINESE} "Microsoft YaHei UI" 9

LangString InstallIntro ${LANG_ENGLISH} "Install VitroPaste for your account. To update, quit VitroPaste from the system tray and select its existing folder. Your history and settings will be kept."
LangString InstallIntro ${LANG_SIMPCHINESE} "为当前用户安装 VitroPaste。覆盖安装前，请从系统托盘退出旧版，再选择原安装目录。历史记录和设置会保留。"
LangString Installed ${LANG_ENGLISH} "Installation complete"
LangString Installed ${LANG_SIMPCHINESE} "安装完成"
LangString Ready ${LANG_ENGLISH} "You can open VitroPaste from the Start menu."
LangString Ready ${LANG_SIMPCHINESE} "你可以从开始菜单打开 VitroPaste。"
LangString LinkCreated ${LANG_ENGLISH} "Desktop shortcut created"
LangString LinkCreated ${LANG_SIMPCHINESE} "已创建桌面快捷方式"
LangString LinkFailed ${LANG_ENGLISH} "Desktop shortcut could not be created. Check access to your desktop."
LangString LinkFailed ${LANG_SIMPCHINESE} "桌面快捷方式创建失败，请检查桌面目录的写入权限。"
LangString RevealLink ${LANG_ENGLISH} "Show shortcut in File Explorer"
LangString RevealLink ${LANG_SIMPCHINESE} "在文件资源管理器中显示快捷方式"
LangString QuitBeforeUninstall ${LANG_ENGLISH} "Quit VitroPaste from the system tray, then run the uninstaller again."
LangString QuitBeforeUninstall ${LANG_SIMPCHINESE} "请先从系统托盘退出 VitroPaste，再运行卸载程序。"
LangString AdminTaskError ${LANG_ENGLISH} "Removing the VitroPaste administrator task requires permission. Run the uninstaller as administrator."
LangString AdminTaskError ${LANG_SIMPCHINESE} "删除 VitroPaste 管理员任务需要相应权限，请以管理员身份运行卸载程序。"

Var DesktopDir
Var DesktopLink
Var LinkCreated

!macro ResolveDesktop
  ; 使用 Shell 返回的实际桌面路径，支持 OneDrive 和企业文件夹重定向。
  GetKnownFolderPath $DesktopDir "{B4BFCC3A-DB2C-424C-B029-7FE99A87C641}"
  ${If} $DesktopDir == ""
    StrCpy $DesktopDir "$DESKTOP"
  ${EndIf}
!macroend

Function CreateDesktopLink
  !insertmacro ResolveDesktop
  StrCpy $LinkCreated 0
  ${If} $DesktopDir != ""
    StrCpy $DesktopLink "$DesktopDir\VitroPaste.lnk"
    ClearErrors
    CreateDirectory "$DesktopDir"
    CreateShortcut "$DesktopLink" "$INSTDIR\vitropaste.exe" "" "$INSTDIR\vitropaste.exe" 0
    IfErrors failed
    IfFileExists "$DesktopLink" 0 failed
    StrCpy $LinkCreated 1
    DetailPrint "$(LinkCreated): $DesktopLink"
    ; SHCNE_UPDATEDIR / SHCNF_PATHW：让资源管理器刷新重定向的桌面。
    System::Call 'shell32::SHChangeNotify(i 0x1000, i 5, w "$DesktopDir", p 0)'
    Return
  ${EndIf}
  failed:
  DetailPrint "$(LinkFailed) $DesktopLink"
FunctionEnd

Function ShowResult
  !insertmacro MUI_HEADER_TEXT "$(Installed)" "$(Ready)"
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}
  ${If} $LinkCreated == 1
    ${NSD_CreateLabel} 0 8u 100% 20u "$(LinkCreated)"
  ${Else}
    ${NSD_CreateLabel} 0 8u 100% 20u "$(LinkFailed)"
  ${EndIf}
  Pop $0
  ${If} $DesktopLink != ""
    ${NSD_CreateText} 0 34u 100% 14u "$DesktopLink"
    Pop $0
    SendMessage $0 ${EM_SETREADONLY} 1 0
  ${EndIf}
  ${If} $LinkCreated == 1
    ${NSD_CreateLink} 0 60u 100% 16u "$(RevealLink)"
    Pop $0
    ${NSD_OnClick} $0 RevealDesktopLink
  ${EndIf}
  nsDialogs::Show
FunctionEnd

Function RevealDesktopLink
  Pop $0
  ExecShell "open" "$WINDIR\explorer.exe" '/select,"$DesktopLink"'
FunctionEnd

Section
  SetShellVarContext current
  SetOutPath "$INSTDIR"
  File "${BUNDLE}/vitropaste.exe"
  File "${BUNDLE}/WebView2Loader.dll"
  File "${BUNDLE}/LICENSE.txt"
  File "${BUNDLE}/ThirdPartyNotices.txt"
  File "${BUNDLE}/WebView2-LICENSE.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\VitroPaste.lnk" "$INSTDIR\vitropaste.exe"
  Call CreateDesktopLink
  WriteRegStr HKCU "Software\Classes\.vitropastebak" "" "VitroPaste.Backup"
  WriteRegStr HKCU "Software\Classes\VitroPaste.Backup" "" "VitroPaste backup"
  WriteRegStr HKCU "Software\Classes\VitroPaste.Backup\shell\open\command" "" '"$INSTDIR\vitropaste.exe" "%1"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "VitroPaste"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "0.1.3.${SETUP_REVISION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd
Section "Uninstall"
  SetShellVarContext current
  FindWindow $0 "VitroPastePanel" "VitroPaste"
  StrCmp $0 0 un_cleanup
  ; WM_APP + 20
  SendMessage $0 0x8014 0 0 /TIMEOUT=2000
  StrCpy $1 50
  un_wait:
    Sleep 100
    FindWindow $0 "VitroPastePanel" "VitroPaste"
    StrCmp $0 0 un_cleanup
    IntOp $1 $1 - 1
    IntCmp $1 0 un_busy un_busy un_wait
  un_busy:
    MessageBox MB_OK "$(QuitBeforeUninstall)"
    Abort
  un_cleanup:
  nsExec::ExecToStack '"$SYSDIR\schtasks.exe" /Query /TN VitroPasteAdmin'
  Pop $0
  Pop $1
  StrCmp $0 0 0 un_shortcuts
  nsExec::ExecToStack '"$SYSDIR\schtasks.exe" /Delete /TN VitroPasteAdmin /F'
  Pop $0
  Pop $1
  StrCmp $0 0 un_shortcuts
  MessageBox MB_OK "$(AdminTaskError)"
  Abort
  un_shortcuts:
  Delete "$SMPROGRAMS\VitroPaste.lnk"
  !insertmacro ResolveDesktop
  ${If} $DesktopDir != ""
    Delete "$DesktopDir\VitroPaste.lnk"
  ${EndIf}
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "VitroPaste"
  ReadRegStr $0 HKCU "Software\Classes\.vitropastebak" ""
  StrCmp $0 "VitroPaste.Backup" 0 +2
  DeleteRegKey HKCU "Software\Classes\.vitropastebak"
  DeleteRegKey HKCU "Software\Classes\VitroPaste.Backup"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  Delete "$INSTDIR\vitropaste.exe"
  Delete "$INSTDIR\WebView2Loader.dll"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\ThirdPartyNotices.txt"
  Delete "$INSTDIR\WebView2-LICENSE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd

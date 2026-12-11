Unicode True
Name "VitroPaste"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\VitroPaste"
RequestExecutionLevel user
SetCompressor /SOLID lzma
Icon "${SOURCE}/icon.ico"
UninstallIcon "${SOURCE}/icon.ico"
VIProductVersion "0.1.2.0"
VIAddVersionKey /LANG=1033 "ProductName" "VitroPaste"
VIAddVersionKey /LANG=1033 "FileDescription" "VitroPaste installer"
VIAddVersionKey /LANG=1033 "FileVersion" "0.1.2"
VIAddVersionKey /LANG=1033 "LegalCopyright" "VitroPaste contributors"
Page directory
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles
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
  WriteRegStr HKCU "Software\Classes\.vitropastebak" "" "VitroPaste.Backup"
  WriteRegStr HKCU "Software\Classes\VitroPaste.Backup" "" "VitroPaste backup"
  WriteRegStr HKCU "Software\Classes\VitroPaste.Backup\shell\open\command" "" '"$INSTDIR\vitropaste.exe" "%1"'
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\VitroPaste" "DisplayName" "VitroPaste"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\VitroPaste" "DisplayVersion" "0.1.2"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\VitroPaste" "UninstallString" '"$INSTDIR\Uninstall.exe"'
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
    MessageBox MB_OK "Quit VitroPaste from its system tray menu, then run the uninstaller again."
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
  MessageBox MB_OK "Removing the VitroPaste administrator task requires permission. Run the uninstaller as administrator."
  Abort
  un_shortcuts:
  Delete "$SMPROGRAMS\VitroPaste.lnk"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "VitroPaste"
  ReadRegStr $0 HKCU "Software\Classes\.vitropastebak" ""
  StrCmp $0 "VitroPaste.Backup" 0 +2
  DeleteRegKey HKCU "Software\Classes\.vitropastebak"
  DeleteRegKey HKCU "Software\Classes\VitroPaste.Backup"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\VitroPaste"
  Delete "$INSTDIR\vitropaste.exe"
  Delete "$INSTDIR\WebView2Loader.dll"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\ThirdPartyNotices.txt"
  Delete "$INSTDIR\WebView2-LICENSE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd

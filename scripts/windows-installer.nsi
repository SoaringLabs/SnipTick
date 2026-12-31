; Unicode, per-user installer. No service, admin prompt or machine-wide keys.
Unicode true
RequestExecutionLevel user
ManifestDPIAware true
SetCompressor /SOLID lzma
SetCompressorDictSize 32
SetDatablockOptimize on
CRCCheck force
!include MUI2.nsh
!include LogicLib.nsh
!include FileFunc.nsh
!include x64.nsh
!include WinVer.nsh
!include "files.nsh"

Name "SnipTick"
OutFile "SnipTick-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\SnipTick"
BrandingText "SnipTick ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "SnipTick"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "SnipTick Setup (${ARCH})"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "CompanyName" "Soaring Labs"
VIAddVersionKey "LegalCopyright" "© SnipTick contributors"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\SnipTick"
!define MUI_ICON "SnipTick.ico"
!define MUI_UNICON "SnipTick.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\SnipTick.exe"
!define MUI_FINISHPAGE_RUN_PARAMETERS "--settings"
!define MUI_FINISHPAGE_RUN_TEXT "$(Launch)"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"

LangString Launch ${LANG_ENGLISH} "Open SnipTick settings"
LangString Launch ${LANG_SIMPCHINESE} "打开 SnipTick 设置"
LangString Platform ${LANG_ENGLISH} "This installer requires Windows 10 version 2004 or later for ${ARCH}."
LangString Platform ${LANG_SIMPCHINESE} "此安装包适用于 Windows 10 2004 及以上版本的 ${ARCH} 系统。"
LangString Failed ${LANG_ENGLISH} "Could not replace the application. Close SnipTick and retry."
LangString Failed ${LANG_SIMPCHINESE} "无法替换应用文件。请退出 SnipTick 后重试。"
LangString Busy ${LANG_ENGLISH} "Finish your capture and close SnipTick before uninstalling."
LangString Busy ${LANG_SIMPCHINESE} "请完成当前截图并退出 SnipTick，再卸载应用。"

Var Stage
Var Upgrade
Var SetupLock

!macro AcquireSetupLock
  System::Call 'kernel32::CreateMutexW(p0,i0,w "Local\SnipTick.PerUserSetup")p.r0?e'
  Pop $1
  StrCpy $SetupLock $0
  ${If} $0 == 0
  ${OrIf} $1 = 183
    SetErrorLevel 1618
    Quit
  ${EndIf}
!macroend

Function .onInit
  !insertmacro AcquireSetupLock
  SetShellVarContext current
  StrCpy $INSTDIR "$LOCALAPPDATA\Programs\SnipTick"
  ${IfNot} ${AtLeastWin10}
  ${OrIfNot} ${AtLeastBuild} 19041
    Goto unsupported
  ${EndIf}
!if "${ARCH}" == "arm64"
  ${IfNot} ${IsNativeARM64}
!else
  ${IfNot} ${IsNativeAMD64}
!endif
  unsupported:
    MessageBox MB_OK|MB_ICONSTOP "$(Platform)" /SD IDOK
    SetErrorLevel 1633
    Quit
  ${EndIf}
  StrCpy $Upgrade 0
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/UPGRADE" $1
  ${IfNot} ${Errors}
    StrCpy $Upgrade 1
  ${EndIf}
FunctionEnd

; Only names listed by the packager may be changed. A failed move restores
; the previous files, including the previous uninstaller. Unknown files,
; preferences, history, user exports and Credential Manager are untouched.
!macro Commit NAME
  ClearErrors
  ${If} ${FileExists} "$INSTDIR\${NAME}"
    Rename "$INSTDIR\${NAME}" "$Stage\Previous\${NAME}"
    IfErrors rollback
  ${EndIf}
  Rename "$Stage\Files\${NAME}" "$INSTDIR\${NAME}"
  IfErrors rollback
!macroend

!macro Restore NAME
  ClearErrors
  ${If} ${FileExists} "$Stage\Previous\${NAME}"
    Delete "$INSTDIR\${NAME}"
    Rename "$Stage\Previous\${NAME}" "$INSTDIR\${NAME}"
    IfErrors keepBackup
  ${ElseIfNot} ${FileExists} "$Stage\Files\${NAME}"
    Delete "$INSTDIR\${NAME}"
  ${EndIf}
!macroend

!macro Remove NAME
  Delete "$INSTDIR\${NAME}"
!macroend

Section "SnipTick"
  ClearErrors
  CreateDirectory "$INSTDIR"
  IfErrors failed
  GetTempFileName $Stage "$INSTDIR"
  IfErrors failed
  Delete "$Stage"
  CreateDirectory "$Stage\Previous\licenses"
  CreateDirectory "$Stage\Previous\OCR"
  SetOutPath "$Stage\Files"
  IfErrors cleanup
  File /r "payload\*"
  IfErrors cleanup
  WriteUninstaller "$Stage\Files\Uninstall.exe"
  IfErrors cleanup
  SetOutPath "$INSTDIR"
  CreateDirectory "$INSTDIR\licenses"
  CreateDirectory "$INSTDIR\OCR"
  IfErrors cleanup

  ${If} ${FileExists} "$INSTDIR\SnipTick.exe"
    ClearErrors
    ExecWait '"$Stage\Files\SnipTick.exe" --quit' $0
    IfErrors cleanup
    ${If} $0 != 0
      Goto cleanup
    ${EndIf}
    StrCpy $0 80
  waitForExit:
    ClearErrors
    Rename "$INSTDIR\SnipTick.exe" "$Stage\Previous\SnipTick.exe"
    ${If} ${Errors}
      IntOp $0 $0 - 1
      IntCmp $0 0 cleanup
      Sleep 100
      Goto waitForExit
    ${EndIf}
  ${EndIf}
  !insertmacro PayloadFiles Commit
  ClearErrors
  Rename "$Stage\Files\SnipTick.exe" "$INSTDIR\SnipTick.exe"
  IfErrors rollback
  RMDir /r "$Stage"
  SetOutPath "$INSTDIR"
  CreateShortcut "$SMPROGRAMS\SnipTick.lnk" "$INSTDIR\SnipTick.exe" "--settings" "$INSTDIR\SnipTick.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "SnipTick"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\SnipTick.exe,0"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "Soaring Labs"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" ${INSTALLED_KB}
  ${If} $Upgrade == 1
    Exec '"$INSTDIR\SnipTick.exe" --settings'
  ${EndIf}
  Goto finished
rollback:
  !insertmacro Restore "SnipTick.exe"
  !insertmacro PayloadFiles Restore
cleanup:
  SetOutPath "$TEMP"
  RMDir /r "$Stage"
  Goto failed
keepBackup:
  DetailPrint "Backup: $Stage\Previous"
failed:
  MessageBox MB_OK|MB_ICONSTOP "$(Failed)" /SD IDOK
  SetErrorLevel 1603
  Abort
finished:
SectionEnd

Function un.onInit
  !insertmacro AcquireSetupLock
  SetShellVarContext current
  StrCmp "$INSTDIR" "$LOCALAPPDATA\Programs\SnipTick" +3
  SetErrorLevel 1605
  Quit
FunctionEnd

Section "Uninstall"
  ${If} ${FileExists} "$INSTDIR\SnipTick.exe"
    ClearErrors
    ExecWait '"$INSTDIR\SnipTick.exe" --quit' $0
    IfErrors busy
    ${If} $0 != 0
      Goto busy
    ${EndIf}
    StrCpy $0 80
  waitForExit:
    ClearErrors
    Delete "$INSTDIR\SnipTick.exe"
    ${If} ${Errors}
      IntOp $0 $0 - 1
      IntCmp $0 0 busy
      Sleep 100
      Goto waitForExit
    ${EndIf}
  ${EndIf}
  !insertmacro PayloadFiles Remove
  RMDir "$INSTDIR\licenses"
  RMDir "$INSTDIR\OCR"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\SnipTick.lnk"
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "SnipTick"
  ${If} $0 == '"$INSTDIR\SnipTick.exe" --mygo-opened-at-login'
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "SnipTick"
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run" "SnipTick"
  ${EndIf}
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  Goto done
busy:
  MessageBox MB_OK|MB_ICONSTOP "$(Busy)" /SD IDOK
  SetErrorLevel 1603
  Abort
done:
SectionEnd

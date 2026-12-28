Unicode true
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"
!define APP "Modbus Studio"
!define VER "1.0.3"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\AgentCode996.ModbusStudio"
Name "${APP} ${VER}"
OutFile "ModbusStudio-v1.0.3-Windows-x64-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\Modbus Studio"
InstallDirRegKey HKCU "${KEY}" "InstallLocation"
RequestExecutionLevel user
SetCompressor /SOLID lzma
VIProductVersion "1.0.3.0"
VIAddVersionKey /LANG=2052 "ProductName" "${APP}"
VIAddVersionKey /LANG=2052 "FileDescription" "Modbus Studio Windows 安装程序"
VIAddVersionKey /LANG=2052 "CompanyName" "SimpleAI / AgentCode996"
VIAddVersionKey /LANG=2052 "FileVersion" "${VER}"
VIAddVersionKey /LANG=2052 "ProductVersion" "${VER}"
VIAddVersionKey /LANG=2052 "LegalCopyright" "Copyright (c) 2026 SimpleAI / AgentCode996"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_NOAUTOCLOSE
!define MUI_UNFINISHPAGE_NOAUTOCLOSE
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "payload/LICENSE"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_UNPAGE_FINISH
!insertmacro MUI_LANGUAGE "SimpChinese"
Function .onInit
  SetShellVarContext current
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "该安装包仅支持 Windows x64。" /SD IDOK
    SetErrorLevel 2
    Quit
  ${EndIf}
  SetRegView 64
FunctionEnd
Function un.onInit
  SetShellVarContext current
  SetRegView 64
FunctionEnd
Section "Modbus Studio 主程序（必选）" SEC_MAIN
  SectionIn RO
  ClearErrors
  ClearErrors
  FileOpen $9 "$TEMP\ModbusStudio-Setup.log" w
  FileWrite $9 "Target: $INSTDIR$\r$\n"
  FileClose $9
  ReadRegStr $0 HKCU "${KEY}" "InstallLocation"
  ${If} $0 != ""
    ${If} $0 != $INSTDIR
      MessageBox MB_ICONSTOP "请使用原安装位置升级，或先卸载旧版。" /SD IDOK
      SetErrorLevel 3
      Abort
    ${EndIf}
  ${Else}
    IfFileExists "$INSTDIR\*.*" +2 safe_folder
    Goto blocked_folder
  ${EndIf}
  Goto safe_folder
  blocked_folder:
    MessageBox MB_ICONSTOP "请选择一个新的空文件夹，以免覆盖其他文件。" /SD IDOK
    SetErrorLevel 3
    Abort
  safe_folder:
  SetOverwrite on
  ClearErrors
  CreateDirectory "$INSTDIR"
  IfErrors out_error
  SetOutPath "$INSTDIR"
  IfErrors out_error
  File "payload/ModbusSimulator.exe"
  File "payload/使用手册.md"
  File "payload/LICENSE"
  File "payload/NOTICE"
  File "payload/THIRD-PARTY.txt"
  File "payload/NSIS-COPYRIGHT.txt"
  IfErrors file_error
  SetOutPath "$INSTDIR\licenses"
  IfErrors out_error
  File "payload/licenses/Go-LICENSE.txt"
  File "payload/licenses/go-serial-LICENSE.txt"
  File "payload/licenses/x-sys-LICENSE.txt"
  SetOutPath "$INSTDIR"
  IfErrors file_error
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  IfErrors uninstaller_error
  CreateDirectory "$SMPROGRAMS\Modbus Studio"
  CreateShortCut "$SMPROGRAMS\Modbus Studio\Modbus Studio.lnk" "$INSTDIR\ModbusSimulator.exe"
  CreateShortCut "$SMPROGRAMS\Modbus Studio\使用手册.lnk" "$INSTDIR\使用手册.md"
  CreateShortCut "$SMPROGRAMS\Modbus Studio\卸载.lnk" "$INSTDIR\Uninstall.exe"
  IfErrors shortcut_error
  WriteRegStr HKCU "${KEY}" "DisplayName" "${APP}"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VER}"
  WriteRegStr HKCU "${KEY}" "Publisher" "SimpleAI / AgentCode996"
  WriteRegStr HKCU "${KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\ModbusSimulator.exe"
  WriteRegStr HKCU "${KEY}" "UninstallString" '$\"$INSTDIR\Uninstall.exe$\"'
  WriteRegStr HKCU "${KEY}" "QuietUninstallString" '$\"$INSTDIR\Uninstall.exe$\" /S'
  WriteRegStr HKCU "${KEY}" "URLInfoAbout" "https://github.com/AgentCode996/modbus-simulator"
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
  WriteRegDWORD HKCU "${KEY}" "EstimatedSize" 8000
  IfErrors install_error
  Goto install_done
  out_error:
    StrCpy $8 "Unable to create install folder"
    Goto write_error
  file_error:
    StrCpy $8 "Unable to extract payload"
    Goto write_error
  uninstaller_error:
    StrCpy $8 "Unable to write uninstaller"
    Goto write_error
  shortcut_error:
    StrCpy $8 "Unable to create start menu shortcut"
    Goto write_error
  install_error:
    StrCpy $8 "Unable to write registry"
  write_error:
    FileOpen $9 "$TEMP\ModbusStudio-Setup.log" a
    FileSeek $9 0 END
    FileWrite $9 "$8; target: $INSTDIR$\r$\n"
    FileClose $9
    MessageBox MB_ICONSTOP "安装文件或快捷方式写入失败。请关闭正在运行的 Modbus Studio，再重试。" /SD IDOK
    SetErrorLevel 4
    Abort
  install_done:
SectionEnd
Section "创建桌面快捷方式" SEC_DESKTOP
  ClearErrors
  CreateShortCut "$DESKTOP\Modbus Studio.lnk" "$INSTDIR\ModbusSimulator.exe"
  IfErrors 0 +3
    SetErrorLevel 4
    Abort
SectionEnd
Section "Uninstall"
  Delete "$INSTDIR\ModbusSimulator.exe"
  IfErrors 0 +4
    MessageBox MB_ICONSTOP "请先关闭 Modbus Studio 再卸载。" /SD IDOK
    SetErrorLevel 4
    Abort
  Delete "$INSTDIR\使用手册.md"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\NOTICE"
  Delete "$INSTDIR\THIRD-PARTY.txt"
  Delete "$INSTDIR\NSIS-COPYRIGHT.txt"
  Delete "$INSTDIR\licenses\Go-LICENSE.txt"
  Delete "$INSTDIR\licenses\go-serial-LICENSE.txt"
  Delete "$INSTDIR\licenses\x-sys-LICENSE.txt"
  RMDir "$INSTDIR\licenses"
  Delete "$SMPROGRAMS\Modbus Studio\Modbus Studio.lnk"
  Delete "$SMPROGRAMS\Modbus Studio\使用手册.lnk"
  Delete "$SMPROGRAMS\Modbus Studio\卸载.lnk"
  RMDir "$SMPROGRAMS\Modbus Studio"
  Delete "$DESKTOP\Modbus Studio.lnk"
  DeleteRegKey HKCU "${KEY}"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd

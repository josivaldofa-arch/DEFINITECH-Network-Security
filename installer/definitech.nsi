Unicode true
!include "MUI2.nsh"
!include "LogicLib.nsh"

Name "DEFINITECH Network Security"
OutFile "DEFINITECH-Network-Security-Setup.exe"
InstallDir "$PROGRAMFILES64\DEFINITECH\Network Security"
RequestExecutionLevel admin
SetCompressor /SOLID zlib
SetDateSave on

!define SERVICE "DEFINITECHNetworkSecurity"
!define DISPLAY "DEFINITECH Network Security"
!define DATA "$COMMONAPPDATA\DEFINITECH\Network Security"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "PortugueseBR"

Section "Instalar / reparar"
  SetOutPath "$INSTDIR"
  nsExec::ExecToLog 'sc.exe stop "${SERVICE}"'
  Sleep 2000
  nsExec::ExecToLog 'sc.exe delete "${SERVICE}"'
  Sleep 2000
  File "artex.exe"
  File "definitech-launcher.exe"
  CreateDirectory "${DATA}"
  CreateDirectory "${DATA}\data"
  CreateDirectory "${DATA}\skills"
  IfFileExists "${DATA}\config.json" config_exists 0
    FileOpen $0 "${DATA}\config.json" w
    FileWrite $0 '{$\r$\n  "database": {"dsn": ""},$\r$\n  "skill_dir": "${DATA}\\skills"$\r$\n}$\r$\n'
    FileClose $0
  config_exists:
  nsExec::ExecToLog 'icacls "${DATA}" /inheritance:r /grant:r "NT AUTHORITY\LOCAL SERVICE:(OI)(CI)M" "SYSTEM:(OI)(CI)F" "BUILTIN\Administrators:(OI)(CI)F"'
  nsExec::ExecToLog 'sc.exe create "${SERVICE}" binPath= "$\"$INSTDIR\artex.exe$\"" start= auto obj= "NT AUTHORITY\LocalService" DisplayName= "${DISPLAY}"'
  nsExec::ExecToLog 'sc.exe description "${SERVICE}" "Serviço local DEFINITECH Network Security"'
  nsExec::ExecToLog 'sc.exe sdset "${SERVICE}" "D:(A;;CCLCSW;;;BU)(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)"'
  CreateDirectory "$SMPROGRAMS\DEFINITECH"
  CreateShortcut "$SMPROGRAMS\DEFINITECH\Network Security.lnk" "$INSTDIR\definitech-launcher.exe"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\DEFINITECH\Desinstalar.lnk" "$INSTDIR\Uninstall.exe"
  nsExec::ExecToLog 'sc.exe start "${SERVICE}"'
SectionEnd

Section "Uninstall"
  nsExec::ExecToLog 'sc.exe stop "${SERVICE}"'
  Sleep 1500
  nsExec::ExecToLog 'sc.exe delete "${SERVICE}"'
  Delete "$SMPROGRAMS\DEFINITECH\Network Security.lnk"
  Delete "$SMPROGRAMS\DEFINITECH\Desinstalar.lnk"
  RMDir "$SMPROGRAMS\DEFINITECH"
  RMDir /r "$INSTDIR"
  ; Dados, configuração, banco e chaves em ProgramData são preservados.
SectionEnd

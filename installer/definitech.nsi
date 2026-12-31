Unicode true
!include "MUI2.nsh"
!include "LogicLib.nsh"

Name "DEFINITECH Network Security"
OutFile "..\DEFINITECH-Network-Security-Setup.exe"
InstallDir "$PROGRAMFILES64\DEFINITECH\Network Security"
RequestExecutionLevel admin
SetCompressor /SOLID zlib
SetDateSave on

!define SERVICE "DEFINITECHNetworkSecurity"
!define PG_SERVICE_15 "DEFINITECHPostgreSQL15"
!define PG_SERVICE_17 "DEFINITECHPostgreSQL17"
!define PG_SERVICE_18 "DEFINITECHPostgreSQL18"
Var DataRoot

Function WriteInstallerLog
  Exch $R8
  FileOpen $R9 "$TEMP\DEFINITECH-NSIS-diagnostic.log" a
  FileWrite $R9 "$R8$\r$\n"
  FileClose $R9
  Pop $R8
FunctionEnd

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "PortugueseBR"

Function .onInit
  ReadEnvStr $DataRoot "ProgramData"
  CreateDirectory "$DataRoot\DEFINITECH\Network Security"
  FileOpen $R9 "$DataRoot\DEFINITECH\Network Security\nsis-installer.log" a
  FileWrite $R9 "NSIS .onInit reached.$\r$\n"
  FileClose $R9
FunctionEnd

Section "Instalar / reparar"
  ReadEnvStr $DataRoot "ProgramData"
  FileOpen $R9 "$DataRoot\DEFINITECH\Network Security\nsis-installer.log" a
  FileWrite $R9 "NSIS install section entered.$\r$\n"
  FileClose $R9
  SetOutPath "$PLUGINSDIR"
  File "install-postgresql.ps1"
  ExecWait '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$PLUGINSDIR\install-postgresql.ps1" -ProgramDataRoot "$DataRoot\DEFINITECH\Network Security" -SkillDir "$INSTDIR\skills"' $0
  Push "PostgreSQL bootstrap returned: $0"
  Call WriteInstallerLog
  FileOpen $R9 "$DataRoot\DEFINITECH\Network Security\nsis-installer.log" a
  FileWrite $R9 "PostgreSQL bootstrap returned: $0.$\r$\n"
  FileClose $R9
  ${If} $0 != 0
    IfSilent pg_bootstrap_failed
    MessageBox MB_ICONSTOP|MB_OK "A instalação/configuração do PostgreSQL falhou. O serviço DEFINITECH não será substituído. Consulte o log do instalador."
    pg_bootstrap_failed:
    Abort
  ${EndIf}

  ; Only replace application files after PostgreSQL is ready and validated.
  nsExec::ExecToLog 'sc.exe stop "${SERVICE}"'
  Sleep 2000
  nsExec::ExecToLog 'sc.exe delete "${SERVICE}"'
  Sleep 2000

  SetOutPath "$INSTDIR"
  File "..\artex.exe"
  File "..\definitech-launcher.exe"
  SetOutPath "$INSTDIR\skills"
  File /r "..\skills\*.*"
  CreateDirectory "$DataRoot\DEFINITECH\Network Security\data"
  CreateDirectory "$DataRoot\DEFINITECH\Network Security\logs"
  nsExec::ExecToLog 'icacls.exe "$DataRoot\DEFINITECH\Network Security" /inheritance:r /grant:r "*S-1-5-19:(OI)(CI)M" "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" /T /C'

  nsExec::ExecToLog 'sc.exe create "${SERVICE}" binPath= "$\"$INSTDIR\artex.exe$\"" start= auto obj= "NT AUTHORITY\LocalService" DisplayName= "DEFINITECH Network Security"'
  Pop $0
  Push "sc.exe create returned: $0"
  Call WriteInstallerLog
  ${If} $0 != 0
    IfSilent service_create_failed
    MessageBox MB_ICONSTOP|MB_OK "Não foi possível registrar o serviço DEFINITECH Network Security."
    service_create_failed:
    Abort
  ${EndIf}
  nsExec::ExecToLog 'sc.exe description "${SERVICE}" "Serviço local DEFINITECH Network Security"'

  IfFileExists "$DataRoot\DEFINITECH\PostgreSQL\18\data\postgresql.conf" pg18 0
  IfFileExists "$DataRoot\DEFINITECH\PostgreSQL\17\data\postgresql.conf" pg17 0
  IfFileExists "$DataRoot\DEFINITECH\PostgreSQL\15\data\postgresql.conf" pg15 0
    IfSilent pg_missing_failed
  MessageBox MB_ICONSTOP|MB_OK "A instância PostgreSQL DEFINITECH não foi localizada."
    pg_missing_failed:
  Abort
  pg18:
    nsExec::ExecToLog 'sc.exe config "${SERVICE}" depend= "${PG_SERVICE_18}"'
    Pop $0
    Push "PostgreSQL 18 dependency returned: $0"
    Call WriteInstallerLog
    Goto dependency_done
  pg17:
    nsExec::ExecToLog 'sc.exe config "${SERVICE}" depend= "${PG_SERVICE_17}"'
    Pop $0
    Push "PostgreSQL 17 dependency returned: $0"
    Call WriteInstallerLog
    Goto dependency_done
  pg15:
    nsExec::ExecToLog 'sc.exe config "${SERVICE}" depend= "${PG_SERVICE_15}"'
    Pop $0
    Push "PostgreSQL 15 dependency returned: $0"
    Call WriteInstallerLog
  dependency_done:
  ${If} $0 != 0
    IfSilent service_dependency_failed
    MessageBox MB_ICONSTOP|MB_OK "Não foi possível vincular o serviço DEFINITECH ao PostgreSQL."
    service_dependency_failed:
    Abort
  ${EndIf}

  nsExec::ExecToLog 'sc.exe sdset "${SERVICE}" "D:(A;;CCLCSRP;;;BU)(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)"'
  CreateDirectory "$SMPROGRAMS\DEFINITECH"
  CreateShortcut "$SMPROGRAMS\DEFINITECH\Network Security.lnk" "$INSTDIR\definitech-launcher.exe"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\DEFINITECH\Desinstalar.lnk" "$INSTDIR\Uninstall.exe"

  nsExec::ExecToLog 'sc.exe start "${SERVICE}"'
  Pop $0
  Push "Service start returned: $0"
  Call WriteInstallerLog
  ${If} $0 != 0
    IfSilent service_start_failed
    MessageBox MB_ICONSTOP|MB_OK "Os componentes foram instalados, mas o serviço não iniciou. Verifique o PostgreSQL e os logs em ProgramData."
    service_start_failed:
    Abort
  ${EndIf}
SectionEnd

Section "Uninstall"
  ReadEnvStr $DataRoot "ProgramData"
  nsExec::ExecToLog 'sc.exe stop "${SERVICE}"'
  Sleep 1500
  nsExec::ExecToLog 'sc.exe delete "${SERVICE}"'
  ; Keep the dedicated PostgreSQL engine and its cluster to protect user data.
  nsExec::ExecToLog 'sc.exe stop "${PG_SERVICE_18}"'
  nsExec::ExecToLog 'sc.exe stop "${PG_SERVICE_17}"'
  nsExec::ExecToLog 'sc.exe stop "${PG_SERVICE_15}"'
  nsExec::ExecToLog 'sc.exe config "${PG_SERVICE_18}" start= demand'
  nsExec::ExecToLog 'sc.exe config "${PG_SERVICE_17}" start= demand'
  nsExec::ExecToLog 'sc.exe config "${PG_SERVICE_15}" start= demand'
  Delete "$SMPROGRAMS\DEFINITECH\Network Security.lnk"
  Delete "$SMPROGRAMS\DEFINITECH\Desinstalar.lnk"
  RMDir "$SMPROGRAMS\DEFINITECH"
  RMDir /r "$INSTDIR"
  ; ProgramData and the dedicated PostgreSQL data cluster are intentionally preserved.
SectionEnd

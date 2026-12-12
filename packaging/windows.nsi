Unicode true
Name "KyroTerm"
OutFile "..\dist\kyroterm-windows-amd64-setup.exe"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\KyroTerm"
InstallDir "$LOCALAPPDATA\Programs\KyroTerm"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
RequestExecutionLevel user

LicenseText "Review the KyroTerm AGPLv3 license and the bundled Ghostty MIT license."
LicenseData "..\package-input\Installer-LICENSE.txt"
LicenseForceSelection checkbox "I accept the license terms"
Page license
Page directory
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

Section "Install"
    SetOutPath "$INSTDIR"
    File /oname=kyroterm.exe "..\dist\kyroterm-windows-amd64.exe"
    File "..\package-input\ghostty-vt.dll"
    File "..\package-input\KyroTerm-LICENSE.txt"
    File "..\package-input\Ghostty-LICENSE.txt"
    WriteUninstaller "$INSTDIR\Uninstall.exe"
    CreateShortcut "$SMPROGRAMS\KyroTerm.lnk" "$INSTDIR\kyroterm.exe"
    WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "KyroTerm"
    WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
    WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
    WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
    WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
    Delete "$SMPROGRAMS\KyroTerm.lnk"
    Delete "$INSTDIR\kyroterm.exe"
    Delete "$INSTDIR\ghostty-vt.dll"
    Delete "$INSTDIR\KyroTerm-LICENSE.txt"
    Delete "$INSTDIR\Ghostty-LICENSE.txt"
    Delete "$INSTDIR\Uninstall.exe"
    RMDir "$INSTDIR"
    DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd

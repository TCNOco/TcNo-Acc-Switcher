;TcNo Account Switcher
;Wesley Pyburn (TroubleChute)
;https://github.com/TcNoco/TcNo-Acc-Switcher

;--------------------------------
;Defaults (override via -D on makensis command line)

!ifndef VERSION
  !define VERSION "4.0.10.0"
!endif
!ifndef DISPLAY_VERSION
  !define DISPLAY_VERSION "4.0.10"
!endif

!ifndef INSTALLER_7Z
  !define INSTALLER_7Z "..\..\..\bin\TcNo-Acc-Switcher.7z"
!endif
!ifndef OPEN_SOURCE_LICENSES_TXT
  !define OPEN_SOURCE_LICENSES_TXT "..\..\..\OPEN_SOURCE_LICENSES.txt"
!endif

;--------------------------------
;Include Modern UI and helpers

  !include "MUI2.nsh"
  !include "nsDialogs.nsh"
  !include "FileFunc.nsh"
  !include "x64.nsh"
  !include "WinVer.nsh"

;--------------------------------
;Variables

!define APP_NAME "TcNo Account Switcher"
!define PRODUCT_EXECUTABLE "TcNo-Acc-Switcher.exe"
!define LNK_NAME "TcNo Account Switcher.lnk"
!define COMP_NAME "TroubleChute (Wesley Pyburn)"
!define WEB_SITE "https://tcno.co"
!define COPYRIGHT "TroubleChute (Wesley Pyburn) (C) 2026"
!define DESCRIPTION "TcNo Account Switcher Installer"
!define INSTALL_TYPE "SetShellVarContext current"
!define REG_ROOT "HKCU"
!define REG_APP_PATH "Software\Microsoft\Windows\CurrentVersion\App Paths\${PRODUCT_EXECUTABLE}"
!define UNINSTALL_EXE "Uninstall TcNo Account Switcher.exe"
!define UNINSTALL_LNK_NAME "Uninstall TcNo Account Switcher.lnk"
!define UNINST_PATH "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}"

!define REG_START_MENU "Start Menu Folder"
!define SM_Folder "TcNo Account Switcher"

VIProductVersion  "${VERSION}"
VIAddVersionKey "ProductName"  "${APP_NAME}"
VIAddVersionKey "CompanyName"  "${COMP_NAME}"
VIAddVersionKey "LegalCopyright"  "${COPYRIGHT}"
VIAddVersionKey "FileDescription"  "${DESCRIPTION}"
VIAddVersionKey "FileVersion"  "${VERSION}"

;--------------------------------
;Version specific variables

!define INSTALLER_NAME "TcNo Account Switcher Installer.exe"
!define INSTALL_DIR "$PROGRAMFILES64\TcNo Account Switcher"

;--------------------------------
;Build options
Unicode True
SetCompress off
Name "${APP_NAME}"
Caption "${APP_NAME}"
OutFile "${INSTALLER_NAME}"
BrandingText "${APP_NAME}"
XPStyle on
InstallDirRegKey "${REG_ROOT}" "${REG_APP_PATH}" ""
InstallDir "${INSTALL_DIR}"

RequestExecutionLevel admin
ManifestDPIAware true

;--------------------------------
;Interface Configuration

  !define MUI_ICON "img\icon.ico"
  !define MUI_UNICON "img\icon.ico"
  !define MUI_HEADERIMAGE
  !define MUI_HEADERIMAGE_BITMAP "img\HeaderImage.bmp"
  !define MUI_HEADERIMAGE_UNBITMAP "img\HeaderImage.bmp"
  !define MUI_HEADERIMAGE_BITMAP_STRETCH AspectFitHeight
  !define MUI_HEADERIMAGE_UNBITMAP_STRETCH AspectFitHeight
  !define MUI_ABORTWARNING

  !define MUI_WELCOMEFINISHPAGE_BITMAP "img\SideBanner.bmp"
  !define MUI_WELCOMEFINISHPAGE_BITMAP_NOSTRETCH
  !define MUI_UNWELCOMEFINISHPAGE_BITMAP "img\SideBanner.bmp"
  !define MUI_UNWELCOMEFINISHPAGE_BITMAP_NOSTRETCH

  !define MUI_BGCOLOR 1F212D
  !define MUI_TEXTCOLOR FFFFFF
  !define MUI_INSTFILESPAGE_COLORS "FFFFFF 1F212D"
  !define MUI_FINISHPAGE_LINK_COLOR FFAA00

;--------------------------------
; Custom checkboxes page
Var CheckStats
Var CheckStatsState
Var CheckLaunch
Var CheckLaunchState
Var CheckOfflineMode
Var CheckOfflineModeState
!define CUSTOM_PAGE_ID 101

Function PostInstallPageCreate
  !insertmacro MUI_HEADER_TEXT "Other Options" "Customize behaviour before install."

  nsDialogs::Create 1018
  Pop $0

  ${NSD_CreateLabel} 0 0 100% 24u "Before launching the program, would you like to send anonymous statistics to help improve the program?"
  Pop $1

  ${NSD_CreateCheckbox} 0 24u 100% 12u "Send anonymous statistics (As defined in Privacy Policy)"
  Pop $CheckStats
  ${NSD_SetState} $CheckStats ${BST_CHECKED}

  ${NSD_CreateCheckbox} 0 36u 100% 12u "Offline Mode"
  Pop $CheckOfflineMode
  ${NSD_SetState} $CheckOfflineMode ${BST_UNCHECKED}

  ${NSD_CreateCheckbox} 0 60u 100% 12u "Launch after install"
  Pop $CheckLaunch
  ${NSD_SetState} $CheckLaunch ${BST_CHECKED}

  nsDialogs::Show
FunctionEnd

Function PostInstallPageLeave
  ${NSD_GetState} $CheckStats $CheckStatsState
  ${NSD_GetState} $CheckOfflineMode $CheckOfflineModeState
  ${NSD_GetState} $CheckLaunch $CheckLaunchState
FunctionEnd

;--------------------------------
;Pages

  !insertmacro MUI_PAGE_WELCOME
  !insertmacro MUI_PAGE_DIRECTORY
  !insertmacro MUI_PAGE_COMPONENTS
  Page custom PostInstallPageCreate PostInstallPageLeave function
  !insertmacro MUI_PAGE_INSTFILES

  !define MUI_FINISHPAGE_NOAUTOCLOSE
  !define MUI_FINISHPAGE_LINK "https://github.com/TCNOCo/TcNo-Acc-Switcher"
  !define MUI_FINISHPAGE_LINK_LOCATION "https://github.com/TCNOCo/TcNo-Acc-Switcher"

Function Finish
  ${If} $CheckLaunchState <> 0
    ExecShell "" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  ${EndIf}
FunctionEnd

  !define MUI_PAGE_CUSTOMFUNCTION_LEAVE Finish
  !insertmacro MUI_PAGE_FINISH

  !insertmacro MUI_UNPAGE_CONFIRM
  !insertmacro MUI_UNPAGE_INSTFILES

  !define MUI_UNFINISHPAGE_NOAUTOCLOSE

;--------------------------------
;Languages

  !insertmacro MUI_LANGUAGE "English"

;--------------------------------
;.onInit - Architecture and OS check

Function .onInit
  ${IfNot} ${AtLeastWin10}
    MessageBox MB_OK "This product requires Windows 10 or later."
    Quit
  ${EndIf}

  ${IfNot} ${IsNativeAMD64}
    MessageBox MB_OK "This product requires a 64-bit version of Windows."
    Quit
  ${EndIf}
FunctionEnd

;--------------------------------
;Legacy C# install cleanup
;
;The C# release (4.x and earlier) used this same folder and the same main exe
;name, so installing over it overwrites TcNo-Acc-Switcher.exe and strands
;~250 MB of .NET assemblies, PDBs and asset folders. Deletion is by explicit
;name: a "remove everything we didn't install" sweep would take a portable data
;folder or the user's own files with it.
;
;Keep in sync with internal/legacyinstall/manifest.go, which does the same job
;for installs that were already upgraded before this shipped.

;Renames $INSTDIR\<FileName> to <FileName>.old, replacing any earlier backup.
;Rename fails outright if the target exists, hence the Delete. The relative
;jump skips exactly the two instructions below it.
!macro SetAsideLegacyFile FileName
  IfFileExists "$INSTDIR\${FileName}" 0 +3
    Delete "$INSTDIR\${FileName}.old"
    Rename "$INSTDIR\${FileName}" "$INSTDIR\${FileName}.old"
!macroend

Function CleanLegacyInstall
  ;C#-only markers. Nothing is deleted unless one of these is present.
  IfFileExists "$INSTDIR\TcNo-Acc-Switcher-Server.exe" legacy_found 0
  IfFileExists "$INSTDIR\TcNo-Acc-Switcher-Server.dll" legacy_found 0
  IfFileExists "$INSTDIR\TcNo-Acc-Switcher-Globals.dll" legacy_found 0
  IfFileExists "$INSTDIR\_First_Run_Installer.exe" legacy_found 0
  Return

  legacy_found:
  SetDetailsPrint both
  DetailPrint "Removing files from the previous version..."
  SetDetailsPrint listonly

  ;TcNo-Acc-Switcher.exe is absent on purpose: the C# launcher shared the name
  ;and is replaced by the extract below.
  Delete "$INSTDIR\Additional Licenses.txt"
  Delete "$INSTDIR\CefSharp.Wpf.dll"
  Delete "$INSTDIR\Disclaimer.txt"
  Delete "$INSTDIR\DiscordRPC.dll"
  Delete "$INSTDIR\ExCSS.dll"
  Delete "$INSTDIR\Gameloop.Vdf.JsonConverter.dll"
  Delete "$INSTDIR\Gameloop.Vdf.dll"
  Delete "$INSTDIR\HtmlAgilityPack.dll"
  Delete "$INSTDIR\IconLib.dll"
  Delete "$INSTDIR\Magick.NET-Q8-AnyCPU.dll"
  Delete "$INSTDIR\Magick.NET.Core.dll"
  Delete "$INSTDIR\Microsoft.Extensions.DependencyInjection.Abstractions.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Localization.Abstractions.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Localization.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Logging.Abstractions.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Options.dll"
  Delete "$INSTDIR\Microsoft.Extensions.Primitives.dll"
  Delete "$INSTDIR\Microsoft.IO.RecyclableMemoryStream.dll"
  Delete "$INSTDIR\Microsoft.Web.WebView2.Core.dll"
  Delete "$INSTDIR\Microsoft.Web.WebView2.Core.xml"
  Delete "$INSTDIR\Microsoft.Web.WebView2.WinForms.dll"
  Delete "$INSTDIR\Microsoft.Web.WebView2.WinForms.xml"
  Delete "$INSTDIR\Microsoft.Web.WebView2.Wpf.dll"
  Delete "$INSTDIR\Microsoft.Web.WebView2.Wpf.xml"
  Delete "$INSTDIR\Newtonsoft.Json.dll"
  Delete "$INSTDIR\Privacy Policy.txt"
  Delete "$INSTDIR\SevenZipExtractor.dll"
  Delete "$INSTDIR\SevenZipSharp.dll"
  Delete "$INSTDIR\SharpScss.dll"
  Delete "$INSTDIR\ShimSkiaSharp.dll"
  Delete "$INSTDIR\SkiaSharp.dll"
  Delete "$INSTDIR\SteamKit2.dll"
  Delete "$INSTDIR\Svg.Custom.dll"
  Delete "$INSTDIR\Svg.Model.dll"
  Delete "$INSTDIR\Svg.Skia.dll"
  Delete "$INSTDIR\System.IO.Hashing.dll"
  Delete "$INSTDIR\System.Management.dll"
  Delete "$INSTDIR\System.ServiceProcess.ServiceController.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Globals.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Globals.pdb"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.deps.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.exe"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.pdb"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.runtimeconfig.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.staticwebassets.endpoints.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server.staticwebassets.runtime.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Server_main.exe"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.deps.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.exe"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.pdb"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray.runtimeconfig.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Tray_main.exe"
  Delete "$INSTDIR\TcNo-Acc-Switcher-Updater.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher.deps.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher.dll"
  Delete "$INSTDIR\TcNo-Acc-Switcher.pdb"
  Delete "$INSTDIR\TcNo-Acc-Switcher.runtimeconfig.json"
  Delete "$INSTDIR\TcNo-Acc-Switcher_main.exe"
  Delete "$INSTDIR\VCDiff.dll"
  Delete "$INSTDIR\YamlDotNet.dll"
  Delete "$INSTDIR\ZstdSharp.dll"
  Delete "$INSTDIR\_First_Run_Installer.exe"
  Delete "$INSTDIR\appsettings.Development.json"
  Delete "$INSTDIR\appsettings.json"
  Delete "$INSTDIR\protobuf-net.Core.dll"
  Delete "$INSTDIR\protobuf-net.dll"
  Delete "$INSTDIR\runas.dll"
  Delete "$INSTDIR\runas.exe"
  Delete "$INSTDIR\runas.runtimeconfig.json"
  Delete "$INSTDIR\securifybv.PropertyStore.dll"
  Delete "$INSTDIR\securifybv.ShellLink.dll"
  Delete "$INSTDIR\temp.dll"
  Delete "$INSTDIR\UpdateFinalizeLog.txt"

  ;The C# catalogs are set aside rather than deleted. Nothing imports them -
  ;they are frozen at the last C# release and would shadow the newer ones this
  ;build ships - but a user may have edited one, and .old leaves the old
  ;contents somewhere they can port changes across from by hand.
  !insertmacro SetAsideLegacyFile "Platforms.json"
  !insertmacro SetAsideLegacyFile "GameStats.json"

  RMDir /r "$INSTDIR\Platforms"
  RMDir /r "$INSTDIR\Resources"
  RMDir /r "$INSTDIR\inc"
  RMDir /r "$INSTDIR\originalwwwroot"
  RMDir /r "$INSTDIR\runtimes"
  RMDir /r "$INSTDIR\themes"
  RMDir /r "$INSTDIR\updater"
  RMDir /r "$INSTDIR\x64"
  RMDir /r "$INSTDIR\x86"

  ;The C# installer used a different uninstall key name, so without this the app
  ;is listed twice in Add/Remove Programs.
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\TcNo-Acc-Switcher"

  SetDetailsPrint both
FunctionEnd

;--------------------------------
;Options page hand-over
;
;Records the options page for the app, which applies it once per user on their
;next launch (internal/platform/installer_options.go). It sits beside the exe
;because the installer is elevated, possibly as somebody other than the person
;who runs the app, so no per-user folder is reliably the right one. The app may
;not be able to delete it either, hence the id: each user's settings remember
;the last one applied.
;
;Only choices that differ from the app's defaults are recorded. Boxes left as
;they were must not undo what an existing user has since set in the app.

!define INSTALLER_OPTIONS_FILE "installer-options.json"

Function WriteInstallerOptions
  ;Earlier installers left these where the app never looked.
  Delete "$AppData\${SM_Folder}\SendAnonymousStats.yes"
  Delete "$AppData\${SM_Folder}\SendAnonymousStats.no"
  Delete "$AppData\${SM_Folder}\OfflineMode.yes"
  Delete "$AppData\${SM_Folder}\OfflineMode.no"
  RMDir "$AppData\${SM_Folder}"

  ;Empty means the page was never shown, as in a silent (/S) install: nobody
  ;chose anything, so leave any earlier choice alone.
  ${If} $CheckStatsState == ""
    Return
  ${EndIf}

  Delete "$INSTDIR\${INSTALLER_OPTIONS_FILE}"

  StrCpy $2 "false"
  ${If} $CheckStatsState == ${BST_UNCHECKED}
    StrCpy $2 "true"
  ${EndIf}
  StrCpy $3 "false"
  ${If} $CheckOfflineModeState == ${BST_CHECKED}
    StrCpy $3 "true"
  ${EndIf}
  ${If} $2 == "false"
  ${AndIf} $3 == "false"
    Return
  ${EndIf}

  System::Call 'ole32::CoCreateGuid(g .r0)'
  FileOpen $1 "$INSTDIR\${INSTALLER_OPTIONS_FILE}" w
  FileWrite $1 '{"id":"$0","disableStats":$2,"offlineMode":$3}'
  FileClose $1
FunctionEnd

;--------------------------------
;Installer Sections

Section "Start Menu shortcuts" Shortcuts_StartMenu
  CreateDirectory "$SMPROGRAMS\${SM_Folder}"
  CreateShortcut "$SMPROGRAMS\${SM_Folder}\${LNK_NAME}" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  CreateShortcut "$SMPROGRAMS\${SM_Folder}\${UNINSTALL_LNK_NAME}" "$INSTDIR\${UNINSTALL_EXE}"
SectionEnd

Section "Desktop shortcut" Shortcuts_Desktop
  CreateShortCut "$DESKTOP\${LNK_NAME}" "$INSTDIR\${PRODUCT_EXECUTABLE}"
SectionEnd

Section "Main files" InstSec
  SectionIn RO
  SetShellVarContext all

  SetOutPath "$INSTDIR"

  Call CleanLegacyInstall

  ;--- WebView2 Runtime ---
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 != ""
    Goto webview_done
  ${EndIf}

  SetDetailsPrint both
  DetailPrint "Installing: WebView2 Runtime"
  SetDetailsPrint listonly

  InitPluginsDir
  CreateDirectory "$pluginsdir\webview2bootstrapper"
  SetOutPath "$pluginsdir\webview2bootstrapper"
  File "MicrosoftEdgeWebview2Setup.exe"
  ExecWait '"$pluginsdir\webview2bootstrapper\MicrosoftEdgeWebview2Setup.exe" /silent /install'

  SetOutPath "$INSTDIR"
  webview_done:

  ;--- Extract 7z archive ---
  DetailPrint "Extracting application files..."
  SetDetailsPrint listonly
  File "${INSTALLER_7Z}"
  SetCompress auto
  Nsis7z::ExtractWithDetails "$INSTDIR\TcNo-Acc-Switcher.7z" "Decompressing %s..."
  Delete "$OUTDIR\TcNo-Acc-Switcher.7z"
  File "/oname=OPEN_SOURCE_LICENSES.txt" "${OPEN_SOURCE_LICENSES_TXT}"

  ;Store installation folder
  WriteRegStr "${REG_ROOT}" "${REG_APP_PATH}" "" $INSTDIR

  ;Create uninstaller
  WriteUninstaller "$INSTDIR\${UNINSTALL_EXE}"
  WriteRegStr HKLM "${UNINST_PATH}" "DisplayName" "TcNo Account Switcher"
  WriteRegStr HKLM "${UNINST_PATH}" "DisplayVersion" "${DISPLAY_VERSION}"
  WriteRegStr HKLM "${UNINST_PATH}" "UninstallString" "$INSTDIR\${UNINSTALL_EXE}"
  WriteRegStr HKLM "${UNINST_PATH}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_PATH}" "Publisher" "${COMP_NAME}"
  WriteRegStr HKLM "${UNINST_PATH}" "HelpLink" "${WEB_SITE}"
  WriteRegStr HKLM "${UNINST_PATH}" "URLInfoAbout" "${WEB_SITE}"
  WriteRegStr HKLM "${UNINST_PATH}" "DisplayIcon" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  WriteRegDWORD HKLM "${UNINST_PATH}" "NoModify" "1"
  WriteRegDWORD HKLM "${UNINST_PATH}" "NoRepair" "1"

  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKLM "${UNINST_PATH}" "EstimatedSize" "$0"

  ;Create protocol
  WriteRegStr HKCR "tcno" "URL Protocol" ""
  WriteRegStr HKCR "tcno\Shell\Open\Command\" "" `"$INSTDIR\${PRODUCT_EXECUTABLE}" "%1"`

  Call WriteInstallerOptions
SectionEnd

;--------------------------------
;Descriptions

  LangString DESC_InstSec ${LANG_ENGLISH} "All the program files"
  LangString DESC_Shortcuts_StartMenu ${LANG_ENGLISH} "Launch & Uninstall shortcuts, placed into your Start Menu."
  LangString DESC_Shortcuts_Desktop ${LANG_ENGLISH} "Shortcut to launch the program, placed onto your Desktop."

  !insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
    !insertmacro MUI_DESCRIPTION_TEXT ${InstSec} $(DESC_InstSec)
    !insertmacro MUI_DESCRIPTION_TEXT ${Shortcuts_StartMenu} $(DESC_Shortcuts_StartMenu)
    !insertmacro MUI_DESCRIPTION_TEXT ${Shortcuts_Desktop} $(DESC_Shortcuts_Desktop)
  !insertmacro MUI_FUNCTION_DESCRIPTION_END

;--------------------------------
;Uninstaller Section

Section "Uninstall"
  SetShellVarContext all

  RMDir /r "$INSTDIR"
  RMDir /r "$AppData\${SM_Folder}"

  ;Remove start shortcuts
  RMDIR /r "$SMPROGRAMS\${SM_Folder}"
  ;Remove desktop shortcuts
  Delete "$DESKTOP\${LNK_NAME}"
  ;Remove uninstaller entry
  DeleteRegKey /ifempty "${REG_ROOT}" "${REG_APP_PATH}"
  DeleteRegKey HKLM "${UNINST_PATH}"
  ;Remove Protocol entry
  DeleteRegKey HKCR "tcno"
SectionEnd

; Inno Setup script for the Windows desktop app.
;
; Build (on Windows, after producing dist\app\localcomm-desktop.exe):
;   ISCC.exe localcomm.iss /DMyAppVersion=0.2.0
;
; The installer is per-user (no admin prompt) and installs under
; %LOCALAPPDATA%\Programs\Localcomm.

#ifndef MyAppVersion
  #define MyAppVersion "0.2.0"
#endif
#ifndef MyAppExe
  #define MyAppExe "..\dist\app\localcomm-desktop.exe"
#endif

[Setup]
AppId={{7E4D0F8C-2C1E-4B6E-9D0A-3C7F5A1B2D64}
AppName=Localcomm
AppVersion={#MyAppVersion}
AppVerName=Localcomm {#MyAppVersion}
AppPublisher=Localcomm
AppPublisherURL=https://github.com/Ando-lm/localcomm
AppSupportURL=https://github.com/Ando-lm/localcomm
AppUpdatesURL=https://github.com/Ando-lm/localcomm/releases
DefaultDirName={localappdata}\Programs\Localcomm
DefaultGroupName=Localcomm
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
OutputDir=..\dist
OutputBaseFilename=Localcomm-Setup-{#MyAppVersion}-windows-amd64
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
RestartApplications=no
UninstallDisplayName=Localcomm
UninstallDisplayIcon={app}\localcomm-desktop.exe
LicenseFile=..\LICENSE

[Languages]
Name: "italian"; MessagesFile: "compiler:Languages\Italian.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#MyAppExe}"; DestDir: "{app}"; DestName: "localcomm-desktop.exe"; Flags: ignoreversion
Source: "..\README.md"; DestDir: "{app}"; DestName: "README.md"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; DestName: "LICENSE"; Flags: ignoreversion

[Icons]
Name: "{group}\Localcomm"; Filename: "{app}\localcomm-desktop.exe"
Name: "{group}\{cm:UninstallProgram,Localcomm}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\Localcomm"; Filename: "{app}\localcomm-desktop.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\localcomm-desktop.exe"; Description: "{cm:LaunchProgram,Localcomm}"; Flags: nowait postinstall skipifsilent

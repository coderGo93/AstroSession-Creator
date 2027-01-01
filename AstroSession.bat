@echo off
rem Opens AstroSession, updating it first if there is a new release.
rem Put this file next to your AstroPhotography folder (or in the folder that holds
rem your object folders) and double-click it.
setlocal
chcp 65001 >nul
cd /d "%~dp0"
set "RELEASES=https://github.com/coderGo93/AstroSession-Creator/releases"
rem One folder per system, so that a drive can be used on several.
set "DIR=.astrosession\Windows"
set "APP=%DIR%\AstroSession.exe"
set "VERSION=%DIR%\version"
set "LATEST="
set "INSTALLED="

rem The "latest" page redirects to .../tag/<version>. Empty without internet.
for /f "delims=" %%u in ('curl.exe -s -o NUL -m 10 -w "%%{redirect_url}" "%RELEASES%/latest"') do set "LATEST=%%~nxu"
if exist "%VERSION%" set /p INSTALLED=<"%VERSION%"
if not exist "%APP%" set "INSTALLED="

if "%LATEST%"=="" (
  echo Could not check for updates; using the installed version.
) else if not "%LATEST%"=="%INSTALLED%" (
  call :download
)

if not exist "%APP%" (
  echo AstroSession is not installed yet. Connect to the internet and try again.
  pause
  exit /b 1
)
rem It looks for your objects here. The dot keeps the quotes right in "D:\".
start "" "%APP%" "%CD%\."
exit /b

:download
echo Downloading AstroSession %LATEST%...
if not exist "%DIR%" mkdir "%DIR%"
curl.exe -fL --progress-bar --connect-timeout 10 -o "%APP%.new" "%RELEASES%/download/%LATEST%/AstroSession_windows_x64.exe"
if errorlevel 1 (
  echo The download failed; using the installed version.
  exit /b
)
move /y "%APP%.new" "%APP%" >nul
if errorlevel 1 exit /b
>"%VERSION%" echo %LATEST%
exit /b

@echo off
rem Opens AstroSession, updating it and this file first if there is a new release.
rem Put this file next to your AstroPhotography folder (or in the folder that holds
rem your object folders) and double-click it.
setlocal
chcp 65001 >nul
set "SELF=%~f0"
cd /d "%~dp0"
set "RELEASES=https://github.com/coderGo93/AstroSession-Creator/releases"
rem One folder per system, so that a drive can be used on several.
set "DIR=.astrosession\Windows"
set "APP=%DIR%\AstroSession.exe"
set "VERSION=%DIR%\version"
set "LAUNCHER=%DIR%\launcher"
set "NEW=%DIR%\launcher.new"
set "LATEST="
set "INSTALLED="
set "UPDATED="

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
if exist "%LAUNCHER%" set /p UPDATED=<"%LAUNCHER%"
if exist "%NEW%" del "%NEW%"
rem Not in a copy of the code.
if not "%LATEST%"=="" if not "%LATEST%"=="%UPDATED%" if not exist ".git" call :launcher
if exist "%VERSION%" set /p INSTALLED=<"%VERSION%"
echo AstroSession %INSTALLED%
rem It looks for your objects here. The dot keeps the quotes right in "D:\".
start "" "%APP%" "%CD%\."
rem Windows reads this file while it runs, so nothing may be read after replacing
rem it: these lines are read together.
if exist "%NEW%" (
  move /y "%NEW%" "%SELF%" >nul && >"%LAUNCHER%" echo %LATEST%
  exit /b
)
exit /b

:launcher
curl.exe -fsL -m 20 -o "%NEW%" "%RELEASES%/download/%LATEST%/AstroSession.bat"
if errorlevel 1 goto :discard
findstr /b /c:"@echo off" "%NEW%" >nul
if errorlevel 1 goto :discard
exit /b

:discard
if exist "%NEW%" del "%NEW%"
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

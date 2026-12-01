@echo off
setlocal
cd /d "%~dp0"

set "GO_BIN=go"
where go >nul 2>nul
if errorlevel 1 (
  if exist "C:\Program Files\Go\bin\go.exe" (
    set "GO_BIN=C:\Program Files\Go\bin\go.exe"
  ) else (
    echo Go compiler not found in PATH. Please install Go first.
    pause
    exit /b 1
  )
)

echo Building Go backend (incremental)...
"%GO_BIN%" build -o clash-speedtest.exe .
if errorlevel 1 (
  if exist "clash-speedtest.exe" (
    echo [Warn] Rebuild failed ^(possibly running old instance^); launching existing clash-speedtest.exe...
  ) else (
    pause
    exit /b 1
  )
)

set "ELECTRON_EXE=%~dp0electron\node_modules\electron\dist\electron.exe"
set "APP_DIR=%~dp0electron"

if not exist "%ELECTRON_EXE%" (
  echo Electron runtime not found. Please run "npm install" in "%APP_DIR%".
  pause
  exit /b 1
)

start "" "%ELECTRON_EXE%" "%APP_DIR%"
exit /b 0

@echo off
setlocal
cd /d "%~dp0"
powershell.exe -NoProfile -File "%~dp0scripts\restart-api.ps1"
if errorlevel 1 (
    echo Restart API gagal. Periksa keterangan di atas.
    pause
    exit /b 1
)
echo API baru siap. Muat ulang dashboard.
pause

@echo off
setlocal
cd /d "%~dp0"
if not exist "node_modules\@11ty\eleventy\package.json" (
    call npm ci
    if errorlevel 1 goto :failed
)
call npm run start:all
if errorlevel 1 goto :failed
exit /b 0

:failed
echo [Pibot] Periksa pesan di atas. Pastikan Go dan Node.js tersedia.
pause
exit /b 1

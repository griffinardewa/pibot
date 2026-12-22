@echo off
setlocal
cd /d "%~dp0\.."

echo ==========================================
echo   Pibot.id — Owner Panel (Standalone)
echo ==========================================
echo.

where go >nul 2>&1
if errorlevel 1 (
    echo [ERROR] Go compiler tidak ditemukan di PATH.
    pause
    exit /b 1
)

echo [1/3] Build frontend Owner Svelte...
where npm >nul 2>&1
if errorlevel 1 (
    echo [ERROR] npm tidak ditemukan.
    exit /b 1
)
pushd "Owner\web"
if not exist "node_modules" call npm ci
if errorlevel 1 (
    popd
    exit /b 1
)
call npm run build
if errorlevel 1 (
    popd
    exit /b 1
)
popd

if not exist "Owner\.runtime" mkdir "Owner\.runtime"

echo [2/3] Build Owner\api ke Owner\.runtime\pibot-owner.exe...
go build -o "Owner\.runtime\pibot-owner.exe" ./Owner/api/cmd
if errorlevel 1 (
    echo [ERROR] Gagal build pibot-owner.exe.
    pause
    exit /b 1
)

echo [3/3] Menjalankan Owner Panel di http://127.0.0.1:3003 (terpisah dari Pibot)...
"Owner\.runtime\pibot-owner.exe"

@echo off
setlocal
cd /d "%~dp0"

echo ==========================================
echo   Pibot.id Low-RAM Launcher (No Node.js)
echo ==========================================
echo.

if not exist "Website\.runtime\pibot-wa.exe" (
    echo [ERROR] Binary belum dibuild. Jalankan build-all.bat terlebih dahulu.
    exit /b 1
)
if not exist "Website\dist\index.html" (
    echo [ERROR] Website\dist belum ada. Jalankan build-all.bat terlebih dahulu.
    exit /b 1
)

echo [1/2] Menutup proses Pibot lama...
for %%P in (pibot-api.exe pibot-telegram.exe pibot-wa.exe pibot-owner.exe) do (
    taskkill /F /IM "%%P" >nul 2>&1
)

echo [2/2] Menjalankan 4 layanan Go mode hemat RAM...
set GOGC=50

rem Website + API digabung di pibot-api (tanpa proses Node.js/Fastify)
start "pibot-api" /B cmd /c "set GOMEMLIMIT=48MiB&& set API_ADDR=127.0.0.1:5175&& set API_CORS_ORIGIN=http://127.0.0.1:5175&& set WEB_STATIC_DIR=Website\dist&& Website\.runtime\pibot-api.exe"
start "pibot-telegram" /B cmd /c "set GOMEMLIMIT=48MiB&& Website\.runtime\pibot-telegram.exe"
start "pibot-wa" /B cmd /c "set GOMEMLIMIT=100MiB&& set WA_CONTROL_DB_CONNS=2&& set WA_SIGNAL_DB_CONNS=2&& set WA_MEDIA_WORKERS=1&& set WA_DOWNLOAD_WORKERS=2&& Website\.runtime\pibot-wa.exe"
start "pibot-owner" /B cmd /c "set GOMEMLIMIT=48MiB&& Owner\.runtime\pibot-owner.exe"

echo.
echo Website  : http://127.0.0.1:5175/
echo Dashboard: http://127.0.0.1:5175/dashboard.html
echo Owner    : http://127.0.0.1:3003/
echo Health   : http://127.0.0.1:5175/api/system/health
echo.

@echo off
setlocal
cd /d "%~dp0"

echo ==========================================
echo   Menjalankan Pibot.id (Tanpa Docker)
echo ==========================================
echo.
echo [Info] Pastikan Docker (PostgreSQL ^& Redis) sudah dijalankan manual.
echo [1/2] Menutup proses lama agar tidak dobel...
for %%P in (pibot-api.exe pibot-telegram.exe pibot-wa.exe pibot-owner.exe) do (
    taskkill /F /IM "%%P" >nul 2>&1
)

echo [2/2] Build ^& jalankan semua layanan (.exe + Website)...
cd /d "%~dp0Website"
call start-all.bat

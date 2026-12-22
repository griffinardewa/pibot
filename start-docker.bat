@echo off
setlocal
cd /d "%~dp0"
docker compose --env-file .env.local up -d
if errorlevel 1 (
    echo [ERROR] Pastikan Docker Desktop sudah berjalan!
    pause
    exit /b 1
)
docker compose --env-file .env.local ps

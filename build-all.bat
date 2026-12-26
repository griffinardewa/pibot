@echo off
setlocal
cd /d "%~dp0"

echo ==========================================
echo   Build & Test Pibot.id
echo ==========================================
echo.

where go >nul 2>&1
if errorlevel 1 (
    echo [ERROR] Go compiler tidak ditemukan di PATH.
    pause
    exit /b 1
)

echo [1/3] Menjalankan Go unit tests...
go test ./Owner/api/... ./shared/... ./Website/api/... ./Whatsapp/... ./Telegram/...
if errorlevel 1 (
    echo [ERROR] Sebagian unit test Go gagal.
    pause
    exit /b 1
)

echo [2/3] Membangun binary Go ke Website\.runtime...
if not exist "Website\.runtime" mkdir "Website\.runtime"
go build -trimpath -ldflags="-s -w" -o "Website\.runtime\pibot-api.exe" ./Website/api/cmd
if errorlevel 1 (
    echo [ERROR] Gagal build pibot-api.exe. Pastikan proses lama sudah ditutup.
    pause
    exit /b 1
)
go build -trimpath -ldflags="-s -w" -o "Website\.runtime\pibot-telegram.exe" ./Telegram/cmd
if errorlevel 1 (
    echo [ERROR] Gagal build pibot-telegram.exe. Pastikan proses lama sudah ditutup.
    pause
    exit /b 1
)
go build -trimpath -ldflags="-s -w" -o "Website\.runtime\pibot-wa.exe" ./Whatsapp/cmd/bot
if errorlevel 1 (
    echo [ERROR] Gagal build pibot-wa.exe. Pastikan proses lama sudah ditutup.
    pause
    exit /b 1
)

if not exist "Owner\.runtime" mkdir "Owner\.runtime"
go build -trimpath -ldflags="-s -w" -o "Owner\.runtime\pibot-owner.exe" ./Owner/api/cmd
if errorlevel 1 (
    echo [ERROR] Gagal build Owner API.
    exit /b 1
)

echo [3/3] Membangun frontend Owner dan Website...
pushd "Owner\web"
call npm run build
if errorlevel 1 (
    popd
    exit /b 1
)
popd
pushd "%~dp0Website"
call npm run build
if errorlevel 1 (
    popd
    echo [ERROR] Gagal build frontend Website.
    pause
    exit /b 1
)
popd

echo.
echo [SUKSES] Semua komponen Pibot.id berhasil diuji dan di-build!
pause

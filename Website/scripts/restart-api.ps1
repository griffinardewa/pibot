param([switch]$CheckOnly)
$ErrorActionPreference = 'Stop'
$site = Split-Path -Parent $PSScriptRoot
$root = Split-Path -Parent $site
$runtime = Join-Path $site '.runtime'
Set-Location -LiteralPath $root

function Get-PibotApiProcess {
    $listener = @(Get-NetTCPConnection -LocalAddress '127.0.0.1' -LocalPort 3000 -State Listen -ErrorAction SilentlyContinue)
    if ($listener.Count -ne 1) { throw 'API lokal pada port 3000 tidak ditemukan.' }
    $api = Get-Process -Id $listener[0].OwningProcess
    $allowed = @('pibot-api.exe', 'update\pibot-api.exe', 'alternate\pibot-api.exe') |
        ForEach-Object { Join-Path $runtime $_ }
    if ($api.Path -notin $allowed) { throw 'Port 3000 bukan milik API Website.' }
    return $api
}

function Start-PibotApi([string]$Binary) {
    $log = Join-Path $runtime ('api-' + (Get-Date -Format 'yyyyMMdd-HHmmss-fff') + '.log')
    $process = Start-Process -FilePath $Binary -WorkingDirectory $root -WindowStyle Hidden -RedirectStandardError $log -PassThru
    for ($i = 0; $i -lt 30; $i++) {
        Start-Sleep -Seconds 1
        if ($process.HasExited) { return $false }
        try {
            $ready = Invoke-RestMethod 'http://127.0.0.1:3000/readyz' -TimeoutSec 3
            if ($ready.status -eq 'ok' -and (Get-PibotApiProcess).Id -eq $process.Id) { return $true }
        } catch { continue }
    }
    throw "API belum siap. Lihat $log"
}

$old = Get-PibotApiProcess
$previous = $old.Path
$slot = if ($previous -eq (Join-Path $runtime 'update\pibot-api.exe')) { 'alternate' } else { 'update' }
$directory = Join-Path $runtime $slot
New-Item -ItemType Directory -Force -Path $directory | Out-Null
$target = Join-Path $directory 'pibot-api.exe'
Write-Host 'Memeriksa API dan membangun versi baru...'
go build -o $target ./Website/api/cmd
if ($LASTEXITCODE -ne 0) { throw 'Build gagal. API lama tetap aktif.' }
if ((Get-PibotApiProcess).Id -ne $old.Id -or $old.HasExited) { throw 'Proses API berubah.' }
if ($CheckOnly) { Write-Host 'Build siap. Tidak ada proses yang dihentikan.'; exit 0 }

Write-Host 'Memulai ulang API Website pada port 3000...'
Stop-Process -InputObject $old
if (-not $old.WaitForExit(10000)) { throw 'API lama belum berhenti.' }
try {
    $started = Start-PibotApi $target
} catch [System.ComponentModel.Win32Exception] {
    $started = $false
}
if (-not $started) {
    if (Start-PibotApi $previous) { throw 'Versi baru gagal dimulai. API lama dipulihkan.' }
    throw 'Kedua versi API gagal dimulai. Periksa log .runtime.'
}
Set-Location -LiteralPath $site
node scripts/health.mjs
if ($LASTEXITCODE -ne 0) { throw 'API aktif. Periksa kembali status layanan bot.' }

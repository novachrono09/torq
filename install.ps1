# torq Windows PowerShell installer - https://github.com/novachrono09/torq
$ErrorActionPreference = "Stop"

Write-Host ""
Write-Host "  _______ ____  _____   ____ " -ForegroundColor Cyan
Write-Host " |__   __/ __ \|  __ \ / __ \" -ForegroundColor Cyan
Write-Host "    | | | |  | | |__) | |  | |" -ForegroundColor Cyan
Write-Host "    | | | |  | |  _  /| |  | |" -ForegroundColor Cyan
Write-Host "    | | | |__| | | \ \| |__| |" -ForegroundColor Cyan
Write-Host "    |_|  \____/|_|  \_\\___\_\" -ForegroundColor Cyan
Write-Host ""
Write-Host "Installing torq - Standalone Go Media Engine" -ForegroundColor White

$archRaw = $env:PROCESSOR_ARCHITECTURE
switch ($archRaw) {
    "ARM64" { $arch = "arm64" }
    default { $arch = "amd64" }
}

Write-Host "[1/4] Detected Platform: windows/$arch" -ForegroundColor Cyan

Write-Host "[2/4] Checking download engine (aria2c)..." -ForegroundColor Cyan
if (-not (Get-Command aria2c -ErrorAction SilentlyContinue)) {
    if (Get-Command winget -ErrorAction SilentlyContinue) {
        Write-Host "Installing aria2 via winget..." -ForegroundColor Yellow
        winget install --id aria2.aria2 -e --accept-package-agreements --accept-source-agreements
    } elseif (Get-Command scoop -ErrorAction SilentlyContinue) {
        Write-Host "Installing aria2 via scoop..." -ForegroundColor Yellow
        scoop install aria2
    } else {
        Write-Host "Notice: aria2c not found. Install it via 'winget install aria2.aria2' or 'scoop install aria2'." -ForegroundColor Yellow
    }
} else {
    Write-Host "       aria2c is ready." -ForegroundColor Green
}

$binDir = Join-Path $env:LOCALAPPDATA "torq\bin"
New-Item -ItemType Directory -Force -Path $binDir | Out-Null
$target = Join-Path $binDir "torq.exe"

Write-Host "[3/4] Downloading standalone binary to $target..." -ForegroundColor Cyan
$downloadUrl = "https://github.com/novachrono09/torq/releases/latest/download/torq-windows-$arch.exe"
Invoke-WebRequest -Uri $downloadUrl -OutFile $target -UseBasicParsing

Write-Host "[4/4] Updating User PATH..." -ForegroundColor Cyan
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not $userPath) { $userPath = "" }
if ($userPath -notlike "*$binDir*") {
    $newPath = if ($userPath) { "$userPath;$binDir" } else { $binDir }
    [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
    $env:Path = "$env:Path;$binDir"
    Write-Host "       Added $binDir to User PATH (restart terminal if command is not found)." -ForegroundColor Yellow
} else {
    Write-Host "       $binDir is already in PATH." -ForegroundColor Green
}

$ver = & $target -v 2>$null
if (-not $ver) { $ver = "torq" }
Write-Host ""
Write-Host "Successfully installed $ver!" -ForegroundColor Green
Write-Host "Try: torq `"Interstellar`"" -ForegroundColor Cyan

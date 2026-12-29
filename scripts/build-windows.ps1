$ErrorActionPreference = "Stop"
$projectRoot = Split-Path -Parent $PSScriptRoot
Set-Location $projectRoot
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw "Go was not found. Install Go from https://go.dev/doc/install and reopen PowerShell."
}
New-Item -ItemType Directory -Force -Path "bin" | Out-Null
$previousGOOS = $env:GOOS
$previousGOARCH = $env:GOARCH
$previousCGO = $env:CGO_ENABLED
try {
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $env:CGO_ENABLED = "0"
    go build -buildvcs=false -trimpath -ldflags "-s -w" -o "bin/weather-windows-amd64.exe" .
    if ($LASTEXITCODE -ne 0) { throw "Go build failed." }
    Write-Host "Built bin/weather-windows-amd64.exe. Start it with start-windows.bat."
}
finally {
    $env:GOOS = $previousGOOS
    $env:GOARCH = $previousGOARCH
    $env:CGO_ENABLED = $previousCGO
}

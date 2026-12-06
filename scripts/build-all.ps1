$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

# Pure Go: no cgo, so any host can build every target. No GitHub Actions.
$env:CGO_ENABLED = '0'

# Stale screenshots and preview assets from earlier runs must not leak into
# the release directory. build-wix.ps1 keeps its .wixpdb under packaging/wix/obj.
if (Test-Path build) {
    Get-ChildItem build -File -Filter '*.png' -ErrorAction SilentlyContinue | Remove-Item -Force
}

Write-Host '== go tool mygo build (windows/amd64, darwin/universal, linux/amd64) ==' -ForegroundColor Cyan
go tool mygo build -skip-installer -max-size 20 -platform windows/amd64,darwin/universal,linux/amd64
if ($LASTEXITCODE -ne 0) { throw 'cross-platform build failed' }

Write-Host '== WiX MSI (Windows) ==' -ForegroundColor Cyan
& (Join-Path $PSScriptRoot 'build-wix.ps1') -SkipAppBuild
if ($LASTEXITCODE -ne 0) { throw 'WiX MSI build failed' }

Write-Host '== artifacts ==' -ForegroundColor Cyan
Get-ChildItem -Recurse build -File |
    Select-Object FullName, @{Name = 'MB'; Expression = { [math]::Round($_.Length / 1MB, 1) } } |
    Format-Table -AutoSize

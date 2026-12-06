$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

# Pure Go: no cgo, so any host can build every target. No GitHub Actions.
$env:CGO_ENABLED = '0'

Write-Host '== go tool mygo build (windows/amd64, darwin/universal, linux/amd64) ==' -ForegroundColor Cyan
go tool mygo build -platform windows/amd64,darwin/universal,linux/amd64
if ($LASTEXITCODE -ne 0) { throw 'cross-platform build failed' }

Write-Host '== artifacts ==' -ForegroundColor Cyan
Get-ChildItem -Recurse build -File |
    Select-Object FullName, @{Name = 'MB'; Expression = { [math]::Round($_.Length / 1MB, 1) } } |
    Format-Table -AutoSize

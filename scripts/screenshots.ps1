$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

$env:CGO_ENABLED = '0'
$env:TESTMASTER_SHOT = '1'

go test -count=1 -run 'TestScreenshot|TestADBScreenshot' ./...
if ($LASTEXITCODE -ne 0) { throw 'screenshot tests failed' }

New-Item -ItemType Directory -Force docs | Out-Null
Copy-Item build/preview.png docs/preview.png -Force
Copy-Item build/preview-adb.png docs/preview-adb.png -Force
Copy-Item build/preview-adb-elements.png docs/preview-adb-elements.png -Force

Write-Host 'Updated docs/preview*.png' -ForegroundColor Green

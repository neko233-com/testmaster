$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

$env:CGO_ENABLED = '0'

Write-Host '== gofmt ==' -ForegroundColor Cyan
$files = Get-ChildItem -Recurse -Filter *.go |
    Where-Object { $_.FullName -notmatch '\\(build|dist|\.mygo|node_modules)\\' } |
    ForEach-Object { $_.FullName }
$unformatted = & gofmt -l @files
if ($unformatted) {
    Write-Host $unformatted
    throw 'gofmt found unformatted Go files'
}

Write-Host '== go test ==' -ForegroundColor Cyan
go test -count=1 ./...
if ($LASTEXITCODE -ne 0) { throw 'go test failed' }

Write-Host '== mygo vet ==' -ForegroundColor Cyan
go tool mygo vet
if ($LASTEXITCODE -ne 0) { throw 'mygo vet failed' }

Write-Host '== mygo build ==' -ForegroundColor Cyan
go tool mygo build -skip-installer -max-size 20
if ($LASTEXITCODE -ne 0) { throw 'mygo build failed' }

Write-Host 'OK - test, vet and build passed' -ForegroundColor Green

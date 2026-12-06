param(
    [string]$Version = '',
    [string]$SourceDir = '',
    [switch]$SkipAppBuild
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not $Version) {
    $Version = (Get-Content (Join-Path $root 'mygo.json') -Raw | ConvertFrom-Json).version
}
if (-not $SourceDir) {
    $SourceDir = Join-Path $root 'build\windows-amd64'
}

$exe = Join-Path $SourceDir 'TestMaster Studio.exe'
if (-not (Test-Path $exe)) {
    if ($SkipAppBuild) { throw "missing $exe" }
    Write-Host '== mygo build (windows/amd64, no NSIS) ==' -ForegroundColor Cyan
    $env:CGO_ENABLED = '0'
    go tool mygo build -skip-installer -platform windows/amd64
    if ($LASTEXITCODE -ne 0) { throw 'mygo build failed' }
}
if (-not (Test-Path $exe)) { throw "missing $exe" }

# Cache WiX 3.14 binaries outside the repo; never commit the toolchain.
$wixRoot = Join-Path $env:LOCALAPPDATA 'TestMaster\wix314'
$candle = Join-Path $wixRoot 'candle.exe'
$light = Join-Path $wixRoot 'light.exe'
if (-not (Test-Path $candle) -or -not (Test-Path $light)) {
    $zip = Join-Path $env:TEMP 'wix314-binaries.zip'
    Write-Host '== fetch WiX 3.14 (one-time cache) ==' -ForegroundColor Cyan
    Invoke-WebRequest -Uri 'https://github.com/wixtoolset/wix3/releases/download/wix3141rtm/wix314-binaries.zip' -OutFile $zip -UseBasicParsing
    New-Item -ItemType Directory -Force -Path $wixRoot | Out-Null
    Expand-Archive -Path $zip -DestinationPath $wixRoot -Force
    Remove-Item $zip -Force
}
if (-not (Test-Path $candle) -or -not (Test-Path $light)) { throw 'WiX candle/light not found' }
$wixUI = Join-Path $wixRoot 'WixUIExtension.dll'
if (-not (Test-Path $wixUI)) { throw 'WiX WixUIExtension.dll not found' }

$objDir = Join-Path $root 'packaging\wix\obj'
New-Item -ItemType Directory -Force -Path $objDir | Out-Null
$wxs = Join-Path $root 'packaging\wix\TestMaster.wxs'
$wixobj = Join-Path $objDir 'TestMaster.wixobj'
$wixpdb = Join-Path $objDir 'TestMaster.wixpdb'
$msi = Join-Path $SourceDir ("testmaster-studio-{0}-amd64.msi" -f $Version)

Write-Host ("== WiX MSI {0} ==" -f $Version) -ForegroundColor Cyan
& $candle -nologo -arch x64 "-dVersion=$Version" "-dSourceDir=$SourceDir" "-dProjectDir=$root" -out $wixobj $wxs
if ($LASTEXITCODE -ne 0) { throw 'candle failed' }
if (Test-Path $msi) { Remove-Item $msi -Force }
Get-ChildItem $SourceDir -Filter '*.wixpdb' -File -ErrorAction SilentlyContinue | Remove-Item -Force
& $light -nologo -sice:ICE61 -sice:ICE91 -ext WixUIExtension -pdbout $wixpdb -out $msi $wixobj
if ($LASTEXITCODE -ne 0) { throw 'light failed' }

# NSIS is intentionally not shipped. Remove any stale setup from older builds.
Get-ChildItem $SourceDir -Filter '*-setup-*.exe' -File -ErrorAction SilentlyContinue | Remove-Item -Force

$exeMB = [math]::Round((Get-Item $exe).Length / 1MB, 2)
$msiMB = [math]::Round((Get-Item $msi).Length / 1MB, 2)
Write-Host ("OK  exe={0} MB  msi={1} MB  {2}" -f $exeMB, $msiMB, $msi) -ForegroundColor Green
Write-Output $msi

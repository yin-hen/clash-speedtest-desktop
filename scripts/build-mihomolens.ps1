#Requires -Version 7.0
[CmdletBinding()]
param(
  [switch]$SkipInstall,
  [switch]$SkipFrontendBuild,
  [string]$OutputDirectory = (Join-Path $PSScriptRoot '..\dist')
)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
if (-not $IsWindows) { throw 'Build the Windows desktop application on Windows.' }
$repo = Split-Path -Parent $PSScriptRoot
$version = (Get-Content -LiteralPath (Join-Path $repo 'frontend\package.json') -Raw | ConvertFrom-Json).version
if ($version -notmatch '^\d+\.\d+\.\d+(-[a-zA-Z0-9.-]+)?$') { throw 'Unexpected desktop version' }
$dest = (New-Item -ItemType Directory -Force -Path $OutputDirectory).FullName
$packageName = "MihomoLens-$version-windows-amd64"
$package = (New-Item -ItemType Directory -Force -Path (Join-Path $dest $packageName)).FullName
$zip = Join-Path $dest "$packageName.zip"
$exe = Join-Path $package 'MihomoLens.exe'
$beforeArch = $env:GOARCH
Push-Location $repo
try {
  $env:GOARCH = 'amd64'
  if (-not $SkipFrontendBuild) {
    if (-not $SkipInstall) { npm --prefix frontend ci --no-audit --no-fund }
    npm --prefix frontend run check
    npm --prefix frontend test
    npm --prefix frontend run build
  }
  if (-not (Test-Path -LiteralPath 'frontend\dist\index.html')) { throw 'Missing frontend assets' }
  go -C desktop run ./cmd/appicon
  go -C desktop build -trimpath -tags 'desktop,production' -ldflags '-s -w -H windowsgui' -o $exe .
  Copy-Item -LiteralPath 'LICENSE' -Destination $package -Force
  Copy-Item -LiteralPath 'docs\MihomoLens.md' -Destination $package -Force
  $files = @($exe, (Join-Path $package 'LICENSE'), (Join-Path $package 'MihomoLens.md'))
  Compress-Archive -LiteralPath $files -DestinationPath $zip -Force
  Get-Item -LiteralPath $files[0],$zip | Select-Object FullName,Length
  Get-FileHash -LiteralPath $zip -Algorithm SHA256
} finally {
  $env:GOARCH = $beforeArch
  Pop-Location
}

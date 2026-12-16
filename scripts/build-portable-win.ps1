param(
  [string]$Version = "",
  [string]$OutDir = "",
  [switch]$SkipZip
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($Version)) {
  $PkgPath = Join-Path $RepoRoot "electron\package.json"
  if (Test-Path $PkgPath) {
    $Pkg = Get-Content $PkgPath -Raw | ConvertFrom-Json
    if ($Pkg.version) {
      $Version = "$($Pkg.version)-portable"
    }
  }
  if ([string]::IsNullOrWhiteSpace($Version)) {
    $Version = "1.1.0-portable"
  }
}
if ([string]::IsNullOrWhiteSpace($OutDir)) {
  $OutDir = Join-Path $RepoRoot "dist"
}

$GoExe = if (Get-Command go -ErrorAction SilentlyContinue) { "go" } else { "C:\Program Files\Go\bin\go.exe" }
if (-not (Test-Path $GoExe) -and $GoExe -ne "go") {
  throw "Go compiler not found. Install Go or add go.exe to PATH."
}

$ElectronDist = Join-Path $RepoRoot "electron\node_modules\electron\dist"
if (-not (Test-Path (Join-Path $ElectronDist "electron.exe"))) {
  throw "Electron runtime not found at $ElectronDist. Run 'npm install' in electron/ first."
}

$PackageName = "Clash-Speedtest-Desktop-win-x64-portable"
$TargetDir = Join-Path $OutDir $PackageName
$ZipPath = Join-Path $OutDir "$PackageName.zip"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
if (Test-Path $TargetDir) {
  Remove-Item $TargetDir -Recurse -Force
}
New-Item -ItemType Directory -Force -Path $TargetDir | Out-Null

Write-Host "1/4 Copying Electron Windows x64 runtime..."
Copy-Item -Path (Join-Path $ElectronDist "*") -Destination $TargetDir -Recurse -Force

$ExeSrc = Join-Path $TargetDir "electron.exe"
$ExeDst = Join-Path $TargetDir "Clash-Speedtest-Desktop.exe"
Move-Item -Path $ExeSrc -Destination $ExeDst -Force

$DefaultAsar = Join-Path $TargetDir "resources\default_app.asar"
if (Test-Path $DefaultAsar) {
  Remove-Item $DefaultAsar -Force
}

Write-Host "2/4 Copying desktop renderer and main process files..."
$AppDst = Join-Path $TargetDir "resources\app"
New-Item -ItemType Directory -Force -Path $AppDst | Out-Null
foreach ($item in @("package.json", "main.js", "preload.js", "profiles.cjs", "renderer")) {
  Copy-Item -Path (Join-Path $RepoRoot "electron\$item") -Destination $AppDst -Recurse -Force
}

Write-Host "3/4 Building optimized clash-speedtest.exe backend..."
$Commit = "unknown"
try {
  $gitOut = & git -C $RepoRoot rev-parse --short HEAD 2>$null
  if ($LASTEXITCODE -eq 0 -and $gitOut) {
    $Commit = $gitOut.Trim()
  }
} catch {}

$BackendDst = Join-Path $TargetDir "resources\clash-speedtest.exe"
Push-Location $RepoRoot
try {
  & $GoExe build -tags=with_gvisor -ldflags="-s -w -X main.version=$Version -X main.commit=$Commit" -o $BackendDst .
  if ($LASTEXITCODE -ne 0) {
    throw "go build failed with exit code $LASTEXITCODE"
  }
} finally {
  Pop-Location
}

# Create PORTABLE marker file so userData (encrypted prefs & history) stays inside ./data
New-Item -ItemType File -Path (Join-Path $TargetDir "PORTABLE") -Force | Out-Null
Copy-Item -Path (Join-Path $RepoRoot "LICENSE") -Destination (Join-Path $TargetDir "LICENSE") -Force

$ReadmeTxt = @"
Clash Speedtest Desktop - Windows x64 免安装便携版 ($Version)

使用方法：
1. 双击 Clash-Speedtest-Desktop.exe 即可直接启动（无需安装 Go 或 Node.js）。
2. 所有配置、加密订阅记录与本地历史保存在同目录的 data\ 文件夹中，删除整个文件夹即可彻底卸载。
3. 命令行版内核位于 resources\clash-speedtest.exe，可在终端直接调用（例如 resources\clash-speedtest.exe -h）。

开源协议：GPL-3.0（详见 LICENSE）
"@
[System.IO.File]::WriteAllText((Join-Path $TargetDir "README.txt"), $ReadmeTxt, [System.Text.UTF8Encoding]::new($false))

if (-not $SkipZip) {
  Write-Host "4/4 Creating ZIP archive $ZipPath..."
  if (Test-Path $ZipPath) {
    Remove-Item $ZipPath -Force
  }
  Compress-Archive -Path $TargetDir -DestinationPath $ZipPath -CompressionLevel Optimal
  $ZipInfo = Get-Item $ZipPath
  Write-Host "PORTABLE_ZIP=$ZipPath ($([Math]::Round($ZipInfo.Length / 1MB, 2)) MB)"
}

Write-Host "PORTABLE_DIR=$TargetDir"

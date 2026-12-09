param(
    [switch]$SkipDesktop,
    [switch]$SkipCrossLinux
)

$ErrorActionPreference = "Stop"
$Root = Resolve-Path (Join-Path $PSScriptRoot "..")
Set-Location $Root

$Version = "v0.1.0"
if (Test-Path "$Root\VERSION") {
    $Version = (Get-Content "$Root\VERSION" -Raw).Trim()
}
$LdFlags = "-s -w -X mofrp/pkg/version.Version=$Version"

Write-Host "==> [1/4] Building React Web Console ($Version, embedded into mofrp-master)..." -ForegroundColor Cyan
npm run build:web
if ($LASTEXITCODE -ne 0) { throw "Web build failed" }

New-Item -ItemType Directory -Force -Path "$Root\bin" | Out-Null

Write-Host "==> [2/4] Building Windows amd64 Go binaries ($Version)..." -ForegroundColor Cyan
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -trimpath -ldflags="$LdFlags" -o "$Root\bin\mofrp-master.exe" ./cmd/master
go build -trimpath -ldflags="$LdFlags" -o "$Root\bin\mofrp-node.exe" ./cmd/node
go build -trimpath -ldflags="$LdFlags" -o "$Root\bin\mofrp-client.exe" ./cmd/client
if ($LASTEXITCODE -ne 0) { throw "Windows Go build failed" }

if (-not $SkipCrossLinux) {
    Write-Host "==> [3/4] Cross-compiling Linux amd64 & arm64 Go binaries (CGO_ENABLED=0)..." -ForegroundColor Cyan
    foreach ($arch in @("amd64", "arm64")) {
        $env:GOOS = "linux"
        $env:GOARCH = $arch
        $outDir = "$Root\bin\linux-$arch"
        New-Item -ItemType Directory -Force -Path $outDir | Out-Null
        go build -trimpath -ldflags="$LdFlags" -o "$outDir\mofrp-master" ./cmd/master
        go build -trimpath -ldflags="$LdFlags" -o "$outDir\mofrp-node" ./cmd/node
        go build -trimpath -ldflags="$LdFlags" -o "$outDir\mofrp-client" ./cmd/client
        if ($LASTEXITCODE -ne 0) { throw "Linux $arch Go build failed" }
    }
}

Remove-Item Env:GOOS -ErrorAction SilentlyContinue
Remove-Item Env:GOARCH -ErrorAction SilentlyContinue

if (-not $SkipDesktop) {
    Write-Host "==> [4/4] Syncing desktop version, staging Sidecar & building Tauri v2 app..." -ForegroundColor Cyan
    node "$Root\scripts\sync-version.mjs"
    if ($LASTEXITCODE -ne 0) { throw "Version sync failed" }
    $binDir = "$Root\apps\desktop\src-tauri\binaries"
    New-Item -ItemType Directory -Force -Path $binDir | Out-Null
    Copy-Item -Force "$Root\bin\mofrp-client.exe" "$binDir\mofrp-client-x86_64-pc-windows-msvc.exe"
    npm --workspace @mofrp/desktop run tauri build
    if ($LASTEXITCODE -ne 0) { throw "Tauri desktop build failed" }
}

Write-Host "==> Build completed successfully ($Version)! Outputs in $Root\bin" -ForegroundColor Green

# 在 WSL2 里运行 Go 构建与测试（Windows 侧入口）
#
# 用法：
#   .\scripts\wsl.ps1 build
#   .\scripts\wsl.ps1 test
#   .\scripts\wsl.ps1 integration
#   .\scripts\wsl.ps1 "go test ./internal/meta -v"
#
param(
    [Parameter(Position = 0)]
    [string]$Command = "build"
)

$ErrorActionPreference = "Stop"

$distro = if ($env:OSSFS_GO_WSL_DISTRO) { $env:OSSFS_GO_WSL_DISTRO } else { "Ubuntu-24.04" }
$repo = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
# Translate E:\my\ossfs-go -> /mnt/e/my/ossfs-go
$wslRepo = "/mnt/" + $repo.Substring(0, 1).ToLower() + ($repo.Substring(2) -replace '\\', '/')
$modCache = "/mnt/" + $env:GOPATH.Substring(0, 1).ToLower() + ($env:GOPATH.Substring(2) -replace '\\', '/') + "/pkg/mod"

switch ($Command) {
    "build"       { $inner = "go build ./..." }
    "test"        { $inner = "go test ./internal/..." }
    "integration" { $inner = "go test ./internal/fusefs -run TestMountReadOnly -v" }
    "vet"         { $inner = "go vet ./..." }
    default       { $inner = $Command }
}

$script = "cd '$wslRepo' && export GOMODCACHE='$modCache' GOFLAGS=-mod=mod && $inner"
wsl -d $distro -- bash -lc $script
exit $LASTEXITCODE

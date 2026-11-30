param(
    [switch]$Test,
    [string]$GoExe,
    [string]$Output = 'asq.exe',
    [string]$Version = '',
    [string]$Arch = 'amd64'
)

$ErrorActionPreference = 'Stop'
$repoDir = $PSScriptRoot

if (-not $GoExe -and $env:ASQ_GO_BIN) {
    $GoExe = $env:ASQ_GO_BIN
}
if (-not $GoExe) {
    $cmd = Get-Command go -ErrorAction SilentlyContinue
    if ($cmd) {
        $GoExe = $cmd.Source
    }
}
if (-not $GoExe -or -not (Test-Path -LiteralPath $GoExe)) {
    throw '未找到 Go 编译器。请安装 Go 1.22+ 并加入 PATH，或通过 -GoExe / $env:ASQ_GO_BIN 指定 go.exe 路径。'
}

$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = $Arch

$sysoPath = Join-Path $repoDir ("cmd\asq\rsrc_windows_{0}.syso" -f $Arch)

Push-Location $repoDir
try {
    if ($Test) {
        & $GoExe test -v ./...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }

    $genArgs = @('run', './tools/genversioninfo', '-arch', $Arch, '-out', $sysoPath)
    if ($Version) {
        $genArgs += @('-version', $Version)
    }
    & $GoExe @genArgs
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    $outExe = if ([System.IO.Path]::IsPathRooted($Output)) { $Output } else { Join-Path $repoDir $Output }
    & $GoExe build -trimpath -ldflags '-s -w' -o $outExe ./cmd/asq
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    $fi = Get-Item -LiteralPath $outExe
    Write-Output ("BUILD OK: {0} ({1:N2} MB, FileVersion={2}, ProductVersion={3})" -f $fi.FullName, ($fi.Length / 1MB), $fi.VersionInfo.FileVersion, $fi.VersionInfo.ProductVersion)
} finally {
    if (Test-Path -LiteralPath $sysoPath) {
        Remove-Item -LiteralPath $sysoPath -Force -ErrorAction SilentlyContinue
    }
    Pop-Location
}

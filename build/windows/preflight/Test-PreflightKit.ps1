#requires -Version 7.0
# 制作机回归。仅在临时副本中模拟损坏，不启动 Viewer，不需要管理员权限。
[CmdletBinding()]
param([Parameter(Mandatory)][string]$ViewerPath)
$ErrorActionPreference = 'Stop'
$temp = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$work = Join-Path $temp ('R01 预检-' + [guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $work
$zip = & (Join-Path $PSScriptRoot 'New-PreflightKit.ps1') -ViewerPath $ViewerPath -Revision 'abcdef0' -OutputDirectory $work
$unpacked = Join-Path $work '独立 副本'
[IO.Compression.ZipFile]::ExtractToDirectory($zip.Path, $unpacked)
$package = Join-Path $unpacked 'Insight-Viewer-M0-05-x64'
$scenePath = Join-Path $package 'data/中文预检/scenes/r01/scene.1.json'
$doc = Get-Content -LiteralPath $scenePath -Raw | ConvertFrom-Json
$meta = Get-Content -LiteralPath (Join-Path (Split-Path $scenePath) 'meta.json') -Raw | ConvertFrom-Json
if ($meta.id -ne 'r01' -or $meta.revision -ne 1 -or $doc.revision -ne $meta.revision -or $doc.twins.Count -ne 2) {
    throw '预检场景不完整或修订不一致'
}
if ((Get-Content -Raw -LiteralPath (Join-Path $package 'app/config.yaml')).Trim() -ne "dataRoot: '../data/中文预检'") {
    throw '未隔离共享目录或配置编码异常'
}
if ((Get-ChildItem -LiteralPath $package -File -Recurse -Force).Count -ne 10) { throw '预检包文件集合异常' }

function Invoke-PreflightTest([bool]$Intact) {
    $before = @(Get-ChildItem -LiteralPath $package -Filter 'R01-*.json').Name
    $output = & powershell.exe -NoProfile -NonInteractive -File (Join-Path $package 'Check.ps1') -Context Development
    $rc = $LASTEXITCODE
    $new = @(Get-ChildItem -LiteralPath $package -Filter 'R01-*.json' | Where-Object { $_.Name -notin $before })
    if ($new.Count -ne 1) { throw "报告数量异常 (exit $rc) $output" }
    $record = Get-Content -LiteralPath $new[0].FullName -Encoding utf8 -Raw | ConvertFrom-Json
    if ($record.Context -ne 'Development' -or $record.PackageFilesMatch -ne $Intact -or $record.Manual -notmatch '待人工') {
        throw "记录与输入不符 $output"
    }
    if ($Intact) {
        $expected = if ($record.Issues.Count) { 1 } else { 0 }
        if ($rc -ne $expected -or -not $record.Environment.DataWritable) { throw "数据读写检测异常 $output" }
        if (Get-ChildItem -LiteralPath $package -Recurse -Force -Filter '.preflight-*.tmp') { throw '有残留探针' }
    } elseif ($rc -ne 2 -or $null -ne $record.Environment -or $record.Issues.Count -eq 0) {
        throw "损坏副本未在环境采集前拦截 $output"
    }
    return $record
}

$null = Invoke-PreflightTest $true
Add-Content -LiteralPath (Join-Path $package 'R01.txt') -Value '复测'
$null = Invoke-PreflightTest $true
Add-Content -LiteralPath $scenePath -Value ' '
$changed = Invoke-PreflightTest $false
if (-not ($changed.Issues -match 'scene\.1\.json')) { throw '未定位摘要异常' }
[IO.File]::Move($scenePath, "$scenePath.missing")
$missing = Invoke-PreflightTest $false
if (-not ($missing.Issues -match 'scene\.1\.json')) { throw '未定位缺失文件' }
Set-Content -LiteralPath (Join-Path $package 'manifest.json') -Value '{'
$null = Invoke-PreflightTest $false
if ((Get-ChildItem -LiteralPath $package -Filter 'R01-*.json').Count -ne 5) { throw '未保留历次报告' }
$testDir = Get-Item -LiteralPath $work
if ($testDir.FullName -eq $work -and $testDir.Name -match '^R01 预检-[0-9a-f]{32}$' -and
    $testDir.Parent.FullName -eq $temp.TrimEnd('\') -and -not ($testDir.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
    Remove-Item -LiteralPath $testDir.FullName -Recurse -Force
}
'已验证中文路径、重复采集、填写现场记录、文件篡改、缺件、损坏清单和历史记录。'

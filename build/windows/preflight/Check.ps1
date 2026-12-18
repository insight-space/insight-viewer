#requires -Version 5.1
[CmdletBinding()]
param([ValidateSet('Development','Target')][string]$Context = 'Target')
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$issues = @()
$manifest = $null
try {
    $manifest = Get-Content -LiteralPath (Join-Path $root 'manifest.json') -Raw -Encoding UTF8 | ConvertFrom-Json
    if ($manifest.Architecture -ne 'amd64' -or $manifest.Revision -notmatch '^[a-f0-9]{7,40}$' -or
        -not $manifest.Files) { throw '清单格式错误' }
} catch {
    $manifest = $null
    $issues += 'manifest.json 缺失、无法读取或格式错误。'
}
$required = @(
    '01-Check.cmd','Check.ps1','Collect-Environment.ps1','README.txt',
    'app/config.yaml','app/Viewer.exe',
    'data/中文预检/scenes/r01/meta.json','data/中文预检/scenes/r01/scene.1.json'
)
# 只按固定的相对路径检查，清单不决定要读取或执行的路径。
foreach ($name in $required) {
    if (-not $manifest) { break }
    $file = Join-Path $root $name
    try {
        $actual = (Get-FileHash -LiteralPath $file -Algorithm SHA256 -ErrorAction Stop).Hash
        if (-not $actual -or $actual -ne $manifest.Files.$name) { $issues += "摘要不符 $name" }
    } catch {
        $issues += "缺少或无法读取 $name"
    }
}
$packageOK = $issues.Count -eq 0
$environment = $null
if ($packageOK) {
    $environment = & (Join-Path $root 'Collect-Environment.ps1') -KitRoot $root -Context $Context
    $issues += @($environment.Issues)
    $arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    if ($arch -ne 'AMD64') { $issues += '此预检包为 x64，需核对目标机架构。' }
    if ($environment.Windows.Version -and ([version]$environment.Windows.Version).Major -lt 10) {
        $issues += '系统版本低于当前安装脚本要求的 Windows 10。'
    }
} else {
    Write-Warning '文件校验失败，未执行采集脚本。请使用完整的原始压缩包重新解压。'
}

$now = Get-Date
$report = [ordered]@{
    RecordedAt = $now.ToString('o')
    Context = $Context
    Revision = $manifest.Revision
    PackageFilesMatch = $packageOK
    ExpectedViewerSHA256 = $manifest.Files.'app/Viewer.exe'
    Environment = $environment
    Issues = $issues
    Manual = '待人工。请在 R01.txt 记录独立设备、断网、普通账户、三次冷启动、全屏恢复及安装情况。'
}
$filename = 'R01-{0}-{1}-{2}.json' -f $Context, $now.ToString('yyyyMMdd-HHmmss-fff'), ([guid]::NewGuid().ToString('N').Substring(0,6))
$report | ConvertTo-Json -Depth 8 | Out-File -LiteralPath (Join-Path $root $filename) -Encoding utf8 -NoClobber
Write-Host "已生成 $filename"
if ($environment) {
    Write-Host "WebView2 已检出 $($environment.WebView2.Detected)    数据目录可写 $($environment.DataWritable)"
}
foreach ($issue in $issues) { Write-Host "  - $issue" -ForegroundColor Yellow }
Write-Host $report.Manual
if (-not $packageOK) { exit 2 }
if ($issues.Count -gt 0) { exit 1 }
exit 0

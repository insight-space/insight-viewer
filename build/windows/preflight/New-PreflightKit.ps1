#requires -Version 7.0
# 制作机使用。传入已完成生产构建的 Windows x64 Viewer 和对应提交号。
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$ViewerPath,
    [Parameter(Mandatory)][ValidatePattern('^[a-fA-F0-9]{7,40}$')][string]$Revision,
    [Parameter(Mandatory)][string]$OutputDirectory
)
$ErrorActionPreference = 'Stop'
$viewer = Get-Item -LiteralPath $ViewerPath
$reader = [IO.BinaryReader]::new($viewer.OpenRead())
try {
    if ($reader.ReadUInt16() -ne 0x5A4D) { throw '需要 Windows 程序' }
    $reader.BaseStream.Position = 0x3C
    $reader.BaseStream.Position = $reader.ReadUInt32()
    if ($reader.ReadUInt32() -ne 0x4550 -or $reader.ReadUInt16() -ne 0x8664) {
        throw '需要 Windows x64 Viewer'
    }
} finally { $reader.Dispose() }

$parent = Get-Item -LiteralPath $OutputDirectory
$root = Join-Path $parent.FullName 'Insight-Viewer-M0-05-x64'
$archive = "$root.zip"
if ((Test-Path -LiteralPath $root) -or (Test-Path -LiteralPath $archive)) {
    throw '输出已存在，请选用新的输出目录，保留原预检记录。'
}
$null = New-Item -ItemType Directory -Path $root
$scenePath = 'data/中文预检/scenes/r01'
foreach ($dir in 'app', 'data/中文预检/models', $scenePath) {
    $null = [IO.Directory]::CreateDirectory((Join-Path $root $dir))
}
Copy-Item -LiteralPath $viewer.FullName -Destination (Join-Path $root 'app/Viewer.exe')
# Go 读取的配置和场景使用无 BOM 的 UTF-8。路径相对 app/config.yaml。
Set-Content -LiteralPath (Join-Path $root 'app/config.yaml') -Encoding utf8NoBOM -Value "dataRoot: '../data/中文预检'"
$scene = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'scene.json') -Encoding utf8 -Raw
$doc = $scene | ConvertFrom-Json
$meta = [ordered]@{id='r01'; name=$doc.project; revision=$doc.revision; twinCount=$doc.twins.Count}
$meta | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $root "$scenePath/meta.json") -Encoding utf8NoBOM
Set-Content -LiteralPath (Join-Path $root "$scenePath/scene.$($doc.revision).json") -Value $scene -Encoding utf8NoBOM
# Windows PowerShell 5.1 需要 BOM 才能可靠读取中文脚本。
foreach ($name in '01-Check.cmd','Check.ps1','Collect-Environment.ps1','README.txt','R01.txt') {
    $encoding = if ($name.EndsWith('.cmd')) { 'ascii' } else { 'utf8BOM' }
    $content = Get-Content -LiteralPath (Join-Path $PSScriptRoot $name) -Raw -Encoding utf8
    Set-Content -LiteralPath (Join-Path $root $name) -Encoding $encoding -NoNewline -Value ($content -replace '\r?\n', "`r`n")
}
$files = [ordered]@{}
foreach ($item in Get-ChildItem -LiteralPath $root -Recurse -File) {
    # 现场填写的记录会变化。
    if ($item.Name -eq 'R01.txt') { continue }
    $key = [IO.Path]::GetRelativePath($root, $item.FullName).Replace('\','/')
    $files[$key] = (Get-FileHash -LiteralPath $item.FullName -Algorithm SHA256).Hash
}
[ordered]@{ Revision=$Revision; Architecture='amd64'; Files=$files } |
    ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $root 'manifest.json') -Encoding utf8NoBOM
[IO.Compression.ZipFile]::CreateFromDirectory($root, $archive, [IO.Compression.CompressionLevel]::Optimal, $true)
Get-FileHash -LiteralPath $archive -Algorithm SHA256

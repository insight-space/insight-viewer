[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$KitRoot,
    [ValidateSet('Development', 'Target')][string]$Context = 'Target'
)

$ErrorActionPreference = 'Stop'
$issues = [Collections.Generic.List[string]]::new()

function Get-LocalHardware([string]$Class, [string[]]$Properties) {
    try {
        $rows = Get-CimInstance -ClassName $Class -Property $Properties -OperationTimeoutSec 5
        if ($rows) { return $rows }
    } catch { } # 不输出可能带有机器名或路径的原始异常。
    $issues.Add("$Class 未测，请手工核对。")
}

function Read-RegistryValue([Microsoft.Win32.RegistryHive]$Hive, [string]$Path, [string]$Name) {
    $view = if ([Environment]::Is64BitOperatingSystem) { 'Registry64' } else { 'Registry32' }
    $base = [Microsoft.Win32.RegistryKey]::OpenBaseKey($Hive, $view)
    try {
        $key = $base.OpenSubKey($Path)
        if ($key) {
            try { return $key.GetValue($Name, $null, 'DoNotExpandEnvironmentNames') }
            finally { $key.Dispose() }
        }
    } finally { $base.Dispose() }
}

function Get-WebViewVersion([string]$Hive) {
    $path = 'Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
    if ($Hive -eq 'LocalMachine' -and [Environment]::Is64BitOperatingSystem) {
        $path = "WOW6432Node\$path"
    }
    try {
        $version = (Read-RegistryValue $Hive "Software\$path" 'pv') -as [version]
        if ($version -gt [version]'0.0.0.0') { return $version.ToString() }
    } catch {
        $issues.Add("WebView2 $Hive 注册表未测。")
    }
    return $null
}

function Assert-DataDirectory([string]$Path) {
    $attributes = [IO.File]::GetAttributes($Path)
    if (($attributes -band [IO.FileAttributes]::ReparsePoint) -or
        -not ($attributes -band [IO.FileAttributes]::Directory)) { throw '目录不安全' }
}

function Test-DataWritable {
    try {
        if ($KitRoot -notmatch '^[a-z]:[\\/]') { throw '需要本地绝对路径' }
        $root = [IO.Path]::GetFullPath([IO.Path]::Combine($KitRoot, 'data\中文预检'))
        $dir = [IO.Path]::GetPathRoot($root)
        if ([IO.DriveInfo]::new($dir).DriveType -notin 'Fixed', 'Removable', 'Ram') {
            throw '需要本地磁盘'
        }
        # 从盘符向下检查，不能经父目录的链接访问其他位置。
        foreach ($part in $root.Substring($dir.Length).Split('\')) {
            $dir = [IO.Path]::Combine($dir, $part)
            Assert-DataDirectory $dir
        }
        Assert-DataDirectory ([IO.Path]::Combine($dir, 'models'))
        Assert-DataDirectory ([IO.Path]::Combine($dir, 'scenes'))
    } catch {
        $issues.Add('本地数据目录缺失、不可访问或含重解析点，未测试写入。')
        return $false
    }

    $ok = $true
    foreach ($relative in 'data\中文预检', 'data\中文预检\models', 'data\中文预检\scenes') {
        try {
            $probe = [IO.Path]::Combine($KitRoot, $relative, ".preflight-$([guid]::NewGuid()).tmp")
            # 独占新文件，关闭句柄时只删除本次创建的文件。
            $file = [IO.FileStream]::new(
                $probe, [IO.FileMode]::CreateNew, [IO.FileAccess]::ReadWrite,
                [IO.FileShare]::None, 4096, [IO.FileOptions]::DeleteOnClose
            )
            try {
                $file.WriteByte(0x56)
                $file.Flush()
                $file.Position = 0
                if ($file.ReadByte() -ne 0x56) { throw '读回不一致' }
            } finally { $file.Dispose() }
        } catch {
            $issues.Add("$relative 临时文件读写或清理失败。")
            $ok = $false
        }
    }
    return $ok
}

$windows = [pscustomobject]@{
    Caption = $null; Version = $null; Build = $null; Architecture = $null; LastBootTime = $null
}
$memory = [pscustomobject]@{ TotalGiB = $null; FreeGiB = $null }
$os = Get-LocalHardware Win32_OperatingSystem @(
    'Caption', 'Version', 'BuildNumber', 'OSArchitecture', 'LastBootUpTime',
    'TotalVisibleMemorySize', 'FreePhysicalMemory'
)
if ($os) {
    $windows.Caption = $os.Caption
    $windows.Version = $os.Version
    $windows.Build = $os.BuildNumber
    $windows.Architecture = $os.OSArchitecture
    if ($os.LastBootUpTime) { $windows.LastBootTime = $os.LastBootUpTime.ToString('o') }
    # CIM 返回系统可见内存和空闲内存，单位为 KiB。
    if ($os.TotalVisibleMemorySize) { $memory.TotalGiB = [math]::Round($os.TotalVisibleMemorySize / 1MB, 2) }
    if ($null -ne $os.FreePhysicalMemory) { $memory.FreeGiB = [math]::Round($os.FreePhysicalMemory / 1MB, 2) }
}
$cpu = @(foreach ($c in (Get-LocalHardware Win32_Processor Name,NumberOfCores,NumberOfLogicalProcessors)) {
    [pscustomobject]@{ Name = $c.Name; Cores = $c.NumberOfCores; LogicalProcessors = $c.NumberOfLogicalProcessors }
})
$videoFields = 'Name', 'DriverVersion', 'CurrentHorizontalResolution', 'CurrentVerticalResolution', 'CurrentRefreshRate'
$gpu = @(foreach ($g in (Get-LocalHardware Win32_VideoController $videoFields)) {
    [pscustomobject]@{
        Name = $g.Name
        DriverVersion = $g.DriverVersion
        Width = $g.CurrentHorizontalResolution
        Height = $g.CurrentVerticalResolution
        RefreshHz = $g.CurrentRefreshRate
    }
})
if (-not ($gpu | Where-Object { $_.Width -and $_.Height })) { $issues.Add('当前分辨率未测。') }

$machine = Get-WebViewVersion LocalMachine
$user = Get-WebViewVersion CurrentUser
$detected = [bool]($machine -or $user)
if (-not $detected) { $issues.Add('未检测到有效的 WebView2 Runtime 注册版本。') }

$elevated = $null
try {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    try {
        $principal = [Security.Principal.WindowsPrincipal]::new($identity)
        $elevated = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
    } finally { $identity.Dispose() }
} catch { $issues.Add('当前进程权限未测。') }
if ($elevated) { $issues.Add('当前进程具有管理员权限，需用普通账户复测。') }

# 仅提供系统级缩放和本机网卡状态线索，逐屏缩放与断网均需人工确认。
$scale = $null
try {
    $dpi = Read-RegistryValue CurrentUser 'Control Panel\Desktop\WindowMetrics' 'AppliedDPI'
    if ($dpi -gt 0) { $scale = [math]::Round($dpi * 100 / 96) }
} catch { }
if (-not $scale) { $issues.Add('系统缩放未测。') }
$network = $null
try { $network = [Net.NetworkInformation.NetworkInterface]::GetIsNetworkAvailable() }
catch { $issues.Add('本地网卡活动状态未测。') }

$writable = Test-DataWritable
[pscustomobject]@{
    Context = $Context
    Windows = $windows
    GPU = $gpu
    CPU = $cpu
    Memory = $memory
    WebView2 = [pscustomobject]@{ Machine = $machine; User = $user; Detected = $detected }
    Elevated = $elevated
    DataWritable = $writable
    SystemScalePercent = $scale
    NetworkAvailable = $network
    Issues = $issues.ToArray()
}

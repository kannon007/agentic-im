<#
.SYNOPSIS
    Parameterized Pebble snapshot backup and checksum-verified restore helper for AgenticIM.

.DESCRIPTION
    Creates timestamped snapshots of a Pebble data directory with a SHA-256 manifest
    (manifest.sha256), prunes older snapshots beyond -Retention, and supports -Restore
    with checksum verification prior to replacing the target Pebble directory.
    Skips the exclusive Pebble LOCK file during snapshot copy so hot backups remain safe.

.EXAMPLE
    pwsh ./scripts/backup_pebble.ps1 -SourceDir ./data/pebble -BackupRoot ./backups/pebble -Retention 7
    pwsh ./scripts/backup_pebble.ps1 -Restore -SnapshotDir ./backups/pebble/pebble-20261128-100000 -TargetDir ./data/pebble
#>
[CmdletBinding()]
param(
    [string]$SourceDir = $(if ($env:OPENIM_PEBBLE_DIR) { $env:OPENIM_PEBBLE_DIR } else { "./scratch/live_pebble" }),
    [string]$BackupRoot = $(if ($env:OPENIM_BACKUP_DIR) { $env:OPENIM_BACKUP_DIR } else { "./scratch/backups/pebble" }),
    [int]$Retention = 7,
    [switch]$Restore,
    [string]$SnapshotDir = "",
    [string]$TargetDir = ""
)

$ErrorActionPreference = "Stop"

function Get-SortedRelativeFiles([string]$RootDir) {
    $resolvedRoot = (Resolve-Path -LiteralPath $RootDir).Path
    $prefix = $resolvedRoot.TrimEnd('\', '/') + [System.IO.Path]::DirectorySeparatorChar
    Get-ChildItem -LiteralPath $resolvedRoot -Recurse -File |
        Where-Object { $_.Name -ne "LOCK" -and $_.Name -ne "manifest.sha256" } |
        Sort-Object FullName |
        ForEach-Object {
            $rel = if ($_.FullName.StartsWith($prefix, [System.StringComparison]::OrdinalIgnoreCase)) {
                $_.FullName.Substring($prefix.Length).Replace('\', '/')
            } else {
                $_.Name
            }
            [PSCustomObject]@{
                FullName = $_.FullName
                RelPath  = $rel
            }
        }
}

if ($Restore) {
    if ([string]::IsNullOrWhiteSpace($SnapshotDir)) {
        throw "Provide -SnapshotDir when running with -Restore."
    }
    if ([string]::IsNullOrWhiteSpace($TargetDir)) {
        $TargetDir = $SourceDir
    }
    if (-not (Test-Path -LiteralPath $SnapshotDir)) {
        throw "Snapshot directory not found: $SnapshotDir"
    }
    $manifestPath = Join-Path $SnapshotDir "manifest.sha256"
    if (-not (Test-Path -LiteralPath $manifestPath)) {
        throw "Checksum manifest missing: $manifestPath"
    }

    $resolvedSnap = (Resolve-Path -LiteralPath $SnapshotDir).Path
    $lines = Get-Content -LiteralPath $manifestPath | Where-Object { -not [string]::IsNullOrWhiteSpace($_) }
    foreach ($line in $lines) {
        if ($line -notmatch '^([0-9a-fA-F]{64})\s+\*?(.+)$') {
            throw "Malformed manifest line: $line"
        }
        $expectedHash = $Matches[1].ToLowerInvariant()
        $relPath = $Matches[2].Trim()
        $filePath = Join-Path $resolvedSnap ($relPath.Replace('/', [System.IO.Path]::DirectorySeparatorChar))
        if (-not (Test-Path -LiteralPath $filePath)) {
            throw "Missing file referenced by manifest: $relPath"
        }
        $actualHash = (Get-FileHash -LiteralPath $filePath -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actualHash -ne $expectedHash) {
            throw "SHA-256 mismatch for ${relPath}: expected=$expectedHash actual=$actualHash"
        }
    }

    New-Item -ItemType Directory -Force -Path $TargetDir | Out-Null
    $lockFile = Join-Path $TargetDir "LOCK"
    if (Test-Path -LiteralPath $lockFile) {
        Remove-Item -LiteralPath $lockFile -Force
    }
    Get-ChildItem -LiteralPath $TargetDir -Force | Remove-Item -Recurse -Force

    foreach ($entry in (Get-SortedRelativeFiles $resolvedSnap)) {
        $dest = Join-Path $TargetDir ($entry.RelPath.Replace('/', [System.IO.Path]::DirectorySeparatorChar))
        $destParent = Split-Path -Parent $dest
        if ($destParent) {
            New-Item -ItemType Directory -Force -Path $destParent | Out-Null
        }
        Copy-Item -LiteralPath $entry.FullName -Destination $dest -Force
    }
    Write-Output "RESTORE_OK target=$TargetDir files=$($lines.Count)"
    exit 0
}

if (-not (Test-Path -LiteralPath $SourceDir)) {
    throw "Source Pebble directory not found: $SourceDir"
}
if ($Retention -lt 1) {
    throw "Retention must be >= 1."
}

New-Item -ItemType Directory -Force -Path $BackupRoot | Out-Null
$timestamp = Get-Date -Format "yyyyMMdd-HHmmss"
$destDir = Join-Path $BackupRoot "pebble-$timestamp"
$suffix = 0
while (Test-Path -LiteralPath $destDir) {
    $suffix++
    $destDir = Join-Path $BackupRoot "pebble-$timestamp-$suffix"
}
New-Item -ItemType Directory -Force -Path $destDir | Out-Null

$files = @(Get-SortedRelativeFiles $SourceDir)
$manifestLines = New-Object System.Collections.Generic.List[string]
foreach ($entry in $files) {
    $dstFile = Join-Path $destDir ($entry.RelPath.Replace('/', [System.IO.Path]::DirectorySeparatorChar))
    $dstParent = Split-Path -Parent $dstFile
    if ($dstParent) {
        New-Item -ItemType Directory -Force -Path $dstParent | Out-Null
    }
    # Open with FileShare.ReadWrite|Delete so live Pebble files can be copied safely on Windows.
    $srcStream = [System.IO.File]::Open($entry.FullName, [System.IO.FileMode]::Open, [System.IO.FileAccess]::Read, [System.IO.FileShare]::ReadWrite -bor [System.IO.FileShare]::Delete)
    try {
        $dstStream = [System.IO.File]::Create($dstFile)
        try {
            $srcStream.CopyTo($dstStream)
        } finally {
            $dstStream.Dispose()
        }
    } finally {
        $srcStream.Dispose()
    }
    $hash = (Get-FileHash -LiteralPath $dstFile -Algorithm SHA256).Hash.ToLowerInvariant()
    $manifestLines.Add("$hash  $($entry.RelPath)")
}

$manifestOut = Join-Path $destDir "manifest.sha256"
[System.IO.File]::WriteAllLines($manifestOut, $manifestLines, [System.Text.UTF8Encoding]::new($false))

$snapshots = @(Get-ChildItem -LiteralPath $BackupRoot -Directory -Filter "pebble-*" | Sort-Object Name -Descending)
if ($snapshots.Count -gt $Retention) {
    $toDelete = $snapshots | Select-Object -Skip $Retention
    foreach ($old in $toDelete) {
        Remove-Item -LiteralPath $old.FullName -Recurse -Force
    }
}

Write-Output "BACKUP_OK snapshot=$destDir files=$($files.Count) retention=$Retention"

#Requires -Version 5.1
<#
.SYNOPSIS
    Downloads and installs ZeroBlocks for Windows (amd64 / arm64) with SHA-256 checksum verification.
.EXAMPLE
    irm https://raw.githubusercontent.com/ahmadmirzamasood/zeroblocks/main/deploy/install.ps1 | iex
.EXAMPLE
    .\install.ps1 -Version v1.0.0 -InstallDir "$env:LOCALAPPDATA\ZeroBlocks\bin"
#>

[CmdletBinding()]
param(
    [string]$Version = $env:ZEROBLOCKS_VERSION,
    [string]$InstallDir = $(if ($env:ZEROBLOCKS_INSTALL_DIR) { $env:ZEROBLOCKS_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "ZeroBlocks\bin" }),
    [switch]$NoPathUpdate
)

$ErrorActionPreference = "Stop"
$Repo = "ahmadmirzamasood/zeroblocks"

# Detect architecture
$ArchRaw = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) {
    $ArchRaw = $env:PROCESSOR_ARCHITEW6432
}

switch ($ArchRaw.ToUpperInvariant()) {
    "AMD64" { $Arch = "amd64" }
    "ARM64" { $Arch = "arm64" }
    default { throw "Unsupported architecture '$ArchRaw' (expected AMD64 or ARM64)." }
}

if (-not $Version) {
    Write-Host "Resolving latest ZeroBlocks release..."
    $Release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "zeroblocks-installer" }
    $Version = $Release.tag_name
    if (-not $Version) {
        throw "Failed to resolve latest release tag from GitHub."
    }
}

$VersionNoV = $Version.TrimStart("v")
$Archive = "zeroblocks_${VersionNoV}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Version"

$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("zeroblocks-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TempDir -Force | Out-Null

try {
    $ArchivePath = Join-Path $TempDir $Archive
    $ChecksumsPath = Join-Path $TempDir "checksums.txt"

    Write-Host "Downloading $Archive ($Version)..."
    Invoke-WebRequest -Uri "$BaseUrl/$Archive" -OutFile $ArchivePath -UseBasicParsing
    Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $ChecksumsPath -UseBasicParsing

    $ExpectedHash = $null
    foreach ($Line in (Get-Content -Path $ChecksumsPath)) {
        $Trimmed = $Line.Trim()
        if ($Trimmed -match '^([0-9a-fA-F]{64})\s+(.+)$') {
            if ($Matches[2].Trim() -eq $Archive) {
                $ExpectedHash = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }

    if (-not $ExpectedHash) {
        throw "Checksum entry for '$Archive' not found in checksums.txt."
    }

    $ActualHash = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($ActualHash -ne $ExpectedHash) {
        throw "SHA-256 checksum mismatch for $Archive.`n  expected: $ExpectedHash`n  actual:   $ActualHash"
    }
    Write-Host "SHA-256 checksum verified."

    $ExtractDir = Join-Path $TempDir "extract"
    Expand-Archive -Path $ArchivePath -DestinationPath $ExtractDir -Force

    $BinarySource = Join-Path $ExtractDir "zeroblocks.exe"
    if (-not (Test-Path $BinarySource)) {
        throw "zeroblocks.exe not found inside archive $Archive."
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $TargetPath = Join-Path $InstallDir "zeroblocks.exe"
    Copy-Item -Path $BinarySource -Destination $TargetPath -Force

    if (-not $NoPathUpdate) {
        $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
        $Entries = @()
        if ($UserPath) {
            $Entries = $UserPath -split ";" | Where-Object { $_ -ne "" }
        }
        if ($Entries -notcontains $InstallDir) {
            $NewPath = ($Entries + $InstallDir) -join ";"
            [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
            Write-Host "Added $InstallDir to your User PATH (restart your terminal to use 'zeroblocks')."
        }
    }

    Write-Host "Installed ZeroBlocks $Version to $TargetPath"
    & $TargetPath version
}
finally {
    if (Test-Path $TempDir) {
        Remove-Item -Path $TempDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}

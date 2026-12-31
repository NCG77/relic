Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {
    # Ignore on platforms where ServicePointManager is not applicable.
}

$Repo = "NCG77/relic"
$InstallDir = if ($env:RELIC_INSTALL_DIR) { $env:RELIC_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }
$Version = $env:RELIC_VERSION
$DownloadBaseUrl = $env:RELIC_DOWNLOAD_BASE_URL
$NoModifyPath = ($env:RELIC_NO_MODIFY_PATH -eq "1")

function Get-RelicArch {
    $rawArch = $null
    try {
        $rawArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
    } catch {
        $rawArch = $env:PROCESSOR_ARCHITECTURE
    }

    if (-not $rawArch) {
        throw "Unable to detect Windows architecture."
    }

    switch ($rawArch.ToUpperInvariant()) {
        "X64"   { return "amd64" }
        "AMD64" { return "amd64" }
        "ARM64" { return "arm64" }
        default { throw "Unsupported Windows architecture: $rawArch (supported: amd64, arm64)" }
    }
}

function Format-RelicVersion {
    param([Parameter(Mandatory = $true)][string]$RawVersion)

    $trimmed = $RawVersion.Trim()
    if (-not $trimmed.StartsWith("v")) {
        $trimmed = "v$trimmed"
    }

    if ($trimmed -eq "v" -or $trimmed -notmatch '^v[A-Za-z0-9._-]+$' -or $trimmed.Contains("..")) {
        throw "Invalid RELIC_VERSION '$trimmed'."
    }

    return $trimmed
}

function Resolve-LatestRelicVersion {
    $apiUrl = "https://api.github.com/repos/$Repo/releases/latest"
    try {
        $headers = @{
            "Accept"     = "application/vnd.github+json"
            "User-Agent" = "relic-installer"
        }
        $release = Invoke-RestMethod -Uri $apiUrl -Headers $headers -UseBasicParsing
        if ($release -and $release.tag_name) {
            return (Format-RelicVersion -RawVersion ([string]$release.tag_name))
        }
    } catch {
        throw "Failed to resolve latest Relic release from GitHub (network error or API rate limit). Set `$env:RELIC_VERSION = 'vX.Y.Z' to pin a release tag. Details: $($_.Exception.Message)"
    }

    throw "Failed to resolve latest Relic release tag from GitHub. Set `$env:RELIC_VERSION = 'vX.Y.Z' to pin a release tag."
}

function Get-ExpectedChecksum {
    param(
        [Parameter(Mandatory = $true)][string]$ChecksumsPath,
        [Parameter(Mandatory = $true)][string]$AssetName
    )

    foreach ($line in (Get-Content -Path $ChecksumsPath)) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
            if ($Matches[2] -eq $AssetName) {
                return $Matches[1].ToLowerInvariant()
            }
        }
    }

    return $null
}

function Add-ToUserPath {
    param([Parameter(Mandatory = $true)][string]$Directory)

    $normalizedTarget = $Directory.TrimEnd('\')
    $currentUserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $entries = @()
    if ($currentUserPath) {
        $entries = $currentUserPath -split ';' | Where-Object { $_ -and $_.Trim() -ne '' }
    }

    $alreadyPresent = $false
    foreach ($entry in $entries) {
        if ($entry.Trim().TrimEnd('\').Equals($normalizedTarget, [System.StringComparison]::OrdinalIgnoreCase)) {
            $alreadyPresent = $true
            break
        }
    }

    if (-not $alreadyPresent) {
        $newUserPath = if ($entries.Count -gt 0) { ($entries + $Directory) -join ';' } else { $Directory }
        [Environment]::SetEnvironmentVariable("Path", $newUserPath, "User")
        Write-Host "Added $Directory to your user PATH. Reopen your terminal if 'relic' is not immediately recognized."
    }

    $processEntries = ($env:Path -split ';') | Where-Object { $_ -and $_.Trim() -ne '' }
    $inProcessPath = $false
    foreach ($entry in $processEntries) {
        if ($entry.Trim().TrimEnd('\').Equals($normalizedTarget, [System.StringComparison]::OrdinalIgnoreCase)) {
            $inProcessPath = $true
            break
        }
    }
    if (-not $inProcessPath) {
        $env:Path = "$Directory;$env:Path"
    }
}

$arch = Get-RelicArch
$resolvedVersion = if ($Version) { Format-RelicVersion -RawVersion $Version } else { Resolve-LatestRelicVersion }
$assetName = "relic_${resolvedVersion}_windows_${arch}.exe"

$baseUrl = if ($DownloadBaseUrl) {
    $DownloadBaseUrl.TrimEnd('/')
} else {
    "https://github.com/$Repo/releases/download/$resolvedVersion"
}

$binaryUrl = "$baseUrl/$assetName"
$checksumsUrl = "$baseUrl/checksums.txt"

$tempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("relic-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $tempDir | Out-Null

try {
    $binaryPath = Join-Path $tempDir $assetName
    $checksumsPath = Join-Path $tempDir "checksums.txt"

    Write-Host "Downloading $assetName..."
    Invoke-WebRequest -Uri $binaryUrl -OutFile $binaryPath -UseBasicParsing

    Write-Host "Downloading checksums.txt..."
    Invoke-WebRequest -Uri $checksumsUrl -OutFile $checksumsPath -UseBasicParsing

    $expectedSha = Get-ExpectedChecksum -ChecksumsPath $checksumsPath -AssetName $assetName
    if (-not $expectedSha) {
        throw "No checksum entry found for $assetName in checksums.txt."
    }

    $actualSha = (Get-FileHash -Path $binaryPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actualSha -ne $expectedSha) {
        throw "SHA-256 mismatch for $assetName (expected $expectedSha, got $actualSha). Aborting installation."
    }

    Write-Host "Verified SHA-256 checksum for $assetName"

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $targetPath = Join-Path $InstallDir "relic.exe"
    Move-Item -Path $binaryPath -Destination $targetPath -Force

    Write-Host "Installed relic $resolvedVersion to $targetPath"

    if (-not $NoModifyPath) {
        Add-ToUserPath -Directory $InstallDir
    }
} finally {
    if (Test-Path -Path $tempDir) {
        Remove-Item -Path $tempDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}

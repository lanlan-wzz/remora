$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$Repo = 'lanlan-wzz/remora'
$InstallDir = if ($env:REMORA_INSTALL_DIR) { $env:REMORA_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'remora\bin' }

$rawArch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
switch ($rawArch) {
  'AMD64' { $Arch = 'amd64' }
  'ARM64' { $Arch = 'arm64' }
  default { throw "Unsupported architecture: $rawArch" }
}

if ($env:REMORA_VERSION) {
  $Tag = if ($env:REMORA_VERSION.StartsWith('v')) { $env:REMORA_VERSION } else { "v$($env:REMORA_VERSION)" }
} else {
  $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ 'User-Agent' = 'remora-installer' }
  $Tag = $release.tag_name
}

if (-not $Tag -or -not $Tag.StartsWith('v')) {
  throw "Failed to resolve release tag (got '$Tag')"
}
$Version = $Tag.Substring(1)

$Archive = "remora_${Version}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Tag"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("remora-install-" + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $TmpDir | Out-Null

try {
  Write-Host "Downloading Remora $Tag (windows/$Arch)..."
  $ArchivePath = Join-Path $TmpDir $Archive
  $ChecksumsPath = Join-Path $TmpDir 'checksums.txt'
  Invoke-WebRequest -Uri "$BaseUrl/$Archive" -OutFile $ArchivePath -UseBasicParsing
  Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $ChecksumsPath -UseBasicParsing

  $Expected = $null
  foreach ($line in Get-Content -Path $ChecksumsPath) {
    if ($line -match '^([0-9a-fA-F]{64})\s+\*?(.+)$' -and $Matches[2].Trim() -eq $Archive) {
      $Expected = $Matches[1].ToLowerInvariant()
      break
    }
  }
  if (-not $Expected) {
    throw "Checksum entry not found for $Archive"
  }

  $Actual = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($Expected -ne $Actual) {
    throw "Checksum mismatch for $Archive (expected $Expected, got $Actual)"
  }

  $ExtractDir = Join-Path $TmpDir 'extract'
  Expand-Archive -Path $ArchivePath -DestinationPath $ExtractDir -Force
  $SourceBin = Join-Path $ExtractDir 'remora.exe'
  if (-not (Test-Path $SourceBin)) {
    throw 'Extracted archive missing remora.exe'
  }

  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  $Dest = Join-Path $InstallDir 'remora.exe'
  try {
    Move-Item -Path $SourceBin -Destination $Dest -Force
  } catch {
    throw "Failed to replace $Dest. If the Remora background service is running, run 'remora stop' first and retry. ($($_.Exception.Message))"
  }

  $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  $Entries = if ($UserPath) { $UserPath -split ';' | Where-Object { $_ -ne '' } } else { @() }
  $NormalizedInstall = $InstallDir.TrimEnd('\')
  $HasEntry = $false
  foreach ($entry in $Entries) {
    if ($entry.TrimEnd('\').Equals($NormalizedInstall, [System.StringComparison]::OrdinalIgnoreCase)) {
      $HasEntry = $true
      break
    }
  }
  if (-not $HasEntry) {
    $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
    [Environment]::SetEnvironmentVariable('Path', $NewPath, 'User')
    if (-not (($env:Path -split ';') -contains $InstallDir)) {
      $env:Path = "$env:Path;$InstallDir"
    }
    Write-Host "Added $InstallDir to your User PATH (restart new terminals if needed)."
  }

  $VersionOutput = & $Dest --version
  Write-Host "Installed $VersionOutput to $Dest"
  Write-Host 'Next steps:'
  Write-Host '  First time: remora setup'
  Write-Host '  Upgrade:    remora setup --reload'
} finally {
  Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}

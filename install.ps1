$ErrorActionPreference = "Stop"

$Repo = if ($env:NEOASK_REPO) { $env:NEOASK_REPO } else { "hwasub/neoask" }
$Version = if ($env:NEOASK_VERSION) { $env:NEOASK_VERSION } else { "latest" }
$InstallDir = if ($env:INSTALL_DIR) { $env:INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Microsoft\WindowsApps" }

if ($env:PROCESSOR_ARCHITECTURE -notin @("AMD64", "x64")) {
  throw "Unsupported architecture: $env:PROCESSOR_ARCHITECTURE"
}

$Artifact = "neoask-windows-x64.exe"
$BaseUrl = "https://github.com/$Repo/releases"
$DownloadUrl = if ($Version -eq "latest") { "$BaseUrl/latest/download" } else { "$BaseUrl/download/$Version" }
$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ([System.Guid]::NewGuid().ToString())
New-Item -ItemType Directory -Path $TempDir | Out-Null
# Drawing the progress bar slows downloads down considerably in PowerShell 5.
$PreviousProgress = $ProgressPreference
$ProgressPreference = "SilentlyContinue"

try {
  $ChecksumPath = Join-Path $TempDir "checksums.txt"
  $BinaryPath = Join-Path $TempDir $Artifact
  Invoke-WebRequest -Uri "$DownloadUrl/checksums.txt" -OutFile $ChecksumPath
  # Releases before 0.6.1 have no compressed binaries.
  if (Get-Content $ChecksumPath | Where-Object { $_ -match "\s\s$([regex]::Escape("$Artifact.gz"))$" }) {
    Invoke-WebRequest -Uri "$DownloadUrl/$Artifact.gz" -OutFile "$BinaryPath.gz"
    $Compressed = [System.IO.File]::OpenRead("$BinaryPath.gz")
    try {
      $Gzip = New-Object System.IO.Compression.GZipStream($Compressed, [System.IO.Compression.CompressionMode]::Decompress)
      $Binary = [System.IO.File]::Create($BinaryPath)
      try { $Gzip.CopyTo($Binary) } finally { $Binary.Dispose() }
    } finally {
      $Compressed.Dispose()
    }
  } else {
    Invoke-WebRequest -Uri "$DownloadUrl/$Artifact" -OutFile $BinaryPath
  }

  $Expected = (Get-Content $ChecksumPath | Where-Object { $_ -match "\s\s$([regex]::Escape($Artifact))$" } | Select-Object -First 1) -split "\s+" | Select-Object -First 1
  if (-not $Expected) {
    throw "Checksum for $Artifact not found; refusing install."
  }

  $Actual = (Get-FileHash -Algorithm SHA256 $BinaryPath).Hash.ToLowerInvariant()
  if ($Actual -ne $Expected.ToLowerInvariant()) {
    throw "Checksum mismatch for $Artifact; refusing install."
  }

  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  Copy-Item $BinaryPath (Join-Path $InstallDir "neoask.exe") -Force
  Write-Output "Installed neoask to $(Join-Path $InstallDir 'neoask.exe')"
} finally {
  $ProgressPreference = $PreviousProgress
  Remove-Item $TempDir -Recurse -Force -ErrorAction SilentlyContinue
}

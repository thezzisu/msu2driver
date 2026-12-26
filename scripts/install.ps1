$ErrorActionPreference = "Stop"

$Repo = "thezzisu/msu2driver"
$BinName = "msu2driver.exe"
$InstallDir = if ($env:MSU2_INSTALL_DIR) { $env:MSU2_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\msu2driver" }

$Arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
  "X64" { "amd64" }
  default { throw "Unsupported Windows architecture: $_" }
}

$Version = $env:MSU2_VERSION
if (-not $Version) {
  $Rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "msu2driver-install" }
  $Version = $Rel.tag_name
}
$VerNoV = $Version.TrimStart("v")
$Asset = "msu2driver_${VerNoV}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Version"

$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("msu2driver-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $Tmp | Out-Null
try {
  $ZipPath = Join-Path $Tmp $Asset
  $SumPath = Join-Path $Tmp "checksums.txt"
  Write-Host "Downloading $Asset..."
  Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $ZipPath
  Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $SumPath

  $WantLine = Get-Content $SumPath | Where-Object { $_ -match "\s+\*?$([regex]::Escape($Asset))$" } | Select-Object -First 1
  if (-not $WantLine) { throw "Checksum entry not found for $Asset" }
  $Want = ($WantLine -split "\s+")[0].ToLowerInvariant()
  $Got = (Get-FileHash -Path $ZipPath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($Got -ne $Want) { throw "Checksum mismatch: got $Got, want $Want" }

  Expand-Archive -Path $ZipPath -DestinationPath $Tmp -Force
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  Copy-Item -Path (Join-Path $Tmp $BinName) -Destination (Join-Path $InstallDir $BinName) -Force
  Write-Host "Installed $BinName $Version to $InstallDir\$BinName"

  $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
  if ($UserPath -notlike "*$InstallDir*") {
    [Environment]::SetEnvironmentVariable("Path", ($UserPath.TrimEnd(";") + ";" + $InstallDir), "User")
    Write-Host "Added $InstallDir to user PATH (restart your terminal)."
  }
} finally {
  Remove-Item -Path $Tmp -Recurse -Force -ErrorAction SilentlyContinue
}

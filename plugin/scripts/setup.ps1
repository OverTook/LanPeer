# Installs or updates the lanpeer release that matches this plugin, then registers its service.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$repo = 'OverTook/LanPeer'
$tag = 'v' + (Get-Content -Raw "$PSScriptRoot\..\.claude-plugin\plugin.json" | ConvertFrom-Json).version
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$file = "lanpeer-windows-$arch.zip"

$tmp = Join-Path ([IO.Path]::GetTempPath()) ('lanpeer-' + [Guid]::NewGuid())
New-Item -ItemType Directory $tmp | Out-Null
try {
    Write-Output "Downloading $file $tag"
    if (Get-Command gh -ErrorAction SilentlyContinue) {
        gh release download $tag -R $repo -p $file -p SHA256SUMS -D $tmp
    }
    foreach ($f in $file, 'SHA256SUMS') {
        if (-not (Test-Path "$tmp\$f")) {
            Invoke-WebRequest -UseBasicParsing "https://github.com/$repo/releases/download/$tag/$f" -OutFile "$tmp\$f"
        }
    }
    $hash = (Get-FileHash -Algorithm SHA256 "$tmp\$file").Hash
    if (-not (Select-String -Path "$tmp\SHA256SUMS" -Pattern "^$hash\s+\*?$([regex]::Escape($file))$" -Quiet)) {
        throw "Checksum mismatch for $file."
    }
    Expand-Archive "$tmp\$file" $tmp

    $old = Get-Command lanpeer.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    $dir = if ($old) { Split-Path $old.Source } else { "$env:USERPROFILE\.local\bin" }
    New-Item -ItemType Directory -Force $dir | Out-Null
    # A running program cannot be overwritten, but it can be renamed.
    if (Test-Path "$dir\lanpeer.exe") { Move-Item -Force "$dir\lanpeer.exe" "$dir\lanpeer.old.exe" }
    Move-Item "$tmp\lanpeer.exe" "$dir\lanpeer.exe"
    Write-Output "Installed $dir\lanpeer.exe"
    & "$dir\lanpeer.exe" install
    if ($LASTEXITCODE) { exit $LASTEXITCODE }
    Remove-Item "$dir\lanpeer.old.exe" -ErrorAction SilentlyContinue
    if (($env:Path -split ';').TrimEnd('\') -notcontains $dir) {
        Write-Output "WARNING: $dir is not on PATH, so the hooks cannot run."
    }
} finally {
    Remove-Item -Recurse -Force $tmp
}

# Installs (or updates) prq on Windows: finds your CPU type, downloads the matching release,
# checks its checksum and puts prq.exe in %LOCALAPPDATA%\Programs\prq (added to your PATH).
#
#   irm https://raw.githubusercontent.com/Hjaltechristensen/prq/main/install.ps1 | iex
#
# Optional: $env:PRQ_VERSION = "v0.1.0" before running to pick a version.
$ErrorActionPreference = "Stop"

$repo = "Hjaltechristensen/prq"
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
$name = "prq_windows_$arch.zip"
$dir  = Join-Path $env:LOCALAPPDATA "Programs\prq"
$tmp  = Join-Path ([IO.Path]::GetTempPath()) ("prq-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    Write-Host "Downloading $name ..."
    $haveGh = $false
    if (Get-Command gh -ErrorAction SilentlyContinue) {
        gh auth status *> $null
        $haveGh = ($LASTEXITCODE -eq 0)
    }
    if ($haveGh) {
        # gh uses your login, so this also works while the repository is private
        $ghArgs = @("release", "download")
        if ($env:PRQ_VERSION) { $ghArgs += $env:PRQ_VERSION }
        gh @ghArgs -R $repo -p $name -p checksums.txt -D $tmp
        if ($LASTEXITCODE -ne 0) { throw "gh release download failed" }
    } else {
        $base = if ($env:PRQ_VERSION) { "https://github.com/$repo/releases/download/$($env:PRQ_VERSION)" }
                else { "https://github.com/$repo/releases/latest/download" }
        Invoke-WebRequest "$base/$name" -OutFile (Join-Path $tmp $name)
        Invoke-WebRequest "$base/checksums.txt" -OutFile (Join-Path $tmp "checksums.txt")
    }

    Write-Host "Verifying checksum ..."
    $line = Get-Content (Join-Path $tmp "checksums.txt") | Where-Object { $_ -match " \*?$([regex]::Escape($name))$" }
    $want = ($line -split "\s+")[0]
    $got  = (Get-FileHash (Join-Path $tmp $name) -Algorithm SHA256).Hash
    if (-not $want -or $want -ne $got.ToLower()) { throw "Checksum mismatch - not installing." }

    # The checksum only proves the file was not damaged. The build provenance proves who built it:
    # GitHub signed that this exact file came out of this repository's release workflow.
    $canVerify = $false
    if ($haveGh) {
        gh attestation --help *> $null
        $canVerify = ($LASTEXITCODE -eq 0)
    }
    if ($canVerify) {
        Write-Host "Verifying build provenance ..."
        gh attestation verify (Join-Path $tmp $name) -R $repo *> $null
        if ($LASTEXITCODE -ne 0) { throw "Build provenance check failed - not installing." }
    } else {
        Write-Host "Note: build provenance was not checked (needs gh 2.49 or newer, logged in). The checksum was verified."
    }

    Expand-Archive (Join-Path $tmp $name) -DestinationPath $tmp -Force
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    # a running prq.exe cannot be overwritten, but it can be renamed out of the way
    $exe = Join-Path $dir "prq.exe"
    if (Test-Path $exe) { Move-Item $exe "$exe.old" -Force }
    Copy-Item (Join-Path $tmp "prq.exe") $exe -Force
    Remove-Item "$exe.old" -Force -ErrorAction SilentlyContinue

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (($userPath -split ";") -notcontains $dir) {
        [Environment]::SetEnvironmentVariable("Path", "$userPath;$dir", "User")
        Write-Host "Added $dir to your PATH - open a new terminal window to use 'prq'."
    }
    Write-Host "Installed: $(& $exe --version) -> $exe"
    if (-not (Get-Command gh -ErrorAction SilentlyContinue)) {
        Write-Host "Note: prq needs the GitHub CLI (https://cli.github.com/)."
    }
} finally {
    Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
}

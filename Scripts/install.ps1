# Installs the troy command for the current user on Windows. No administrator rights needed.
#
#   powershell -ExecutionPolicy Bypass -File Scripts\install.ps1 [-Source path\to\troy.exe]
#   powershell -ExecutionPolicy Bypass -File Scripts\install.ps1 -Uninstall
#
# Without -Source it takes troy.exe next to this script, then build\troy.exe, then a build from
# this checkout (when Go is installed), then the latest release from GitHub.
#
# It puts troy.exe in %LOCALAPPDATA%\Programs\Troy, adds that folder to your user PATH and makes
# a Start Menu shortcut that opens the app with its icon in the notification area (troy app).
# Your data is never touched.
param(
    [string]$Source = "",
    [string]$Repo = "sjk0503/troy",
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA "Programs\Troy"),
    [switch]$NoShortcut,
    [switch]$NoPath,
    [switch]$Uninstall
)

$ErrorActionPreference = "Stop"
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$target = Join-Path $InstallDir "troy.exe"
$shortcut = Join-Path ([Environment]::GetFolderPath("Programs")) "Troy.lnk"

# The `troy app` processes of this troy.exe: they keep the file open, so it cannot be replaced
# or removed while they run.
function Get-AppProcesses {
    Get-CimInstance Win32_Process -Filter "Name = 'troy.exe'" -ErrorAction SilentlyContinue |
        Where-Object { $_.ExecutablePath -ieq $target -and $_.CommandLine -match '\sapp(\s|$)' }
}

# The value of the Run key that "Open at login" in the icon's menu adds (troy app --login on).
# It is troy's when its command line ends in " app --no-open".
$runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"

function Get-UserPathEntries {
    $current = [Environment]::GetEnvironmentVariable("Path", "User")
    if ([string]::IsNullOrEmpty($current)) { return @() }
    return @($current -split ";" | Where-Object { $_ -ne "" })
}

if ($Uninstall) {
    foreach ($process in @(Get-AppProcesses)) {
        Stop-Process -Id $process.ProcessId -Force -ErrorAction SilentlyContinue
    }
    $login = (Get-ItemProperty -Path $runKey -Name "Troy" -ErrorAction SilentlyContinue).Troy
    if ($login -and $login.EndsWith(" app --no-open")) {
        Remove-ItemProperty -Path $runKey -Name "Troy"
        Write-Host "Removed the Troy entry from the programs that start at sign-in"
    }
    if (Test-Path -LiteralPath $shortcut) {
        Remove-Item -LiteralPath $shortcut -Force
        Write-Host "Removed $shortcut"
    }
    if (Test-Path -LiteralPath $target) {
        Remove-Item -LiteralPath $target -Force
        Write-Host "Removed $target"
    }
    if ((Test-Path -LiteralPath $InstallDir) -and -not (Get-ChildItem -LiteralPath $InstallDir -Force)) {
        Remove-Item -LiteralPath $InstallDir -Force
    }
    $kept = @(Get-UserPathEntries | Where-Object { $_.TrimEnd("\") -ne $InstallDir.TrimEnd("\") })
    [Environment]::SetEnvironmentVariable("Path", ($kept -join ";"), "User")
    Write-Host "Your data was not touched."
    exit 0
}

$cleanup = $null
if ($Source -eq "") {
    $beside = Join-Path $here "troy.exe"
    $built = Join-Path $here "..\build\troy.exe"
    $module = Join-Path $here "..\go.mod"
    if (Test-Path -LiteralPath $beside) {
        $Source = $beside
    } elseif (Test-Path -LiteralPath $built) {
        $Source = $built
    } elseif ((Test-Path -LiteralPath $module) -and (Get-Command go -ErrorAction SilentlyContinue)) {
        Write-Host "==> Building troy from this checkout"
        Push-Location (Join-Path $here "..")
        try {
            & go build -trimpath -o build\troy.exe .\cmd\troy
            if ($LASTEXITCODE -ne 0) { throw "go build failed." }
        } finally {
            Pop-Location
        }
        $Source = $built
    } else {
        $arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
        Write-Host "==> Looking up the latest release of $Repo"
        $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "troy-install" }
        $tag = $release.tag_name
        if (-not $tag) { throw "No release found for $Repo. Build from source instead: git clone, then run this script again." }
        $name = "troy-$($tag.TrimStart('v'))-windows-$arch"
        $cleanup = Join-Path ([IO.Path]::GetTempPath()) ("troy-install-" + [Guid]::NewGuid().ToString("N"))
        New-Item -ItemType Directory -Path $cleanup | Out-Null
        $zip = Join-Path $cleanup "$name.zip"
        Write-Host "==> Downloading $name.zip"
        Invoke-WebRequest -Uri "https://github.com/$Repo/releases/download/$tag/$name.zip" -OutFile $zip -UseBasicParsing
        $sums = Join-Path $cleanup "SHA256SUMS"
        Invoke-WebRequest -Uri "https://github.com/$Repo/releases/download/$tag/SHA256SUMS" -OutFile $sums -UseBasicParsing
        $line = Get-Content -LiteralPath $sums | Where-Object { $_ -match (" " + [regex]::Escape("$name.zip") + "$") } | Select-Object -First 1
        $want = if ($line) { ($line -split "\s+")[0] } else { "" }
        $got = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLower()
        if ($want -eq "" -or $want.ToLower() -ne $got) { throw "The download does not match its checksum." }
        Expand-Archive -LiteralPath $zip -DestinationPath $cleanup
        $Source = Join-Path $cleanup "$name\troy.exe"
    }
}
if (-not (Test-Path -LiteralPath $Source)) { throw "$Source does not exist." }

New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
# Copied under another name first, then moved into place, so a running troy.exe (an AI client's
# MCP server) is replaced in one step or not at all.
$staged = Join-Path $InstallDir "troy.new.exe"
Copy-Item -LiteralPath $Source -Destination $staged -Force
# A browser marks what it downloads (the Zone.Identifier stream) and the copy keeps the mark:
# running this script is the decision to trust the archive, so the installed file is cleared.
Unblock-File -LiteralPath $staged -ErrorAction SilentlyContinue
# A running `troy app` holds troy.exe: it is stopped, and started again afterwards with the
# arguments it had (without opening a window).
$restart = @()
foreach ($process in @(Get-AppProcesses)) {
    $line = $process.CommandLine
    $rest = if ($line.StartsWith('"')) { $line.Substring($line.IndexOf('"', 1) + 1) } else { $line.Substring($line.IndexOf(' ') + 1) }
    $rest = $rest.Trim()
    if ($rest -notmatch '(^|\s)--no-open(\s|$)') { $rest += " --no-open" }
    $restart += $rest
    Stop-Process -Id $process.ProcessId -Force -ErrorAction SilentlyContinue
}
if ($restart.Count -gt 0) { Start-Sleep -Milliseconds 500 }
try {
    Move-Item -LiteralPath $staged -Destination $target -Force
} catch {
    Remove-Item -LiteralPath $staged -Force -ErrorAction SilentlyContinue
    throw "Could not replace $target. Close the AI clients that are running Troy and try again. ($($_.Exception.Message))"
}
if ($cleanup) { Remove-Item -LiteralPath $cleanup -Recurse -Force -ErrorAction SilentlyContinue }

$onPath = $true
if (-not $NoPath) {
    $entries = @(Get-UserPathEntries)
    $present = $entries | Where-Object { $_.TrimEnd("\") -ieq $InstallDir.TrimEnd("\") }
    if (-not $present) {
        [Environment]::SetEnvironmentVariable("Path", (($entries + $InstallDir) -join ";"), "User")
        $onPath = $false
    }
}

if (-not $NoShortcut) {
    $shell = New-Object -ComObject WScript.Shell
    $link = $shell.CreateShortcut($shortcut)
    $link.TargetPath = $target
    $link.Arguments = "app"
    $link.WorkingDirectory = $env:USERPROFILE
    $link.WindowStyle = 7
    $link.Description = "Troy: coordination for parallel coding agent sessions"
    $link.Save()
}

foreach ($arguments in $restart) {
    Start-Process -FilePath $target -ArgumentList $arguments -WindowStyle Hidden
}

$version = & $target version
Write-Host ""
Write-Host "Installed $target ($version)"
if (-not $NoShortcut) { Write-Host "Shortcut  $shortcut" }
Write-Host ""
Write-Host "Next:"
Write-Host "  troy connect      set up your AI client (Claude Code, Codex, ...)"
Write-Host "  troy app          open the app, with Troy's icon in the notification area"
Write-Host "  troy ui           open the app in your browser only"
if (-not $onPath) {
    Write-Host ""
    Write-Host "$InstallDir was added to your PATH. Open a new terminal (and restart your AI client) to use it."
}

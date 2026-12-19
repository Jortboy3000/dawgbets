# dawgbets setup for Windows.
#
# Installs Git and Go if they're missing, gets the code from GitHub (or
# updates it), checks it, builds dawg.exe, downloads Betfair's free price
# files and loads them. Safe to run again: it updates instead of starting over.
#
# Run it in PowerShell:
#   powershell -ExecutionPolicy Bypass -File .\setup-windows.ps1
# Options:
#   -Dir C:\path\to\dawgbets   where to put the project (default: your home folder\dawgbets)
#   -Kash                      also download Betfair's Kash model ratings (about 125 MB)
#   -SkipInstall               don't try to install Git or Go
#   -Repo <address>            get the code from somewhere else (for testing)

param(
    [string]$Dir = (Join-Path $HOME "dawgbets"),
    [switch]$Kash,
    [switch]$SkipInstall,
    [string]$Repo = "https://github.com/Jortboy3000/dawgbets.git"
)

$ErrorActionPreference = "Stop"
$MinGo = [version]"1.24"

function Step($text) { Write-Host ""; Write-Host "== $text" -ForegroundColor Cyan }

# Run a program and stop if it fails.
function Run {
    param([Parameter(Mandatory)][string]$Exe, [string[]]$Arguments = @())
    & $Exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "'$Exe $($Arguments -join ' ')' failed (exit code $LASTEXITCODE)" }
}

function Refresh-Path {
    $machine = [Environment]::GetEnvironmentVariable("Path", "Machine")
    $user = [Environment]::GetEnvironmentVariable("Path", "User")
    $env:Path = (@($machine, $user) | Where-Object { $_ }) -join ";"
}

function Ensure-Tool($Command, $WingetId, $Name, $Url) {
    if (Get-Command $Command -ErrorAction SilentlyContinue) {
        Write-Host "$Name is installed."
        return
    }
    if ($SkipInstall -or -not (Get-Command winget -ErrorAction SilentlyContinue)) {
        throw "$Name isn't installed. Install it from $Url, open a new PowerShell window, and run this script again."
    }
    Write-Host "Installing $Name with winget..."
    Run winget @("install", "--id", $WingetId, "--exact", "--accept-source-agreements", "--accept-package-agreements")
    Refresh-Path
    if (-not (Get-Command $Command -ErrorAction SilentlyContinue)) {
        throw "$Name was installed but isn't on the PATH yet. Open a new PowerShell window and run this script again."
    }
}

Step "Checking Git and Go"
Ensure-Tool "git" "Git.Git" "Git" "https://git-scm.com/download/win"
Ensure-Tool "go" "GoLang.Go" "Go" "https://go.dev/dl/"
$goVersionText = (& go env GOVERSION) -replace "^go", ""
$goVersion = [version](($goVersionText -split "[^0-9.]")[0])
if ($goVersion -lt $MinGo) {
    throw "Go $goVersionText is too old; dawgbets needs Go $MinGo or newer. Update it from https://go.dev/dl/ and run this again."
}
Write-Host "Go $goVersionText is new enough."

Step "Getting the code into $Dir"
if (Test-Path (Join-Path $Dir ".git")) {
    Write-Host "Already there; updating from GitHub."
    Run git @("-C", $Dir, "pull", "--ff-only")
} elseif (Test-Path $Dir) {
    throw "$Dir exists but isn't a copy of the repo. Move it out of the way, or pick another folder with -Dir."
} else {
    Run git @("clone", $Repo, $Dir)
}
Set-Location $Dir

Step "Checking the code (tests)"
Run go @("test", "./...")

Step "Building dawg.exe"
Run go @("build", "-o", "dawg.exe", "./cmd/dawg")

Step "Downloading Betfair's free price files"
$fetchArgs = @("fetch")
if ($Kash) { $fetchArgs += "-kash" }
Run ".\dawg.exe" $fetchArgs

Step "Loading the races"
Run ".\dawg.exe" @("load")

Step "Scoring the market (NSW and VIC)"
Run ".\dawg.exe" @("baseline", "-states", "NSW,VIC")

New-Item -ItemType Directory -Force -Path (Join-Path $Dir "data\stream") | Out-Null

Step "Done"
Write-Host "dawgbets is set up in $Dir"
Write-Host ""
Write-Host "Next, once your Betfair account is approved:"
Write-Host "  1. Log in at https://historicdata.betfair.com and get one month of the free Basic"
Write-Host "     horse racing data for Australia (a month before June 2026)."
Write-Host "  2. Save the .tar file into $(Join-Path $Dir 'data\stream')"
Write-Host "  3. In PowerShell:  cd $Dir ; .\dawg.exe moves"
Write-Host ""
Write-Host "To update later, just run this script again."

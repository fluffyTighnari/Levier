# Levier - thin Windows source-checkout wrapper around the Levier CLI.
#
# All stack behavior lives in `levier up/down/...`. This script only locates
# (or builds) the local CLI and forwards the legacy start-script flags.
# Copyright 2026 The Levier Authors.

param(
    [Parameter(Position = 0)]
    [ValidateSet("up", "down", "status", "ps", "logs", "reset", "help")]
    [string]$Command = "up",

    [switch]$DryRun,
    [switch]$NoOpen,
    [switch]$Build,
    [switch]$NoBuild,

    [ValidateSet("containers", "host")]
    [string]$Mode = "containers",

    [string]$RunnerConfig = "runner.yaml",
    [switch]$Demo,
    [switch]$All,

    [Alias("Profile")]
    [string]$ComposeProfile = "",

    [string]$EnvFile = "",
    [int]$Timeout = 180,
    [switch]$AllowWeakSecrets,
    [switch]$Volumes,
    [switch]$Yes,
    [switch]$Follow,

    [Alias("h")]
    [switch]$Help,

    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$Remaining
)

$ErrorActionPreference = "Stop"
$script:VerboseOutput = $PSBoundParameters.ContainsKey("Verbose")
$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location -LiteralPath $Root

$ComposeFile = if ($env:LEVIER_COMPOSE_FILE) { $env:LEVIER_COMPOSE_FILE } else { "docker-compose.yml" }
if (-not $PSBoundParameters.ContainsKey("EnvFile") -or -not $EnvFile) {
    $EnvFile = if ($env:LEVIER_ENV_FILE) { $env:LEVIER_ENV_FILE } else { ".env" }
}
if (-not $PSBoundParameters.ContainsKey("RunnerConfig")) {
    $RunnerConfig = if ($env:LEVIER_RUNNER_CONFIG) { $env:LEVIER_RUNNER_CONFIG } else { "runner.yaml" }
}
$script:LevierBin = $null

function Write-Info([string]$Message) {
    Write-Host $Message
}

function Fail([string]$Message) {
    Write-Host "Error: $Message" -ForegroundColor Red
    exit 1
}

function Show-Help {
    $text = @"
Levier start (source checkout wrapper)

Usage:
  .\start.ps1 [up|down|status|ps|logs|reset] [options]

Commands:
  up                  Start the stack (default); runs levier up
  down                Stop compose services and the host runner
  status              Show control-plane status; runs levier status
  ps                  Show compose service status; runs levier ps
  logs [service...]   Show recent logs; -Follow to stream
  reset               Stop and remove database/volume state (requires -Yes)
  help                Show this help

Options:
  -DryRun             Print planned actions without changing state
  -NoOpen             Do not open the console in a browser
  -Build              Force image rebuild
  -NoBuild            Never build images
  -Mode MODE          containers (default) or host
  -RunnerConfig PATH  Host runner YAML (default: runner.yaml)
  -Demo               Initialize counter-agent credentials and start the agent
  -All                Also initialize and start the example App
  -ComposeProfile P   Compose profile; repeat or comma-separate
  -EnvFile PATH       Environment file (default: .env)
  -Timeout SECONDS    Readiness timeout (default: 180)
  -AllowWeakSecrets   Allow development placeholder tokens
  -Volumes            With down/reset, remove named volumes
  -Yes                Confirm destructive actions
  -Follow             Follow logs
  -Verbose            Print the delegated levier command
  -Help               Show this help

All options are forwarded to levier; see `levier help`, `levier up --help`,
and `levier down --help`.
"@
    Write-Host $text
}

function Resolve-Levier {
    $candidates = @(
        (Join-Path $Root "bin\levier.exe"),
        (Join-Path $Root "bin\levier")
    )
    foreach ($candidate in $candidates) {
        if (Test-Path -LiteralPath $candidate -PathType Leaf) {
            $script:LevierBin = $candidate
            return
        }
    }
    if (Get-Command go -ErrorAction SilentlyContinue) {
        if ($DryRun) {
            return
        }
        $candidate = Join-Path $Root "bin\levier.exe"
        New-Item -ItemType Directory -Force -Path (Join-Path $Root "bin") | Out-Null
        & go build -o $candidate ./cmd/levier
        if ($LASTEXITCODE -ne 0) {
            Fail "failed to build $candidate"
        }
        $script:LevierBin = $candidate
        if ($script:VerboseOutput) {
            Write-Info "+ built $candidate"
        }
        return
    }
    $command = Get-Command levier -ErrorAction SilentlyContinue
    if ($command) {
        $script:LevierBin = $command.Source
        return
    }
    Fail "levier CLI not found; install levier or install Go to build ./cmd/levier"
}

function Invoke-Levier {
    param([string[]]$Arguments)
    if ($script:VerboseOutput) {
        Write-Host ("+ levier " + ($Arguments -join " ")) -ForegroundColor DarkGray
    }
    if ($script:LevierBin) {
        & $script:LevierBin @Arguments
    } else {
        & go run ./cmd/levier @Arguments
    }
    exit $LASTEXITCODE
}

function Add-OptionalEnvFile {
    param([string[]]$Arguments)
    if ((Test-Path -LiteralPath $EnvFile -PathType Leaf) -or $env:LEVIER_ENV_FILE) {
        return $Arguments + @("--env-file", $EnvFile)
    }
    return $Arguments
}

function Invoke-Up {
    Resolve-Levier
    $arguments = @("up", "--file", $ComposeFile, "--env-file", $EnvFile, "--timeout", "${Timeout}s", "--mode", $Mode)
    if ($ComposeProfile) {
        $arguments += @("--profile", $ComposeProfile)
    }
    if ($DryRun) { $arguments += "--dry-run" }
    if ($NoOpen) { $arguments += "--no-open" }
    if ($Build) { $arguments += "--build" }
    if ($NoBuild) { $arguments += "--no-build" }
    if ($Demo) { $arguments += "--demo" }
    if ($All) { $arguments += "--all" }
    if ($AllowWeakSecrets) { $arguments += "--allow-weak-secrets" }
    if ($Mode -eq "host") {
        $arguments += @("--runner-config", $RunnerConfig)
    }
    Invoke-Levier $arguments
}

function Invoke-Down {
    if ($Volumes -and -not $Yes -and -not $DryRun) {
        $answer = Read-Host 'This removes pgdata, session state and MCP sockets. Type "reset" to continue'
        if ($answer -ne "reset") { Fail "aborted" }
    }
    $arguments = @("down", "--file", $ComposeFile)
    $arguments = Add-OptionalEnvFile $arguments
    if ($DryRun) { $arguments += "--dry-run" }
    if ($Volumes) { $arguments += "--volumes" }
    Invoke-Levier $arguments
}

function Invoke-Status {
    Resolve-Levier
    Invoke-Levier @("status")
}

function Invoke-Ps {
    Resolve-Levier
    $arguments = @("ps", "--file", $ComposeFile)
    $arguments = Add-OptionalEnvFile $arguments
    if ($DryRun) { $arguments += "--dry-run" }
    Invoke-Levier $arguments
}

function Invoke-Logs {
    Resolve-Levier
    $arguments = @("logs", "--file", $ComposeFile, "--tail", "200")
    $arguments = Add-OptionalEnvFile $arguments
    if ($DryRun) { $arguments += "--dry-run" }
    if ($Follow) { $arguments += "--follow" }
    if ($Remaining) { $arguments += $Remaining }
    Invoke-Levier $arguments
}

function Invoke-Main {
    if ($Help -or $Command -eq "help") {
        Show-Help
        return
    }
    switch ($Command) {
        "up" { Invoke-Up }
        "down" { Invoke-Down }
        "reset" {
            $script:Volumes = $true
            Invoke-Down
        }
        "status" { Invoke-Status }
        "ps" { Invoke-Ps }
        "logs" { Invoke-Logs }
        default { Fail "unknown command: $Command" }
    }
}

try {
    Invoke-Main
} catch {
    Fail $_.Exception.Message
}

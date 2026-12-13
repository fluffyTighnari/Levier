# Levier - Windows bootstrap for Docker Compose.
#
# Usage:
#   .\start.ps1 [up|down|status|logs|reset] [options]
#   .\start.ps1 -Help
#
# This script mirrors start.sh, but uses PowerShell conventions (-DryRun).
# Copyright 2026 The Levier Authors.

param(
    [Parameter(Position = 0)]
    [ValidateSet("up", "down", "status", "logs", "reset", "help")]
    [string]$Command = "up",

    [switch]$DryRun,
    [switch]$NoOpen,
    [switch]$Build,
    [switch]$NoBuild,

    [ValidateSet("containers", "host")]
    [string]$Mode = "containers",

    [string]$RunnerConfig = "runner.yaml",
    [switch]$Demo,

    [Alias("Profile")]
    [string]$ComposeProfile = "",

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
$EnvFile = if ($env:LEVIER_ENV_FILE) { $env:LEVIER_ENV_FILE } else { ".env" }
$ConsoleUrl = if ($env:LEVIER_CONSOLE_URL) { $env:LEVIER_CONSOLE_URL } else { "http://127.0.0.1:3000" }
$LevierUrl = if ($env:LEVIER_SERVER) { $env:LEVIER_SERVER } else { "http://127.0.0.1:8080" }

$RunnerPidFile = Join-Path $Root "data\run\runner.pid"
$RunnerTokenFile = Join-Path $Root "data\run\runner_token"
$RunnerLog = Join-Path $Root "data\logs\runner.log"
$RunnerOutLog = Join-Path $Root "data\logs\runner.out.log"
$RunnerErrLog = Join-Path $Root "data\logs\runner.err.log"
$LevierBin = $null

$ProfileFlags = @()
if ($ComposeProfile) {
    foreach ($profile in $ComposeProfile.Split(",")) {
        $profile = $profile.Trim()
        if (-not $profile) { continue }
        if ($profile -notmatch "^[A-Za-z0-9_.-]+$") {
            Write-Host "Error: invalid profile name: $profile" -ForegroundColor Red
            exit 2
        }
        $ProfileFlags += @("--profile", $profile)
    }
}

$script:ComposeArgs = @(
    "compose",
    "--file", $ComposeFile,
    "--project-directory", $Root,
    "--env-file", $EnvFile
) + $ProfileFlags

function Write-Info([string]$Message) {
    Write-Host $Message
}

function Write-Ok([string]$Message) {
    Write-Host "  [ok] $Message" -ForegroundColor Green
}

function Write-Warn([string]$Message) {
    Write-Host "  ! $Message" -ForegroundColor Yellow
}

function Write-Step([string]$Message) {
    Write-Host ""
    Write-Host "==> $Message" -ForegroundColor DarkGray
}

function Fail([string]$Message) {
    Write-Host ""
    Write-Host "Error: $Message" -ForegroundColor Red
    exit 1
}

function Show-Help {
    $text = @"
Levier start (Windows)

Usage:
  .\start.ps1 [up|down|status|logs|reset] [options]

Commands:
  up                  Start the stack (default)
  down                Stop compose services and the host runner
  status              Show compose status, readiness and runner state
  logs [service...]   Show recent logs; -Follow to stream
  reset               Stop and remove database/volume state (requires -Yes)
  help                Show this help

Options:
  -DryRun             Print actions without writing files or starting services
  -NoOpen             Do not open the browser
  -Build              Force image rebuild
  -NoBuild            Never build images
  -Mode MODE          containers (default) or host
  -RunnerConfig PATH  Host runner YAML (default: runner.yaml)
  -Demo               Create counter-agent credentials and start the agent
  -ComposeProfile P   Compose profile; repeat or comma-separate
  -Timeout SECONDS    Readiness timeout (default: 180)
  -AllowWeakSecrets   Allow development placeholder tokens
  -Volumes            With down, remove named volumes
  -Yes                Confirm destructive actions
  -Follow             Follow logs
  -Verbose            Print commands
  -Help               Show this help

Examples:
  .\start.ps1
  .\start.ps1 -NoOpen
  .\start.ps1 -Mode host -RunnerConfig runner.yaml
  .\start.ps1 -Demo
  .\start.ps1 logs -Follow levier
  .\start.ps1 down
  .\start.ps1 reset -Yes
"@
    Write-Host $text
}

function Invoke-Native {
    param(
        [string]$FilePath,
        [string[]]$Arguments,
        [switch]$AllowFailure
    )
    if ($null -eq $Arguments) { $Arguments = @() }
    $display = "$FilePath $($Arguments -join ' ')"
    if ($DryRun) {
        Write-Host "  would run: $display" -ForegroundColor DarkGray
        return
    }
    if ($script:VerboseOutput) {
        Write-Host "+ $display" -ForegroundColor DarkGray
    }
    & $FilePath @Arguments
    $code = $LASTEXITCODE
    if ($code -ne 0 -and -not $AllowFailure) {
        throw "command failed ($code): $display"
    }
}

function Invoke-Compose {
    param(
        [string[]]$Arguments,
        [switch]$AllowFailure
    )
    Invoke-Native -FilePath "docker" -Arguments ($script:ComposeArgs + $Arguments) -AllowFailure:$AllowFailure
}

function Get-EnvValue([string]$Key) {
    if (-not (Test-Path -LiteralPath $EnvFile)) { return $null }
    $pattern = "^" + [regex]::Escape($Key) + "=(.*)$"
    $line = Get-Content -LiteralPath $EnvFile | Where-Object { $_ -match $pattern } | Select-Object -Last 1
    if ($null -eq $line) { return $null }
    return ($line -replace $pattern, '$1').TrimEnd("`r")
}

function Write-EnvLines([string[]]$Lines) {
    $utf8 = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllLines($EnvFile, [string[]]$Lines, $utf8)
}

function Set-EnvValue([string]$Key, [string]$Value) {
    $lines = @()
    if (Test-Path -LiteralPath $EnvFile) {
        $lines = @(Get-Content -LiteralPath $EnvFile)
    }
    $pattern = "^" + [regex]::Escape($Key) + "="
    $found = $false
    for ($index = 0; $index -lt $lines.Count; $index++) {
        if ($lines[$index] -match $pattern) {
            $lines[$index] = "$Key=$Value"
            $found = $true
        }
    }
    if (-not $found) {
        $lines += "$Key=$Value"
    }
    Write-EnvLines $lines
}

function New-Secret {
    $bytes = New-Object byte[] 32
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try {
        $rng.GetBytes($bytes)
    } finally {
        $rng.Dispose()
    }
    return (-join ($bytes | ForEach-Object { $_.ToString("x2") }))
}

function Protect-SecretFile([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) { return }
    try {
        & icacls $Path /inheritance:r /grant:r "$($env:USERNAME):F" *> $null
    } catch {
        # Best effort; NTFS ACLs differ by environment.
    }
}

function Test-Port([int]$Port) {
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $async = $client.BeginConnect("127.0.0.1", $Port, $null, $null)
        if (-not $async.AsyncWaitHandle.WaitOne(300)) { return $false }
        $client.EndConnect($async)
        return $true
    } catch {
        return $false
    } finally {
        $client.Close()
    }
}

function Test-ConsoleReady {
    try {
        $response = Invoke-WebRequest -UseBasicParsing -Uri "$ConsoleUrl/readyz" -TimeoutSec 2
        return $response.StatusCode -eq 200
    } catch {
        return $false
    }
}

function Test-Docker {
    Write-Step "Checking dependencies"
    if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
        Fail "docker is not installed or not on PATH"
    }
    & docker info *> $null
    if ($LASTEXITCODE -ne 0) {
        Fail "Docker daemon is not reachable"
    }
    Write-Ok "docker is reachable"
    & docker compose version *> $null
    if ($LASTEXITCODE -ne 0) {
        Fail "docker compose v2 is not installed"
    }
    Write-Ok "docker compose is available"
    if (-not (Test-Path -LiteralPath $ComposeFile)) {
        Fail "compose file not found: $ComposeFile"
    }
    Write-Ok "compose file: $ComposeFile"
}

function Test-Ports {
    if (Test-ConsoleReady) {
        Write-Ok "existing console detected; skipping port checks"
        return
    }
    foreach ($port in @(3000, 8080, 9090, 9091)) {
        if (Test-Port $port) {
            Fail "port $port is already in use; inspect it with: Get-NetTCPConnection -LocalPort $port"
        }
    }
    Write-Ok "ports 3000/8080/9090/9091 are available"
}

function Get-PostgresPasswordFromContainer {
    $ids = & docker ps -a --filter "name=^/levier-mvp-postgres-1$" --format "{{.ID}}" 2>$null
    if (-not $ids) { return $null }
    $output = & docker inspect levier-mvp-postgres-1 --format '{{range .Config.Env}}{{println .}}{{end}}' 2>$null
    if ($LASTEXITCODE -ne 0) { return $null }
    $line = $output | Where-Object { $_ -like "POSTGRES_PASSWORD=*" } | Select-Object -First 1
    if (-not $line) { return $null }
    return $line.Substring("POSTGRES_PASSWORD=".Length).TrimEnd("`r")
}

function Test-PgdataVolume {
    $names = & docker volume ls --filter "name=^levier-mvp_pgdata$" --format "{{.Name}}" 2>$null
    return ($names -contains "levier-mvp_pgdata")
}

function Ensure-Secret([string]$Key) {
    $value = Get-EnvValue $Key
    if ($value) { return }
    if ($DryRun) {
        Write-Info "  would generate $Key"
        return
    }
    Set-EnvValue $Key (New-Secret)
    Write-Ok "$Key generated"
}

function Ensure-PostgresPassword {
    $value = Get-EnvValue "POSTGRES_PASSWORD"
    if (-not $value) {
        $running = Get-PostgresPasswordFromContainer
        if ($running) {
            if ($DryRun) {
                Write-Info "  would preserve the existing database password"
            } else {
                Set-EnvValue "POSTGRES_PASSWORD" $running
                Write-Ok "preserved existing database password"
            }
            return
        }
        if (Test-PgdataVolume) {
            Fail "existing pgdata volume found but POSTGRES_PASSWORD is not set; set the original password in $EnvFile or run .\start.ps1 reset -Yes"
        }
        Ensure-Secret "POSTGRES_PASSWORD"
        return
    }
    $running = Get-PostgresPasswordFromContainer
    if ($running -and $running -ne $value) {
        Fail "POSTGRES_PASSWORD in $EnvFile does not match the running postgres container; restore the old value or run .\start.ps1 reset -Yes"
    }
}

function Check-WeakSecrets {
    if ($DryRun) { return }
    foreach ($key in @("LEVIER_ADMIN_TOKEN", "LEVIER_CONSOLE_TOKEN", "LEVIER_RUNNER_TOKEN", "LEVIER_RUNTIME_TOKEN")) {
        $value = Get-EnvValue $key
        if ($value -in @("", "change-me", "admin-change-me", "runner-change-me")) {
            if ($AllowWeakSecrets) {
                Write-Warn "$key is a development placeholder (allowed by -AllowWeakSecrets)"
            } else {
                Fail "$key is a development placeholder; set a strong value or pass -AllowWeakSecrets"
            }
        }
    }
}

function Ensure-Env {
    Write-Step "Preparing configuration"
    foreach ($dir in @("data\control", "data\workspaces", "data\revisions", "data\approvals", "data\imports", "data\agent", "data\logs", "data\run")) {
        $path = Join-Path $Root $dir
        if ($DryRun) {
            Write-Info "  would ensure $path"
        } else {
            New-Item -ItemType Directory -Force -Path $path | Out-Null
        }
    }

    if (-not (Test-Path -LiteralPath $EnvFile)) {
        if ($DryRun) {
            Write-Info "  would create $EnvFile with generated secrets"
        } else {
            Write-EnvLines @(
                "# Generated by start.ps1. Do not commit this file.",
                "# Regenerate secrets only with reset; existing database passwords are preserved."
            )
            Write-Ok "$EnvFile created"
        }
    }

    Ensure-PostgresPassword
    Ensure-Secret "LEVIER_ADMIN_TOKEN"
    Ensure-Secret "LEVIER_CONSOLE_TOKEN"
    Ensure-Secret "LEVIER_RUNNER_TOKEN"
    Ensure-Secret "LEVIER_RUNTIME_TOKEN"
    Check-WeakSecrets

    if (-not $DryRun) {
        Protect-SecretFile $EnvFile
    }
    Write-Ok "environment ready: $EnvFile"
}

function Test-ImagesMissing {
    $refs = & docker image ls --format "{{.Repository}}:{{.Tag}}" 2>$null
    foreach ($image in @("levier-mvp-levier", "levier-mvp-console", "levier-mvp-mcp-runtime")) {
        if (-not ($refs -contains "$image`:latest")) { return $true }
    }
    if ($Mode -eq "containers") {
        foreach ($image in @("levier-mvp-react-runtime", "levier-mvp-echo-runtime")) {
            if (-not ($refs -contains "$image`:latest")) { return $true }
        }
    }
    if ($Demo) {
        if (-not ($refs -contains "levier-mvp-agent:latest")) { return $true }
    }
    return $false
}

function Set-Services {
    if ($Mode -eq "host") {
        $script:Services = @("postgres", "levier", "console", "docker-socket-proxy", "mcp-runtime")
        $script:BuildServices = @("levier", "console", "mcp-runtime")
    } else {
        $script:Services = @("postgres", "levier", "console", "docker-socket-proxy", "mcp-runtime", "react-runtime", "echo-runtime")
        $script:BuildServices = @("levier", "console", "mcp-runtime", "react-runtime", "echo-runtime")
    }
    if ($Demo) {
        $script:BuildServices += "agent"
    }
}

function Build-Images {
    Write-Step "Building images"
    Set-Services
    $needBuild = $false
    if ($Build) {
        $needBuild = $true
    } elseif (-not $NoBuild -and (Test-ImagesMissing)) {
        $needBuild = $true
    }
    if ($NoBuild -and (Test-ImagesMissing)) {
        Fail "required images are missing but -NoBuild was passed"
    }
    if ($needBuild) {
        Invoke-Compose -Arguments (@("build") + $script:BuildServices)
        Write-Ok "images built"
    } else {
        Write-Ok "images already present (use -Build to rebuild)"
    }
}

function Test-ComposeWait {
    $help = & docker compose up --help 2>&1
    return (($help -join "`n") -match "--wait")
}

function Fail-WithLogs([string]$Message) {
    Write-Warn $Message
    Write-Host ""
    Write-Host "Last containers:" -ForegroundColor Yellow
    Invoke-Compose -Arguments @("ps") -AllowFailure
    Write-Host ""
    Write-Host "Recent logs:" -ForegroundColor Yellow
    Invoke-Compose -Arguments @("logs", "--tail=80", "levier", "console") -AllowFailure
    Write-Host ""
    Write-Host "Retry:" -ForegroundColor Yellow
    Write-Host "  .\start.ps1 -Verbose"
    exit 1
}

function Wait-Console {
    Write-Step "Waiting for readiness"
    if ($DryRun) {
        Write-Info "  would wait for $ConsoleUrl/readyz"
        return
    }
    $deadline = (Get-Date).AddSeconds($Timeout)
    while ((Get-Date) -lt $deadline) {
        if (Test-ConsoleReady) {
            Write-Ok "console is ready: $ConsoleUrl"
            return
        }
        Start-Sleep -Seconds 1
    }
    Fail-WithLogs "console did not become ready within ${Timeout}s"
}

function Ensure-Levier {
    if ($LevierBin -and (Test-Path -LiteralPath $LevierBin)) {
        return $true
    }
    foreach ($candidate in @((Join-Path $Root "bin\levier.exe"), (Join-Path $Root "bin\levier"))) {
        if (Test-Path -LiteralPath $candidate) {
            $script:LevierBin = $candidate
            return $true
        }
    }
    $command = Get-Command levier -ErrorAction SilentlyContinue
    if ($command) {
        $script:LevierBin = $command.Source
        return $true
    }
    if (Get-Command go -ErrorAction SilentlyContinue) {
        $candidate = Join-Path $Root "bin\levier.exe"
        if ($DryRun) {
            Write-Info "  would build $candidate"
            $script:LevierBin = $candidate
            return $true
        }
        New-Item -ItemType Directory -Force -Path (Join-Path $Root "bin") | Out-Null
        & go build -o $candidate ./cmd/levier
        if ($LASTEXITCODE -ne 0) {
            return $false
        }
        $script:LevierBin = $candidate
        Write-Ok "built $candidate"
        return $true
    }
    return $false
}

function Start-Demo {
    Write-Step "Bootstrapping demo App"
    $credentials = Join-Path $Root "data\agent\credentials.json"
    if (Test-Path -LiteralPath $credentials) {
        Write-Ok "agent credentials already exist"
    } else {
        if (-not (Ensure-Levier)) {
            Fail "-Demo requires levier or Go to build it"
        }
        $adminToken = Get-EnvValue "LEVIER_ADMIN_TOKEN"
        if (-not $adminToken) {
            Fail "LEVIER_ADMIN_TOKEN is missing from $EnvFile"
        }
        if ($DryRun) {
            Write-Info "  would register counter-agent and write $credentials"
        } else {
            $previous = $env:LEVIER_ADMIN_TOKEN
            try {
                $env:LEVIER_ADMIN_TOKEN = $adminToken
                & $script:LevierBin app init --name "counter-agent" --server $LevierUrl --credentials-out $credentials --rotate --yes
                if ($LASTEXITCODE -ne 0) {
                    Fail "app init failed"
                }
            } finally {
                $env:LEVIER_ADMIN_TOKEN = $previous
            }
            Write-Ok "agent credentials created"
        }
    }
    Invoke-Compose -Arguments @("up", "-d", "agent")
    Write-Ok "agent container started"
}

function Test-RunnerRunning {
    if (-not (Test-Path -LiteralPath $RunnerPidFile)) { return $false }
    $pidText = (Get-Content -LiteralPath $RunnerPidFile -ErrorAction SilentlyContinue | Select-Object -First 1)
    if (-not $pidText) { return $false }
    return $null -ne (Get-Process -Id ([int]$pidText) -ErrorAction SilentlyContinue)
}

function Stop-Runner {
    if (-not (Test-RunnerRunning)) {
        Remove-Item -LiteralPath $RunnerPidFile -Force -ErrorAction SilentlyContinue
        return
    }
    $pidText = Get-Content -LiteralPath $RunnerPidFile | Select-Object -First 1
    $runnerPid = [int]$pidText
    Write-Step "Stopping host runner (pid $runnerPid)"
    if ($DryRun) {
        Write-Info "  would stop pid $runnerPid"
        return
    }
    Stop-Process -Id $runnerPid -ErrorAction SilentlyContinue
    for ($index = 0; $index -lt 10; $index++) {
        if (-not (Get-Process -Id $runnerPid -ErrorAction SilentlyContinue)) { break }
        Start-Sleep -Seconds 1
    }
    if (Get-Process -Id $runnerPid -ErrorAction SilentlyContinue) {
        Stop-Process -Id $runnerPid -Force -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath $RunnerPidFile -Force -ErrorAction SilentlyContinue
    Write-Ok "host runner stopped"
}

function Start-Runner {
    Write-Step "Starting host runner"
    if (-not (Ensure-Levier)) {
        Fail "-Mode host requires levier or Go to build it"
    }
    $config = if ([System.IO.Path]::IsPathRooted($RunnerConfig)) { $RunnerConfig } else { Join-Path $Root $RunnerConfig }
    if (-not (Test-Path -LiteralPath $config)) {
        Fail "runner config not found: $config (create runner.yaml with approved specs first)"
    }
    if (Test-RunnerRunning) {
        $pidText = Get-Content -LiteralPath $RunnerPidFile | Select-Object -First 1
        Write-Ok "host runner already running (pid $pidText)"
        return
    }
    $token = Get-EnvValue "LEVIER_RUNNER_TOKEN"
    if (-not $token) {
        Fail "LEVIER_RUNNER_TOKEN is missing from $EnvFile"
    }
    if ($DryRun) {
        Write-Info "  would start host runner with $config"
        return
    }
    New-Item -ItemType Directory -Force -Path (Split-Path $RunnerTokenFile) | Out-Null
    New-Item -ItemType Directory -Force -Path (Split-Path $RunnerLog) | Out-Null
    [System.IO.File]::WriteAllText($RunnerTokenFile, "$token`n", (New-Object System.Text.UTF8Encoding($false)))
    Protect-SecretFile $RunnerTokenFile

    $arguments = @(
        "runner",
        "--config", "`"$config`"",
        "--server", $LevierUrl,
        "--token-file", "`"$RunnerTokenFile`"",
        "--log-file", "`"$RunnerLog`""
    )
    $process = Start-Process -FilePath $script:LevierBin -ArgumentList $arguments `
        -WindowStyle Hidden -PassThru `
        -RedirectStandardOutput $RunnerOutLog `
        -RedirectStandardError $RunnerErrLog
    $process.Id | Set-Content -LiteralPath $RunnerPidFile
    Start-Sleep -Seconds 1
    if (-not (Get-Process -Id $process.Id -ErrorAction SilentlyContinue)) {
        if (Test-Path -LiteralPath $RunnerErrLog) {
            Get-Content -LiteralPath $RunnerErrLog -Tail 40 | Write-Host
        }
        Fail "host runner exited during startup"
    }
    Write-Ok "host runner started (pid $($process.Id))"
}

function Open-Console {
    if ($NoOpen) { return }
    if ($DryRun) {
        Write-Info "  would open $ConsoleUrl"
        return
    }
    try {
        Start-Process $ConsoleUrl | Out-Null
    } catch {
        Write-Info "open $ConsoleUrl in a browser"
    }
}

function Show-NextSteps {
    Write-Host ""
    Write-Host "Levier is ready." -ForegroundColor Green
    Write-Host "  Console:   $ConsoleUrl"
    Write-Host "  Admin API: $LevierUrl (loopback only)"
    Write-Host ""
    Write-Host "Next:"
    Write-Host "  levier model connect --url https://api.deepseek.com --key sk-... --model deepseek-chat"
    Write-Host "  levier init"
    Write-Host '  levier run "Add 2, then add 3, then read the counter." --with-app'
    Write-Host ""
    Write-Host "Useful:"
    Write-Host "  .\start.ps1 status"
    Write-Host "  .\start.ps1 logs -Follow"
    Write-Host "  .\start.ps1 down"
}

function Invoke-Up {
    Test-Docker
    Test-Ports
    Ensure-Env
    Build-Images

    Write-Step "Starting services"
    Set-Services
    if (Test-ComposeWait) {
        try {
            Invoke-Compose -Arguments (@("up", "-d", "--wait", "--wait-timeout", "$Timeout") + $script:Services)
        } catch {
            Fail-WithLogs $_.Exception.Message
        }
    } else {
        try {
            Invoke-Compose -Arguments (@("up", "-d") + $script:Services)
        } catch {
            Fail-WithLogs $_.Exception.Message
        }
    }
    Write-Ok "services started"

    Wait-Console
    if ($Demo) {
        Start-Demo
    }
    if ($Mode -eq "host") {
        Start-Runner
    }
    Open-Console
    Show-NextSteps
}

function Invoke-Down {
    Test-Docker
    if (-not (Test-Path -LiteralPath $EnvFile)) {
        Fail "missing $EnvFile; run .\start.ps1 first"
    }
    Stop-Runner
    if ($Volumes -and -not $Yes) {
        $answer = Read-Host 'This removes pgdata, session state and MCP sockets. Type "reset" to continue'
        if ($answer -ne "reset") { Fail "aborted" }
    }
    Write-Step "Stopping services"
    if ($Volumes) {
        Invoke-Compose -Arguments @("down", "--remove-orphans", "--volumes")
    } else {
        Invoke-Compose -Arguments @("down", "--remove-orphans")
    }
    Write-Ok "services stopped"
}

function Invoke-Status {
    Test-Docker
    if (-not (Test-Path -LiteralPath $EnvFile)) {
        Fail "missing $EnvFile; run .\start.ps1 first"
    }
    Write-Step "Service status"
    if ($DryRun) {
        Write-Info "  would show compose status"
    } else {
        Invoke-Compose -Arguments @("ps")
    }
    Write-Step "Readiness check"
    if ($DryRun) {
        Write-Info "  would check $ConsoleUrl/readyz"
    } elseif (Test-ConsoleReady) {
        Write-Ok "console ready: $ConsoleUrl"
    } else {
        Write-Warn "console is not ready: $ConsoleUrl"
    }
    if (Test-RunnerRunning) {
        $pidText = Get-Content -LiteralPath $RunnerPidFile | Select-Object -First 1
        Write-Ok "host runner running (pid $pidText)"
    } else {
        Write-Info "host runner not running"
    }
}

function Invoke-Logs {
    Test-Docker
    if (-not (Test-Path -LiteralPath $EnvFile)) {
        Fail "missing $EnvFile; run .\start.ps1 first"
    }
    $arguments = @("logs", "--tail=200")
    if ($Follow) { $arguments += "--follow" }
    if ($Remaining) { $arguments += $Remaining }
    Invoke-Compose -Arguments $arguments
}

function Invoke-Main {
    if ($Help) {
        Show-Help
        return
    }
    switch ($Command) {
        "help" { Show-Help }
        "up" { Invoke-Up }
        "down" { Invoke-Down }
        "reset" {
            $script:Volumes = $true
            Invoke-Down
        }
        "status" { Invoke-Status }
        "logs" { Invoke-Logs }
        default { Fail "unknown command: $Command" }
    }
}

try {
    Invoke-Main
} catch {
    Fail $_.Exception.Message
}

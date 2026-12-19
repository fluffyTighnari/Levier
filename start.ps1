# Levier — thin Windows source-checkout wrapper around the Levier CLI.
#
# Only locates/builds bin\levier.exe, translates legacy start-script arguments
# (docs/specs/CLI_PARADIGM.md §10 CLI-WRAP-004), and forwards stdio/exit code.
# All defaults, validation, confirmation and business behavior live in CLI.
# Copyright 2026 The Levier Authors.
$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $MyInvocation.MyCommand.Path

function Show-Usage {
    @"
Levier start (thin source-checkout wrapper)

Usage:
  .\start.ps1 [up|down|status|ps|logs|reset] [options]

Commands:
  up          Start the stack (default); forwards to levier up
  down        Stop the stack; forwards to levier down
  status      Show control-plane status; forwards to levier status
  ps          Show compose service status; forwards to levier ps
  logs [svc]  Show logs; forwards to levier logs
  reset       Remove volumes; forwards to levier down --volumes (confirmation handled by levier)
  help        Show this help

Options (only translated; no wrapper defaults):
  -DryRun, -NoOpen, -Build, -NoBuild, -Mode M, -RunnerConfig P,
  -Demo, -All, -Profile P, -EnvFile P, -Timeout D (up only),
  -AllowWeakSecrets, -Volumes (down/reset), -Yes (down/reset), -Follow (logs),
  -Verbose, -File P
  Both -Flag and --flag forms are accepted; value options also accept --flag=value.

See `levier help` and `levier up --help` for CLI options.
"@
}

function Fail-Usage([string]$Message) {
    [Console]::Error.WriteLine("start: $Message")
    [Console]::Error.WriteLine("")
    [Console]::Error.WriteLine((Show-Usage))
    exit 2
}

$Command = ""
$DryRun = $false; $NoOpen = $false; $Build = $false; $NoBuild = $false
$Demo = $false; $All = $false; $AllowWeak = $false
$Volumes = $false; $Yes = $false; $Follow = $false; $Verbose = $false
$Mode = ""; $RunnerConfig = ""; $ProfileNames = @(); $EnvFile = ""; $Timeout = ""
$File = ""
$LogServices = @()

$script:index = 0
$script:cliArgs = @($args)

function Next-Value([string]$FlagName, $InlineValue, [bool]$HasInline) {
    if ($HasInline) {
        $value = [string]$InlineValue
    } else {
        if ($script:index + 1 -ge $script:cliArgs.Count) { Fail-Usage "$FlagName requires a value" }
        $script:index++
        $value = [string]$script:cliArgs[$script:index]
    }
    if ([string]::IsNullOrEmpty($value)) { Fail-Usage "$FlagName requires a non-empty value" }
    return $value
}

function Switch-Value([string]$Raw, $InlineValue, [bool]$HasInline) {
    if (-not $HasInline) { return $true }
    switch (([string]$InlineValue).ToLowerInvariant()) {
        "true" { return $true }
        "false" { return $false }
        default { Fail-Usage "invalid boolean value for ${Raw}: $InlineValue (use true or false)" }
    }
}

while ($script:index -lt $script:cliArgs.Count) {
    $raw = [string]$script:cliArgs[$script:index]
    $inline = $null
    $hasInline = $false
    if ($raw -match '^(?:--?)([A-Za-z][A-Za-z0-9-]*)[:=](.*)$') {
        $name = $Matches[1].ToLowerInvariant()
        $inline = $Matches[2]
        $hasInline = $true
    } elseif ($raw -match '^(?:--?)([A-Za-z][A-Za-z0-9-]*)$') {
        $name = $Matches[1].ToLowerInvariant()
    } else {
        $name = ""
    }

    if ($raw -eq "--") {
        $script:index++
        while ($script:index -lt $script:cliArgs.Count) {
            $item = [string]$script:cliArgs[$script:index]
            if ($Command -eq "logs") { $LogServices += $item } else { Fail-Usage "unexpected argument after --: $item" }
            $script:index++
        }
        continue
    } elseif ($name -in @("h", "help")) {
        if ($hasInline) { Fail-Usage "unknown option: $raw" }
        $Command = "help"
    }
    elseif ($name -in @("dryrun", "dry-run")) { $DryRun = Switch-Value $raw $inline $hasInline }
    elseif ($name -in @("noopen", "no-open")) { $NoOpen = Switch-Value $raw $inline $hasInline }
    elseif ($name -eq "build") { $Build = Switch-Value $raw $inline $hasInline }
    elseif ($name -in @("nobuild", "no-build")) { $NoBuild = Switch-Value $raw $inline $hasInline }
    elseif ($name -eq "demo") { $Demo = Switch-Value $raw $inline $hasInline }
    elseif ($name -eq "all") { $All = Switch-Value $raw $inline $hasInline }
    elseif ($name -in @("allowweaksecrets", "allow-weak-secrets")) { $AllowWeak = Switch-Value $raw $inline $hasInline }
    elseif ($name -eq "volumes") { $Volumes = Switch-Value $raw $inline $hasInline }
    elseif ($name -in @("yes", "y")) { $Yes = Switch-Value $raw $inline $hasInline }
    elseif ($name -in @("follow", "f")) { $Follow = Switch-Value $raw $inline $hasInline }
    elseif ($name -in @("verbose", "v")) { $Verbose = Switch-Value $raw $inline $hasInline }
    elseif ($name -eq "mode") { $Mode = Next-Value $raw $inline $hasInline }
    elseif ($name -in @("runnerconfig", "runner-config")) { $RunnerConfig = Next-Value $raw $inline $hasInline }
    elseif ($name -eq "profile") { $ProfileNames += (Next-Value $raw $inline $hasInline) }
    elseif ($name -in @("envfile", "env-file")) { $EnvFile = Next-Value $raw $inline $hasInline }
    elseif ($name -eq "timeout") { $Timeout = Next-Value $raw $inline $hasInline }
    elseif ($name -eq "file") { $File = Next-Value $raw $inline $hasInline }
    elseif ($name -ne "") {
        Fail-Usage "unknown option: $raw"
    } elseif ($raw.StartsWith("-")) {
        Fail-Usage "unknown option: $raw"
    } elseif ($raw -match '^(up|down|status|ps|logs|reset|help)$') {
        if ([string]::IsNullOrEmpty($Command)) { $Command = $raw }
        elseif ($Command -eq "logs") { $LogServices += $raw }
        else { Fail-Usage "unexpected argument: $raw" }
    } elseif ($raw -ne "--") {
        if ($Command -eq "logs") { $LogServices += $raw }
        else { Fail-Usage "unexpected argument: $raw" }
    }
    $script:index++
}

if ([string]::IsNullOrEmpty($Command)) { $Command = "up" }
if ($Command -eq "help") { Write-Host (Show-Usage); exit 0 }

if ($Command -ne "up") {
    if ($NoOpen) { Fail-Usage "-NoOpen is only valid for up" }
    if ($Build) { Fail-Usage "-Build is only valid for up" }
    if ($NoBuild) { Fail-Usage "-NoBuild is only valid for up" }
    if ($Mode) { Fail-Usage "-Mode is only valid for up" }
    if ($RunnerConfig) { Fail-Usage "-RunnerConfig is only valid for up" }
    if ($Demo) { Fail-Usage "-Demo is only valid for up" }
    if ($All) { Fail-Usage "-All is only valid for up" }
    if ($ProfileNames.Count -gt 0) { Fail-Usage "-Profile is only valid for up" }
    if ($Timeout) { Fail-Usage "-Timeout is only valid for up" }
    if ($AllowWeak) { Fail-Usage "-AllowWeakSecrets is only valid for up" }
}
if ($Command -notin @("down", "reset")) {
    if ($Volumes) { Fail-Usage "-Volumes is only valid for down/reset" }
    if ($Yes) { Fail-Usage "-Yes is only valid for down/reset" }
}
if ($Command -ne "logs") {
    if ($Follow) { Fail-Usage "-Follow is only valid for logs" }
    if ($LogServices.Count -gt 0) { Fail-Usage "log service names require the logs command" }
}
if ($Command -eq "status" -and ($File -or $EnvFile)) {
    Fail-Usage "-File/-EnvFile are not valid for status"
}
if ($Command -eq "status" -and $DryRun) {
    Fail-Usage "-DryRun is not supported by status"
}

# reset is exactly `down --volumes`; keep all down options translated.
if ($Command -eq "reset") {
    $Command = "down"
    $Volumes = $true
}

$LevierArgs = [System.Collections.Generic.List[string]]::new()
$LevierArgs.Add($Command)
switch ($Command) {
    "up" {
        if ($File) { $LevierArgs.Add("--file"); $LevierArgs.Add($File) }
        if ($EnvFile) { $LevierArgs.Add("--env-file"); $LevierArgs.Add($EnvFile) }
        if ($ProfileNames.Count -gt 0) { $LevierArgs.Add("--profile"); $LevierArgs.Add(($ProfileNames -join ",")) }
        if ($Mode) { $LevierArgs.Add("--mode"); $LevierArgs.Add($Mode) }
        if ($RunnerConfig) { $LevierArgs.Add("--runner-config"); $LevierArgs.Add($RunnerConfig) }
        if ($Timeout) {
            $timeoutValue = $Timeout
            if ($timeoutValue -match '^\d+$') { $timeoutValue = "${timeoutValue}s" }
            $LevierArgs.Add("--timeout"); $LevierArgs.Add($timeoutValue)
        }
        if ($DryRun) { $LevierArgs.Add("--dry-run") }
        if ($NoOpen) { $LevierArgs.Add("--no-open") }
        if ($Build) { $LevierArgs.Add("--build") }
        if ($NoBuild) { $LevierArgs.Add("--no-build") }
        if ($Demo) { $LevierArgs.Add("--demo") }
        if ($All) { $LevierArgs.Add("--all") }
        if ($AllowWeak) { $LevierArgs.Add("--allow-weak-secrets") }
    }
    "down" {
        if ($File) { $LevierArgs.Add("--file"); $LevierArgs.Add($File) }
        if ($EnvFile) { $LevierArgs.Add("--env-file"); $LevierArgs.Add($EnvFile) }
        if ($DryRun) { $LevierArgs.Add("--dry-run") }
        if ($Volumes) { $LevierArgs.Add("--volumes") }
        if ($Yes) { $LevierArgs.Add("--yes") }
    }
    "ps" {
        if ($File) { $LevierArgs.Add("--file"); $LevierArgs.Add($File) }
        if ($EnvFile) { $LevierArgs.Add("--env-file"); $LevierArgs.Add($EnvFile) }
        if ($DryRun) { $LevierArgs.Add("--dry-run") }
    }
    "logs" {
        if ($File) { $LevierArgs.Add("--file"); $LevierArgs.Add($File) }
        if ($EnvFile) { $LevierArgs.Add("--env-file"); $LevierArgs.Add($EnvFile) }
        if ($DryRun) { $LevierArgs.Add("--dry-run") }
        if ($Follow) { $LevierArgs.Add("--follow") }
        if ($LogServices.Count -gt 0) {
            $LevierArgs.Add("--")
            foreach ($service in $LogServices) { $LevierArgs.Add($service) }
        }
    }
}

function Resolve-Levier {
    $candidates = @(
        (Join-Path $Root "bin\levier.exe"),
        (Join-Path $Root "bin\levier")
    )
    foreach ($candidate in $candidates) {
        if (Test-Path -LiteralPath $candidate -PathType Leaf) { return $candidate }
    }
    if (Get-Command go -ErrorAction SilentlyContinue) {
        if ($DryRun) {
            # A dry-run must not mutate the checkout by creating bin\levier.exe;
            # fall back to `go run` without producing a build artifact.
            return ""
        }
        $candidate = Join-Path $Root "bin\levier.exe"
        New-Item -ItemType Directory -Force -Path (Join-Path $Root "bin") | Out-Null
        Push-Location -LiteralPath $Root
        try {
            & go build -o $candidate ./cmd/levier
        } finally {
            Pop-Location
        }
        if ($LASTEXITCODE -ne 0) {
            [Console]::Error.WriteLine("start: failed to build $candidate")
            exit 1
        }
        return $candidate
    }
    $cmd = Get-Command levier -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    [Console]::Error.WriteLine("start: levier CLI not found; install levier or install Go to build ./cmd/levier")
    exit 1
}

function Format-VerboseCommand($Arguments) {
    $display = [System.Collections.Generic.List[string]]::new()
    $display.Add("levier")
    $redactNext = $false
    foreach ($item in $Arguments) {
        $text = [string]$item
        if ($redactNext) {
            $display.Add("'***'")
            $redactNext = $false
            continue
        }
        if ($text -ne "--allow-weak-secrets" -and $text -match '^(--?[a-z0-9-]*(?:token|key|secret|password|credentials)[a-z0-9-]*)$') {
            $display.Add($text)
            $redactNext = $true
            continue
        }
        if ($text -ne "--allow-weak-secrets=false" -and $text -notmatch '^--allow-weak-secrets=' -and $text -match '^(--?[a-z0-9-]*(?:token|key|secret|password|credentials)[a-z0-9-]*)=(.*)$') {
            $display.Add($Matches[1] + "=***")
            continue
        }
        $escaped = $text.Replace("'", "''")
        $display.Add("'$escaped'")
    }
    return "+ " + ($display -join " ")
}

$levierBin = Resolve-Levier
if ($Verbose) {
    [Console]::Error.WriteLine((Format-VerboseCommand $LevierArgs))
}
if ($levierBin) {
    & $levierBin @LevierArgs
} else {
    Push-Location -LiteralPath $Root
    try {
        & go run ./cmd/levier @LevierArgs
    } finally {
        Pop-Location
    }
}
exit $LASTEXITCODE

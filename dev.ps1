param(
    [switch]$Update,
    [switch]$NoWatch,
    [switch]$Check
)

$ErrorActionPreference = 'Stop'

if ($Check -and $Update) { throw '-Check and -Update cannot be combined.' }

function Invoke-ProjectCommand {
    param([string]$Executable, [string[]]$Arguments)
    & $Executable @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Executable failed with exit code $LASTEXITCODE."
    }
}

function New-LocalSecret {
    $bytes = New-Object byte[] 32
    $generator = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $generator.GetBytes($bytes) } finally { $generator.Dispose() }
    return ([BitConverter]::ToString($bytes)).Replace('-', '').ToLowerInvariant()
}

Push-Location $PSScriptRoot
try {
    if ($Update) {
        $changes = & git status --porcelain --untracked-files=no
        if ($LASTEXITCODE -ne 0) { throw 'Unable to inspect Git status.' }
        if ($changes) { throw 'Commit or stash tracked changes before using -Update.' }
        Invoke-ProjectCommand git @('pull', '--ff-only')
    }

    if (-not (Test-Path -LiteralPath '.env')) {
        if ($Check) { throw 'Missing .env. Run dev.ps1 to initialize local settings.' }
        $settings = "DB_PASSWORD=$(New-LocalSecret)`nMFA_KEY=$(New-LocalSecret)`nPAYMENTS_KEY=$(New-LocalSecret)`n"
        [System.IO.File]::WriteAllText((Join-Path $PSScriptRoot '.env'), $settings, (New-Object System.Text.UTF8Encoding $false))
        Write-Host 'Created local .env with random secrets.'
    }

    Invoke-ProjectCommand docker @('compose', 'config', '--quiet')
    if ($Check) {
        Write-Host 'Compose configuration is valid.'
        return
    }

    Invoke-ProjectCommand docker @('compose', 'up', '-d', '--build', '--wait', '--wait-timeout', '180')
    Write-Host 'Application: http://localhost:8080/login'
    if (-not $NoWatch) {
        $configuration = & docker compose config --format json
        if ($LASTEXITCODE -ne 0) { throw 'Unable to inspect Compose configuration.' }
        $parsed = $configuration | ConvertFrom-Json
        if ($parsed.services.web.develop.watch) {
            Write-Host 'Watching source changes. Press Ctrl+C to stop watching.'
            Invoke-ProjectCommand docker @('compose', 'watch', '--no-up', '--prune=false', 'web')
        } else {
            Write-Host 'No Compose watch rules configured. Run dev.ps1 again to rebuild after changes.'
        }
    }
} finally {
    Pop-Location
}

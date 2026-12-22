# Execute the published PowerShell blocks using synthetic files and stub commands only.
$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../..')).Path
function Read-Blocks([string]$path) {
    $source = [IO.File]::ReadAllText((Join-Path $repo $path))
    [regex]::Matches($source, '(?ms)^```powershell\r?\n(.*?)^```[ \t]*\r?$') | ForEach-Object { $_.Groups[1].Value }
}
function One($items) {
    if (@($items).Count -ne 1) { throw 'Expected exactly one example' }
    return @($items)[0]
}
function Require($ok, [string]$message) { if (-not $ok) { throw $message } }
function MustFail([scriptblock]$block, [string]$message) {
    try { & $block } catch { return }
    throw $message
}

$blocks = @(Read-Blocks 'docs/operations/docker/account-compose.md')
$createText = One ($blocks | Where-Object { $_.StartsWith('# Run this once') })
$loadFixture = [scriptblock]::Create((One ($blocks | Where-Object { $_.StartsWith('# In a new PowerShell') })))
$systemTemp = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$testRoot = Join-Path $systemTemp ('shuomi-runbook-test-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $testRoot -ErrorAction Stop | Out-Null
$originalLocal = $env:LOCALAPPDATA
Push-Location $testRoot
try {
    $env:LOCALAPPDATA = $testRoot
    # Only change test process environment. Refuse inherited project settings rather than use them.
    if (@(Get-ChildItem Env:ACCOUNT_*,Env:COMPOSE_* -ErrorAction SilentlyContinue).Count) { throw 'Run in a clean test shell' }
    $daily = Join-Path $testRoot '.env'
    [IO.File]::WriteAllText($daily, "COMPOSE_PROJECT_NAME=daily-canary`r`nACCOUNT_APPLICATION_PORT=37544`r`n")
    [IO.File]::WriteAllText((Join-Path $testRoot '.env.example'), 'example')
    $digest = (Get-FileHash $daily).Hash
    $script:occupied = 11111
    $script:dockerAttempts = 0
    function Get-NetTCPConnection { [CmdletBinding()]param([string]$State); [pscustomobject]@{ LocalPort = $script:occupied } }
    function icacls { $global:LASTEXITCODE = 0 }
    function docker {
        $script:dockerAttempts++
        $global:LASTEXITCODE = 0
        if ($args[0] -eq 'run') {
            Require (($args -join ' ') -like "*$($script:expectedProject)-*") 'Handoff selected a different volume'
            return
        }
        $prefix = @('compose', '-p', $script:expectedProject, '--env-file', $script:expectedEnv, '-f', 'docker-compose.yml')
        if ($script:expectedKind -eq 'issue36') { $prefix += @('-f', '../../../tools/dev/account-trials/docker-compose.issue36-trial.yml') }
        Require ($args.Count -gt $prefix.Count) 'Missing project arguments or command'
        Require (($args[0..($prefix.Count-1)] -join '|') -ceq ($prefix -join '|')) 'Wrong project, env or Compose file set'
        $remaining = $args[$prefix.Count..($args.Count-1)]
        Require (-not ($remaining -contains '-f' -or $remaining -contains '--env-file' -or $remaining -contains '-p')) 'Unexpected target override'
        $script:seen += ($remaining -join ' ')
    }
    $paths = @{}
    foreach ($kind in @('issue36', 'minimal')) {
        $new = [scriptblock]::Create($createText.Replace("= 'issue36'  # choose", "= '$kind'  # choose"))
        . $new | Out-Null
        $script:expectedKind = $kind
        $script:expectedEnv = (Get-Item -LiteralPath $fixtureEnv).FullName
        $script:expectedProject = $project
        $paths[$kind] = $fixtureEnv
        $saved = (Get-FileHash $fixtureEnv).Hash
        $firstPort = if ($kind -eq 'issue36') { 24443 } else { 25443 }
        Require (([IO.File]::ReadAllLines($fixtureEnv)) -contains "ACCOUNT_IDENTITY_PORT=$firstPort") 'Fixture used wrong port set'
        $script:seen = @()
        foreach ($attempt in 1..2) {
            $project = $null; $fixtureKind = $null; $fixtureCompose = $null
            . $loadFixture
            Require ($fixtureKind -ceq $kind -and $project -ceq $script:expectedProject) 'Could not restore saved selection'
        }
        foreach ($text in $blocks | Where-Object { $_.StartsWith("if (`$fixtureKind -ne '$kind')") }) {
            . ([scriptblock]::Create($text)) | Out-Null
        }
        foreach ($verb in @('config --quiet', 'up *', 'stop', 'ps')) {
            Require (@($script:seen | Where-Object { $_ -like $verb }).Count -gt 0) "Expected $kind $verb example"
        }
        if ($kind -eq 'minimal') {
            foreach ($verb in @('logs *', '--profile acceptance run *', 'exec *', 'cp *')) {
                Require (@($script:seen | Where-Object { $_ -like $verb }).Count -gt 0) "Missing $verb example"
            }
        }
        Require ((Get-FileHash $fixtureEnv).Hash -ceq $saved) 'Fixture env changed during operation or restart'
        Require ((Get-FileHash $daily).Hash -ceq $digest) 'Daily env changed'
    }
    Require ($paths['issue36'] -ne $paths['minimal']) 'The two trials shared an env file'
    $before = $script:dockerAttempts
    $env:COMPOSE_PROJECT_NAME = 'unrelated-process-project'
    try { MustFail { . $loadFixture } 'Accepted an inherited project override' } finally { Remove-Item -LiteralPath Env:COMPOSE_PROJECT_NAME }
    $fixtureEnv = $daily
    MustFail { . $loadFixture } 'Accepted the daily env as a fixture'
    $script:occupied = 24443
    MustFail { . ([scriptblock]::Create($createText)) } 'Accepted an occupied fixture port'
    foreach ($guide in @('acquisition-compose', 'referrals-compose', 'zitadel')) {
        $snippet = One ((Read-Blocks "tools/dev/$guide/README.md") | Where-Object { $_ -match '(?m)^New-Item -ItemType File -Path \.env ' })
        MustFail { . ([scriptblock]::Create($snippet)) } "Overwrote an existing $guide environment"
        Require ((Get-FileHash $daily).Hash -ceq $digest) "$guide changed existing env"
    }
    Require ($before -eq $script:dockerAttempts) 'A rejected selection still called Docker'
    Write-Output 'PASS: 2 separate fixture envs; create/reopen/start/retain; refused daily env, occupied port and 3 existing trial envs. No Docker or credential access.'
} finally {
    Pop-Location
    $env:LOCALAPPDATA = $originalLocal
    $resolved = [IO.Path]::GetFullPath($testRoot)
    if ([IO.Path]::GetDirectoryName($resolved) -eq $systemTemp.TrimEnd([IO.Path]::DirectorySeparatorChar) -and [IO.Path]::GetFileName($resolved) -match '^shuomi-runbook-test-[0-9a-f]{32}$') {
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}

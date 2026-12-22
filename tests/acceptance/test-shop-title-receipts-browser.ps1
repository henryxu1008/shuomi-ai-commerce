# opt-in Windows/Docker Desktop acceptance. Never uses a pre-existing database.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (-not $IsWindows) { throw 'Windows with Docker Desktop and Edge is required.' }
$repo = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
$ui = Join-Path $repo 'web/listingkit-ui'
foreach ($dir in @($repo, $ui)) {
    if (Get-ChildItem -LiteralPath $dir -Force -File | Where-Object Name -Match '^\.env($|\.(local|development($|\.local$)))') {
        throw 'Use an isolated checkout without dotenv files.'
    }
}
if (-not (Test-Path -LiteralPath (Join-Path $ui 'node_modules/next/package.json'))) {
    throw 'Install the pinned UI dependencies from the lockfile first.'
}
$label = 'shuomi-title-qa-' + [Guid]::NewGuid().ToString('N')
$run = Join-Path ([System.IO.Path]::GetTempPath()) $label
if (Test-Path -LiteralPath $run) { throw 'Unexpected existing test directory.' }
New-Item -ItemType Directory -Path $run | Out-Null
$run = (Resolve-Path -LiteralPath $run).Path
$password = [Guid]::NewGuid().ToString('N')
$engine = 'npipe:////./pipe/dockerDesktopLinuxEngine'
$container = $null
$env:SHUOMI_TITLE_QA_RUN = $run
$env:SHUOMI_TITLE_QA_TEST_BINARY = Join-Path $run 'title-receipts.test.exe'
$env:GOPROXY = 'off'
$env:GOSUMDB = 'off'
Push-Location -LiteralPath $repo
try {
    go test -c -o $env:SHUOMI_TITLE_QA_TEST_BINARY ./internal/app/httpapi
    if ($LASTEXITCODE -ne 0) { throw 'Test build failed.' }
    $container = docker --host $engine run --rm -d --pull never --name $label --label "com.shuomi.qa.title=$label" -e POSTGRES_USER=issue398_owner -e "POSTGRES_PASSWORD=$password" -p '127.0.0.1::5432' postgres:17.2-alpine
    if ($LASTEXITCODE -ne 0 -or $container -notmatch '^[a-f0-9]{64}$') { throw 'Isolated PostgreSQL did not start.' }
    $published = docker --host $engine port $container '5432/tcp'
    if ($published -notmatch '^127\.0\.0\.1:(\d+)$') { throw 'Isolated PostgreSQL must bind loopback only.' }
    $port = $Matches[1]
    $ready = $false
    for ($i=0; $i -lt 40; $i++) {
        docker --host $engine exec $container pg_isready -U issue398_owner | Out-Null
        if ($LASTEXITCODE -eq 0) { $ready = $true; break }
        Start-Sleep -Milliseconds 500
    }
    if (-not $ready) { throw 'Isolated PostgreSQL did not become ready.' }
    $env:ISSUE398_TEST_DSN = "host=127.0.0.1 port=$port dbname=postgres user=issue398_owner password=$password sslmode=disable"
    node (Join-Path $ui 'scripts/shop-title-receipts-browser.mjs')
    if ($LASTEXITCODE -ne 0) { throw 'Isolated browser receipt acceptance failed.' }
} finally {
    Pop-Location
    if ($container -and $container -match '^[a-f0-9]{64}$') {
        $owner = docker --host $engine inspect $container --format '{{index .Config.Labels "com.shuomi.qa.title"}}'
        if ($LASTEXITCODE -eq 0 -and $owner -eq $label) { docker --host $engine stop $container | Out-Null }
    }
    $parent = (Resolve-Path -LiteralPath ([System.IO.Path]::GetTempPath())).Path
    if ((Split-Path -Parent $run) -eq $parent -and (Split-Path -Leaf $run) -eq $label) {
        Remove-Item -LiteralPath $run -Recurse -Force
    }
}

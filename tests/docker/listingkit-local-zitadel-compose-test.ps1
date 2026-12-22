$ErrorActionPreference = 'Stop'

$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../..')).Path
$envFile = Join-Path $root 'tools/dev/zitadel/.env.example'
$compose = Join-Path $root 'tools/dev/zitadel/docker-compose.yml'
$yudao = Join-Path $root 'tools/dev/zitadel/docker-compose.yudao-db.yml'
$base = docker compose --env-file $envFile -f $compose config | Out-String
if ($base -match 'docker_yudao-network') { throw 'base Compose must not require docker_yudao-network' }
if ($base -notmatch 'postgres:') { throw 'base Compose must include local postgres' }

$overlay = docker compose --env-file $envFile -f $compose -f $yudao config | Out-String
if ($overlay -notmatch 'docker_yudao-network') { throw 'Yudao overlay must opt in to docker_yudao-network' }

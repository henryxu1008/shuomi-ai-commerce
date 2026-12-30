$ErrorActionPreference = 'Stop'
$version = '5.7.1'
if (-not (Get-Module -ListAvailable Pester | Where-Object Version -EQ $version)) {
    if (-not $env:RUNNER_TEMP) { throw "Install Pester $version to run the Windows contracts" }
    $directory = Join-Path $env:RUNNER_TEMP ([guid]::NewGuid().ToString('N'))
    $archive = Join-Path $directory 'Pester.zip'
    New-Item -ItemType Directory -Path $directory | Out-Null
    Invoke-WebRequest "https://www.powershellgallery.com/api/v2/package/Pester/$version" -OutFile $archive
    if ((Get-FileHash -LiteralPath $archive).Hash -ne '4A27904C6814A5FBE4758F8E49861F6A1994AEE77B71165A5C43C0371BA6C580') {
        throw 'Unexpected Pester archive'
    }
    Expand-Archive -LiteralPath $archive -DestinationPath (Join-Path $directory 'Pester')
    Import-Module (Join-Path $directory 'Pester/Pester.psd1') -RequiredVersion $version
} else {
    Import-Module Pester -RequiredVersion $version
}

$files = @(Get-ChildItem (Join-Path $PSScriptRoot '../../tests/scripts') -Filter '*.Tests.ps1' -File -Recurse)
if (-not $files) { throw 'No Windows contracts discovered' }
$result = Invoke-Pester -Path $files.FullName -Output Detailed -PassThru
if ($result.Result -ne 'Passed' -or $result.Containers.Count -ne $files.Count -or
    $result.TotalCount -ne $result.PassedCount -or ($result.Containers | Where-Object TotalCount -EQ 0)) {
    throw 'Every Windows test file must run and every discovered case must pass'
}

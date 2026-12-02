# Run on the disposable Windows CI worker with release fixtures served locally.
$ErrorActionPreference = 'Stop'
$root = Join-Path ([IO.Path]::GetTempPath()) ('aims-install-test-' + [Guid]::NewGuid())
$originalPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$env:AIMS_BIN_DIR = Join-Path $root 'bin with spaces'
$env:AIMS_VERSION = 'v1.2.3'
$env:AIMS_HOME = Join-Path $root 'data'
$env:AIMS_NO_UPDATE_CHECK = '1'
$mirror = Join-Path $root 'mirror'
$installer = Join-Path $PSScriptRoot 'install.ps1'
$fixture = Join-Path $root 'aims.exe'
$archive = 'aims_1.2.3_windows_amd64.zip'
function Invoke-WebRequest {
    param([switch]$UseBasicParsing, [string]$Uri, [string]$OutFile)
    [IO.File]::Copy((Join-Path $mirror ([Uri]$Uri).Segments[-1]), $OutFile)
}
try {
    New-Item -ItemType Directory -Path $mirror -Force | Out-Null
    go build -o $fixture ./cmd/aims
    if ($LASTEXITCODE -ne 0) { throw 'fixture build failed' }
    Compress-Archive -LiteralPath $fixture -DestinationPath (Join-Path $mirror $archive)
    $sum = (Get-FileHash (Join-Path $mirror $archive)).Hash
    Set-Content -Encoding ascii -Path (Join-Path $mirror 'checksums.txt') -Value "$sum  $archive"
    & $installer
    $installed = Join-Path $env:AIMS_BIN_DIR 'aims.exe'
    $start = New-Object Diagnostics.ProcessStartInfo
    $start.FileName = $installed
    $start.Arguments = 'mcp'
    $start.UseShellExecute = $false
    $start.RedirectStandardInput = $true
    $start.RedirectStandardOutput = $true
    # Windows PowerShell's Process.StandardInput uses Console.InputEncoding.
    # MCP expects UTF-8 JSON lines without a byte-order mark.
    $previousEncoding = [Console]::InputEncoding
    try {
        [Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
        $running = [Diagnostics.Process]::Start($start)
    } finally {
        [Console]::InputEncoding = $previousEncoding
    }
    try {
        $running.StandardInput.WriteLine('{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"installer-test","version":"1.0.0"}}}')
        $response = $running.StandardOutput.ReadLineAsync()
        if (!$response.Wait(10000) -or !$response.Result -or (ConvertFrom-Json $response.Result).id -ne 1) {
            throw 'fixture MCP server did not initialize before upgrade'
        }
        & $installer
        if ($running.HasExited) { throw 'upgrade interrupted the existing CLI process' }
    } finally {
        $running.StandardInput.Close()
        if (!$running.WaitForExit(5000)) { $running.Kill(); $running.WaitForExit() }
        $running.Dispose()
    }
    if ((Get-FileHash $fixture).Hash -ne (Get-FileHash $installed).Hash) { throw 'incorrect installed CLI' }
    [IO.File]::AppendAllText((Join-Path $mirror $archive), 'damaged fixture')
    $rejected = $false
    try { & $installer } catch { $rejected = $_.Exception.Message -like '*checksum mismatch*' }
    if (!$rejected -or (Get-FileHash $fixture).Hash -ne (Get-FileHash $installed).Hash) {
        throw 'damaged release was accepted or replaced the working CLI'
    }
} finally {
    [Environment]::SetEnvironmentVariable('Path', $originalPath, 'User')
    if (Test-Path -LiteralPath $root) { Remove-Item -LiteralPath $root -Recurse -Force }
}

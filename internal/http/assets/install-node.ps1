# Portlyn node agent installer for Windows. Run it as administrator:
#   & ([scriptblock]::Create((irm https://<portlyn-host>/install.ps1))) -Token <ENROLLMENT_TOKEN>
#   & ([scriptblock]::Create((irm https://<portlyn-host>/install.ps1))) -Uninstall
param(
  [string]$Token = '',
  [string]$Name = '',
  [string]$Api = '__API_BASE__',
  [string]$DownloadBase = '__DOWNLOAD_BASE__',
  [switch]$Uninstall
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$installed = Join-Path $env:ProgramFiles 'Portlyn\portlyn-nodeagent.exe'
if ($Uninstall) {
  if (-not (Test-Path $installed)) { Write-Host 'The node agent is not installed.'; return }
  & $installed service uninstall
  if ($LASTEXITCODE -ne 0) { throw 'the node agent was not removed' }
  return
}
if (-not $Token) { throw 'missing -Token. Create an install command in Portlyn under Nodes.' }

# The digest is pinned here, so cosign is checked against a value that does not
# come from the release channel it is about to verify.
$cosignUrl = 'https://github.com/sigstore/cosign/releases/download/v2.6.5/cosign-windows-amd64.exe'
$cosignSha = '19ec346d0050f59ffad9694da97ef9704be34ec60ddc41c5f1d16d8619385825'
$identity = '^https://github\.com/Portlyn/Portlyn/\.github/workflows/release\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'

$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$asset = "portlyn-nodeagent-windows-$arch.exe"
$release = "$DownloadBase/latest/download"
$work = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
New-Item -ItemType Directory $work | Out-Null
try {
  function Get-File($url, $file) {
    $target = Join-Path $work $file
    Invoke-WebRequest -UseBasicParsing $url -OutFile $target
    return $target
  }
  function Test-Sha($file, $expected) {
    return (Get-FileHash -Algorithm SHA256 $file).Hash -eq $expected
  }

  Write-Host "Downloading $asset"
  $program = Get-File "$release/$asset" $asset
  $sums = Get-File "$release/checksums.txt" 'checksums.txt'
  $signature = Get-File "$release/checksums.txt.sig" 'checksums.txt.sig'
  $certificate = Get-File "$release/checksums.txt.pem" 'checksums.txt.pem'
  $cosign = Get-File $cosignUrl 'cosign.exe'
  if (-not (Test-Sha $cosign $cosignSha)) { throw 'cosign does not match its pinned digest' }

  & $cosign verify-blob --certificate $certificate --signature $signature --certificate-identity-regexp $identity `
    --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' --certificate-github-workflow-repository 'Portlyn/Portlyn' `
    --certificate-github-workflow-trigger push $sums
  if ($LASTEXITCODE -ne 0) { throw 'the signature of the release is not valid' }
  $expected = Get-Content $sums | Where-Object { $_ -match " \*?$([regex]::Escape($asset))$" } | ForEach-Object { ($_ -split '\s+')[0] } | Select-Object -First 1
  if (-not $expected -or -not (Test-Sha $program $expected)) { throw "$asset does not match its checksum" }

  $arguments = @('service', 'install', '--api', $Api, '--token', $Token)
  if ($Name) { $arguments += @('--name', $Name) }
  & $program @arguments
  if ($LASTEXITCODE -ne 0) { throw 'the service was not installed' }
} finally {
  Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}

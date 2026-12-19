param(
  [Parameter(Mandatory = $true)]
  [string]$ExePath
)

$ErrorActionPreference = "Stop"

$baseTemp = $env:RUNNER_TEMP
if ([string]::IsNullOrWhiteSpace($baseTemp)) {
  $baseTemp = [System.IO.Path]::GetTempPath()
}
$smokeAppData = Join-Path $baseTemp "smoke-appdata"
if (Test-Path $smokeAppData) {
  Remove-Item -Recurse -Force $smokeAppData
}
New-Item -ItemType Directory -Force $smokeAppData | Out-Null
$env:APPDATA = $smokeAppData

$proc = Start-Process -FilePath $ExePath -ArgumentList "--once","--tier=light","--no-elevate" -PassThru
if (-not $proc.WaitForExit(30000)) {
  $proc.Kill()
  Write-Error "Smoke test timed out after 30s"
  exit 1
}
if ($proc.ExitCode -ne 0) {
  Write-Error "Smoke test exited with code $($proc.ExitCode)"
  exit 1
}

$histPath = Join-Path $smokeAppData "MemoryOptimizer\history.jsonl"
if (-not (Test-Path $histPath)) {
  Write-Error "Expected history file not created: $histPath"
  exit 1
}
$lines = @(Get-Content $histPath | Where-Object { $_.Trim() -ne "" })
if ($lines.Count -lt 1) {
  Write-Error "history.jsonl is empty"
  exit 1
}
$entry = $lines[-1] | ConvertFrom-Json
if ($entry.tier -ne "light" -or $entry.verdict -ne "unknown") {
  Write-Error "Unexpected history entry: $($lines[-1])"
  exit 1
}

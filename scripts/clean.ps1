# Remove the dist/ build output. Idempotent.
$ErrorActionPreference = "Stop"

if (Test-Path dist) {
    Remove-Item -Recurse -Force dist
    Write-Host "Removed dist/"
} else {
    Write-Host "dist/ does not exist — nothing to clean"
}

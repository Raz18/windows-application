# build.ps1 — full pipeline: compile, hash, build MSI, sign, build Burn bundle, sign, manifest.
param([string]$LogLevel = "INFO")
$ErrorActionPreference = "Stop"

Push-Location (Join-Path $PSScriptRoot "..")
try {
    # 0. Prep output dir
    New-Item -ItemType Directory -Force dist | Out-Null

    # 1. Compile Go binary (unsigned per DESIGN_SPEC §4)
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    go build -ldflags="-s -w" -o dist\agent.exe .\cmd\agent
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }

    # 2. Hash binary → manifest.csv (overwrite)
    Get-FileHash dist\agent.exe -Algorithm SHA256 |
        Select-Object Hash, Path |
        Export-Csv dist\manifest.csv -NoTypeInformation

    # 3. Resolve signing cert (fail fast if missing)
    $cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
        Where-Object Subject -eq "CN=1stProtect PoC Signing" |
        Select-Object -First 1
    if (-not $cert) { throw "No signing cert found — run .\scripts\generate-cert.ps1 first" }

    # 4. Build MSI
    wix build installer\Package.wxs -o dist\agent.msi
    if ($LASTEXITCODE -ne 0) { throw "wix build (MSI) failed" }

    # 5. Sign MSI
    $sigMsi = Set-AuthenticodeSignature -FilePath dist\agent.msi -Certificate $cert `
        -TimestampServer "http://timestamp.digicert.com"
    if ($sigMsi.Status -ne 'Valid') { throw "MSI signing failed: $($sigMsi.Status) — $($sigMsi.StatusMessage)" }

    # 6. Build Burn bundle EXE
    wix build installer\Bundle.wxs -o dist\agent-setup.exe
    if ($LASTEXITCODE -ne 0) { throw "wix build (Bundle) failed" }

    # 7. Sign EXE
    $sigExe = Set-AuthenticodeSignature -FilePath dist\agent-setup.exe -Certificate $cert `
        -TimestampServer "http://timestamp.digicert.com"
    if ($sigExe.Status -ne 'Valid') { throw "EXE signing failed: $($sigExe.Status) — $($sigExe.StatusMessage)" }

    # 8. Append final hashes + export public cert
    Get-FileHash dist\agent.msi, dist\agent-setup.exe -Algorithm SHA256 |
        Select-Object Hash, Path |
        Export-Csv dist\manifest.csv -Append -NoTypeInformation

    Export-Certificate -Cert $cert -FilePath dist\codesign-public.cer | Out-Null

    $count = (Get-ChildItem dist -File).Count
    Write-Host "Build complete: $count artifact(s) in dist\"
} finally {
    Pop-Location
}

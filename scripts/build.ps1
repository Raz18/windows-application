# build.ps1 - full pipeline: compile, hash, build MSI, sign, build Burn bundle, sign, manifest.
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
    if (-not $cert) { throw "No signing cert found - run .\scripts\generate-cert.ps1 first" }

    # 4. Build MSI (Util extension required for Rule #8 ServiceFailureActions).
    #    -arch x64 is REQUIRED even though Package.wxs uses ProgramFiles64Folder:
    #    without it WiX builds a 32-bit MSI and Windows Installer silently
    #    redirects the folder reference to %ProgramFiles(x86)%, which violates
    #    the integration contract (§4 says %ProgramFiles%). Phase 4 testing
    #    caught this the first time the tests asserted the binary path.
    wix build installer\Package.wxs -ext WixToolset.Util.wixext -arch x64 -o dist\agent.msi
    if ($LASTEXITCODE -ne 0) { throw "wix build (MSI) failed" }

    # 5. Sign MSI
    $sigMsi = Set-AuthenticodeSignature -FilePath dist\agent.msi -Certificate $cert `
        -TimestampServer "http://timestamp.digicert.com"
    # Accept 'Valid' (trusted chain) OR 'UnknownError' (signed OK, self-signed root not in trust store - PoC expected).
    # Reject anything else (HashMismatch, NotSigned, etc).
    if ($sigMsi.Status -notin @('Valid', 'UnknownError')) { throw "MSI signing failed: $($sigMsi.Status) - $($sigMsi.StatusMessage)" }
    if (-not $sigMsi.SignerCertificate) { throw "MSI signing produced no SignerCertificate" }

    # 6. Build Burn bundle EXE (BootstrapperApplications extension provides bal: namespace)
    wix build installer\Bundle.wxs -ext WixToolset.BootstrapperApplications.wixext -o dist\agent-setup.exe
    if ($LASTEXITCODE -ne 0) { throw "wix build (Bundle) failed" }

    # 7. Sign EXE
    $sigExe = Set-AuthenticodeSignature -FilePath dist\agent-setup.exe -Certificate $cert `
        -TimestampServer "http://timestamp.digicert.com"
    if ($sigExe.Status -notin @('Valid', 'UnknownError')) { throw "EXE signing failed: $($sigExe.Status) - $($sigExe.StatusMessage)" }
    if (-not $sigExe.SignerCertificate) { throw "EXE signing produced no SignerCertificate" }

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

# generate-cert.ps1 - creates a self-signed code-signing cert for the 1stProtect PoC.
#
# Scope:
#   1. Creates cert in Cert:\CurrentUser\My (signing identity used by build.ps1).
#   2. Exports the public portion to dist\codesign-public.cer.
#   3. Imports the public cert into Cert:\LocalMachine\Root AND
#      Cert:\LocalMachine\TrustedPublisher.
#
# Why LocalMachine trust is REQUIRED (not just CurrentUser):
#   When Windows Installer runs a per-machine MSI, the install executes under the
#   SYSTEM account (not the invoking user). SYSTEM does not see the invoking
#   user's CurrentUser trust store; it only sees LocalMachine. Without
#   LocalMachine\Root + TrustedPublisher entries, the SYSTEM-context MSI install
#   rejects the self-signed signature as untrusted and fails with
#   ERROR_INSTALL_PACKAGE_REJECTED (1625). This was runtime-verified during
#   Phase 3 exit-gate testing.
#
# Elevation requirement:
#   This script requires Administrator. LocalMachine-scope cert store writes fail
#   silently or with access-denied under non-elevated PowerShell. We fail fast
#   at the top of the script rather than limping along.
#
# NOT handled here (operational, README-documented):
#   - Windows Defender exclusion for the project directory. Self-signed MSIs
#     lack SmartScreen reputation and may be quarantined; that is a per-host
#     Defender/AppControl decision, not a cert-trust decision.
#
# WARNING: PoC only. Do NOT use this cert for production artifacts.

$ErrorActionPreference = "Stop"

# --- Elevation check --------------------------------------------------------
$principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw "generate-cert.ps1 requires an elevated PowerShell. LocalMachine-scope cert trust writes fail without admin. Re-run from 'Run as administrator'."
}

$subject   = "CN=1stProtect PoC Signing"
$certDir   = Join-Path $PSScriptRoot "..\dist"
$certFile  = Join-Path $certDir "codesign-public.cer"

# --- Step 1: create (or reuse) the signing cert in CurrentUser\My -----------
$cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
    Where-Object Subject -eq $subject |
    Select-Object -First 1

if ($cert) {
    Write-Host "Signing cert already present in CurrentUser\My (thumbprint: $($cert.Thumbprint))."
} else {
    $params = @{
        Subject           = $subject
        Type              = "CodeSigningCert"
        KeyUsage          = "DigitalSignature"
        KeyAlgorithm      = "RSA"
        KeyLength         = 2048
        CertStoreLocation = "Cert:\CurrentUser\My"
    }
    $cert = New-SelfSignedCertificate @params
    Write-Host "Created signing cert in CurrentUser\My (thumbprint: $($cert.Thumbprint))."
}

# --- Step 2: export public cert to dist\codesign-public.cer ----------------
# build.ps1 will overwrite this later with the same content; both paths are idempotent.
New-Item -ItemType Directory -Force -Path $certDir | Out-Null
Export-Certificate -Cert $cert -FilePath $certFile | Out-Null
Write-Host "Exported public cert to $certFile."

# --- Step 3: import into LocalMachine trust stores --------------------------
# Import-Certificate is idempotent: re-importing the same cert succeeds without duplicating.
Import-Certificate -FilePath $certFile -CertStoreLocation Cert:\LocalMachine\Root | Out-Null
Import-Certificate -FilePath $certFile -CertStoreLocation Cert:\LocalMachine\TrustedPublisher | Out-Null
Write-Host "Trusted cert in LocalMachine\Root and LocalMachine\TrustedPublisher."

Write-Host "Done. build.ps1 can now sign artifacts, and SYSTEM-context MSI install will trust them."

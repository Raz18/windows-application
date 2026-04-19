# generate-cert.ps1 — creates a self-signed code-signing cert in CurrentUser\My.
# WARNING: PoC only. Do NOT use this cert for production artifacts.
$ErrorActionPreference = "Stop"

$subject = "CN=1stProtect PoC Signing"

$existing = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
    Where-Object Subject -eq $subject |
    Select-Object -First 1

if ($existing) {
    Write-Host "Signing cert already present (thumbprint: $($existing.Thumbprint)) — leaving it in place."
    return
}

$params = @{
    Subject           = $subject
    Type              = "CodeSigningCert"
    KeyUsage          = "DigitalSignature"
    KeyAlgorithm      = "RSA"
    KeyLength         = 2048
    CertStoreLocation = "Cert:\CurrentUser\My"
}
$cert = New-SelfSignedCertificate @params
Write-Host "Created code-signing cert with thumbprint: $($cert.Thumbprint)"

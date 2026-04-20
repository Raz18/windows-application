# 1stProtect Agent

A Windows service written in Go 1.25, packaged as a signed MSI inside a WiX Burn EXE bootstrapper.
The service registers as `1stProtectAgent`, writes ISO-8601 timestamped logs to
`%ProgramData%\1stProtect\agent.log`, and serves a single HTTP `/health` endpoint on a
kernel-assigned ephemeral loopback port published via `port.txt`. End-to-end validation lives in
the [test framework repo](https://github.com/Raz18/first-protect-test-framework).

---

## 1. What It Is

A minimal-but-real Windows endpoint-style agent. The Go binary is the SUT; the WiX MSI registers
it as a service, writes the install marker and `LOG_LEVEL` to the registry, and configures SCM
recovery actions so the service restarts on failure. No remote management, no config file, no
log rotation. The agent does one thing — log heartbeats and answer `/health` — reliably enough
that the test framework proves install → validate → uninstall in 144 seconds.

## 2. Architecture

```
cmd/agent/main.go
        │
        │  svc.IsWindowsService() ? service path : console path
        ▼
internal/service/service_windows.go        ← OS glue: implements svc.Handler
        │
        │  Execute(args, req, changes)
        ▼
internal/agent/agent.go                    ← lifecycle composer
        ├─► internal/agent/config.go       ← LOG_LEVEL: registry → env → INFO default
        ├─► internal/agent/logger.go       ← timestamped, level-filtered file writer
        └─► internal/agent/http.go         ← 127.0.0.1:0 listener, /health, port.txt
```

Two internal packages, no more. `internal/agent/` is plain Go (the registry read in `config.go`
is the only Windows touch); `internal/service/service_windows.go` is the only file that imports
`golang.org/x/sys/windows/svc`. Split is structural: agent is what runs, service is what makes
it answer to SCM.

Lifecycle on start: load config (registry → env → `INFO` default) → open `agent.log` in
`O_APPEND|O_CREATE` (never `O_TRUNC`, per the log-persistence contract) → bind `127.0.0.1:0` →
write the kernel-assigned port to `port.txt` *synchronously* before the serve goroutine
dispatches → emit a heartbeat every 5 seconds. Stop cancels a single shared context; HTTP
`Shutdown(ctx)` finishes in-flight requests; shutdown target is under 2 seconds. Recovery
(restart-on-failure) is **not** in Go code — it lives in the MSI as a `<util:ServiceConfig>`
element with three retries at 5000ms each. SCM owns restarts; the agent has no opinion.

## 3. Build

### Prerequisites

Windows 10/11 x64, **Go 1.25+** (this is a hard pin — `golang.org/x/sys` requires 1.25 as its
minimum), .NET SDK 6+ (for the `wix` dotnet tool),
**WiX 5.0.2** with the `Util` and `BootstrapperApplications` extensions, PowerShell 5.1+. First
run of `generate-cert.ps1` requires an **elevated session** (writes to LocalMachine trust
stores). On hardened hosts add a Defender exclusion for the project directory — self-signed
signatures lack SmartScreen reputation and Defender can quarantine the MSI mid-install.

One-time tool setup:

```powershell
dotnet tool install --global wix --version 5.0.2
wix extension add -g WixToolset.Util.wixext
wix extension add -g WixToolset.BootstrapperApplications.wixext
.\scripts\generate-cert.ps1   # elevated; creates cert + imports to LocalMachine Root + TrustedPublisher
```

The LocalMachine imports are required because `msiexec` on a perMachine MSI elevates to
`SYSTEM`, which doesn't read CurrentUser stores.

### The pipeline

```powershell
.\scripts\build.ps1
```

One command, seven steps, all native Windows tooling: (1) `go build -ldflags="-s -w"` →
`dist\agent.exe`; (2) SHA-256 of the binary into `dist\manifest.csv`; (3)
`wix build installer\Package.wxs -arch x64` → `dist\agent.msi`; (4) `Set-AuthenticodeSignature`
on the MSI, timestamped against `http://timestamp.digicert.com`; (5)
`wix build installer\Bundle.wxs` → `dist\agent-setup.exe`; (6) sign the EXE; (7) append MSI/EXE
hashes to `manifest.csv` and export the public cert to `dist\codesign-public.cer`.

Five artifacts in `dist/` (gitignored): `agent.exe`, `agent.msi`, `agent-setup.exe`,
`manifest.csv`, `codesign-public.cer`.

## 4. Install / Uninstall

```powershell
# Install (elevated PowerShell)
msiexec /i dist\agent.msi /quiet LOG_LEVEL=DEBUG

# Uninstall (elevated PowerShell)
msiexec /x dist\agent.msi /quiet
```

`LOG_LEVEL` is a public MSI property accepting `DEBUG|INFO|WARN|ERROR` (default `INFO`). The
MSI persists the value to `HKLM\SOFTWARE\1stProtect\LogLevel`; the agent reads it once on
service start. No runtime reconfiguration — changes require MSI reinstall or registry edit +
`Restart-Service 1stProtectAgent`.

The log file at `%ProgramData%\1stProtect\agent.log` survives uninstall by design — endpoint
forensic pattern. The test framework's T5 asserts this.

## 5. Verify

```powershell
# Service is running and configured to auto-start
sc query 1stProtectAgent
sc qc 1stProtectAgent | Select-String "START_TYPE"

# Discover the ephemeral port
$port = Get-Content "$env:ProgramData\1stProtect\port.txt"

# Hit /health
Invoke-WebRequest "http://localhost:$port/health" | Select-Object -ExpandProperty Content
# → {"status":"Running"}
```

`Get-Content "$env:ProgramData\1stProtect\agent.log" -Tail 5` shows the ISO-8601 startup lines
plus the 5-second heartbeat cadence. For local development outside SCM, `agent.exe --console`
runs the same lifecycle with stdout attached — same logger, same HTTP server, same `port.txt`
write, only the SCM dispatch is skipped.

## 6. Integration Contract

The boundary between this repo and the [test framework](https://github.com/Raz18/first-protect-test-framework).
Reproduced verbatim in both READMEs. **Any change to the contract requires updating both
READMEs in the same commit.**

```
Service
  Name:                "1stProtectAgent"
  Display Name:        "1stProtect Agent"
  Start Type:          Automatic
  Recovery Actions:    Restart after 5000ms on 1st, 2nd, and 3rd failure
                       (configured in MSI via <util:ServiceConfig>)

Install Paths
  Binary:              %ProgramFiles%\1stProtect\agent.exe
  Log directory:       %ProgramData%\1stProtect\
  Log file:            %ProgramData%\1stProtect\agent.log
  Port file:           %ProgramData%\1stProtect\port.txt

Uninstall Behavior
  Removed:             Binary, service registration, registry install marker
  Preserved:           Log file at %ProgramData%\1stProtect\agent.log
                       (endpoint forensic pattern; asserted by framework T5)

Registry
  LOG_LEVEL value:     HKLM\SOFTWARE\1stProtect\LogLevel    (REG_SZ)
                       Accepts: DEBUG | INFO | WARN | ERROR
                       Written by MSI at install time from LOG_LEVEL property
  Install marker:      HKLM\SOFTWARE\1stProtect\Installed   (REG_DWORD = 1)

HTTP Server
  Bind address:        127.0.0.1:<ephemeral>  (kernel-assigned, :0)
  Port discovery:      Read %ProgramData%\1stProtect\port.txt
                       (single line, integer, no trailing whitespace)
  Endpoint:            GET /health
                       Response: 200 OK
                       Body (JSON): {"status": "Running"}
                       ("Stopped" is semantically valid per spec §1.4 but
                        unreachable in practice — a stopped service cannot
                        respond to HTTP. T5 asserts the endpoint becomes
                        unreachable after uninstall, which is the operational
                        signal that replaces a "Stopped" payload.)

MSI Properties
  LOG_LEVEL            Public property (all-caps identifier).
                       Default: INFO.
                       Install: msiexec /i agent.msi /quiet LOG_LEVEL=DEBUG
                       Propagation: MSI writes to registry key above.

Log Format
  Every line:          <ISO-8601 UTC timestamp> [LEVEL] <message>
  Example:             2026-04-19T10:23:45.123Z [INFO] service starting
  Levels:              DEBUG, INFO, WARN, ERROR
  Heartbeat:           Every 5 seconds: "[INFO] heartbeat"

Signing
  Algorithm:           SHA-256 Authenticode
  Certificate:         Self-signed (PoC), CN="1stProtect PoC Signing"
  Timestamp server:    http://timestamp.digicert.com
  Applies to:          agent.msi, agent-setup.exe

Build Artifacts (dist/)
  agent.exe                    Raw Go binary (unsigned)
  agent.msi                    Signed MSI installer
  agent-setup.exe              Signed Burn bundle wrapping the MSI
  manifest.csv                 SHA-256 of each artifact, columns: Hash, Path
  codesign-public.cer          Public portion of signing cert (for DUT trust)
```

## 7. Limitations

**Self-signed signing certificate.** Appropriate for a PoC; an EV cert from a recognized CA
would replace the LocalMachine trust dance and the Defender exclusion in production.

**LocalMachine cert trust on every install host.** `generate-cert.ps1` automates it when run
elevated, but trust must land in `Cert:\LocalMachine\Root` *and*
`Cert:\LocalMachine\TrustedPublisher` because `msiexec` elevates to `SYSTEM`.

**Defender exclusion required on hardened Windows hosts.** Not scripted — exclusion scope is a
per-host posture decision and reverting it must be an explicit human action. One-line command:
`Add-MpPreference -ExclusionPath '<path>'`.

**No log rotation.** `agent.log` grows unbounded. On long-running deployments this becomes a
disk-pressure problem; rotation strategy is in §8.

**Hardcoded version `1.0.0.0` in `Package.wxs`.** `build.ps1` doesn't propagate a version
string into WiX, so every MSI today carries the same `ProductVersion`. Per-release versioning
is a `-Version` parameter away — see §8.

**amd64 only.** No ARM64, no x86. The `-arch x64` flag in step 3 of `build.ps1` is hardcoded.

## 8. Improvements

Five next-iteration items, each scoped to the agent specifically (the test framework's roadmap
is in its [own README](https://github.com/Raz18/first-protect-test-framework)).

**1. EV code-signing certificate from a recognized CA.** Removes the LocalMachine trust
ceremony and the Defender exclusion in one move. The build's signing step calls the same
`Set-AuthenticodeSignature` against a different cert; everything downstream stays the same.

**2. Structured JSON-lines log format.** Current text format is parseable but needs a regex; a
JSON-lines sidecar (or a `--log-format=json` flag) lets aggregation tools consume the log
without bespoke parsing. The framework's `LogParser` already exposes a typed `LogLine`
dataclass.

**3. Per-release versioning via a `-Version` parameter on `build.ps1`.** A `-Version 1.2.3.0`
flag would flow into WiX via a `-d` define and update `ProductVersion` in `Package.wxs`,
replacing today's hardcoded `1.0.0.0`.

**4. Additional health endpoints.** `/ready` (work acceptance vs liveness), `/metrics`
(heartbeats emitted, requests served, uptime), `/version` (build identity). Each small, each
orthogonal. `internal/agent/http.go` already routes `/health` cleanly; new endpoints are a
`mux.HandleFunc` each.

**5. Windows Event Log integration as a parallel structured sink.** File log stays; Event Log
(via `golang.org/x/sys/windows/svc/eventlog`) gives ops a Windows-native channel without
losing the existing format. Both run side by side.

## 9. Repository Structure

```
first-protect-agent/
├── README.md                          ← this file
├── go.mod, go.sum                     ← pinned: golang.org/x/sys (svc + registry)
│
├── cmd/
│   └── agent/
│       └── main.go                    ← service-vs-console dispatch
│
├── internal/
│   ├── agent/                         ← what the agent IS (plain Go)
│   │   ├── agent.go                   ← lifecycle composer (logger + http + heartbeat)
│   │   ├── config.go                  ← LOG_LEVEL: registry → env → INFO default
│   │   ├── logger.go                  ← timestamped file writer (O_APPEND, never O_TRUNC)
│   │   └── http.go                    ← 127.0.0.1:0 binding, /health, port.txt
│   │
│   └── service/                       ← what makes it a Windows service (OS glue)
│       └── service_windows.go         ← svc.Handler, SCM dispatch, Stop/Shutdown
│
├── installer/
│   ├── Package.wxs                    ← MSI (WiX v5): files, service install, recovery, registry
│   └── Bundle.wxs                     ← Burn EXE bundle wrapping the MSI
│
├── scripts/
│   ├── build.ps1                      ← compile → hash → WiX → sign → hash + export cert
│   ├── generate-cert.ps1              ← one-time, elevated; writes to LocalMachine trust
│   └── clean.ps1                      ← rm -rf dist/
│
├── dist/                              ← gitignored — build artifacts land here
└── cert/                              ← gitignored — local signing-cert .pfx
```

For end-to-end testing — pytest, six tests / eight cases, GHA CI, the `DUTClient` → SSH →
PowerShell control plane — see the [test framework
repo](https://github.com/Raz18/first-protect-test-framework).

# Security & Privacy Whitepaper

RiftSensei is engineered around a strict **Double Zero-Ban** boundary: it never inspects game memory, never injects code into the client, never draws a live in-game overlay, and never phones home to a RiftSensei backend. Every claim below maps directly to inspectable source code and can be audited in seconds with the one-line commands at the bottom of this document.

---

## 1. Double Zero-Ban Architecture

| Boundary | Guarantee | Enforcement |
| --- | --- | --- |
| Process memory | **Zero memory reading** | No `ReadProcessMemory`, `WriteProcessMemory`, `OpenProcess`, or `/proc/*/mem` access anywhere in the codebase (`CGO_ENABLED=0`, pure Go stdlib). |
| Client integrity | **Zero DLL injection** | No `VirtualAllocEx`, `CreateRemoteThread`, `SetWindowsHookEx`, or graphics API hooks (`d3d11.dll`, `dxgi.dll`, OpenGL, Vulkan). |
| Live-game silence | **Zero in-game overlay & zero active-match assist** | Renders solely in a standard web browser outside the game window. Silently sleeps during the `InProgress` gameflow phase and never consumes `/liveclientdata/*` endpoints for active matches. |
| Match data | **Post-game read-only APIs** | Queries only official post-game LCU (`lockfile` or `LeagueClientUx.exe` launch flags) and SGP match-history endpoints. |
| 3D replay control | **Official Replay API only** | Drives finished `.rofl` replays strictly through Riot's documented local endpoint (`https://127.0.0.1:2999/replay/*`), enabled via Riot's standard `Config/game.cfg` flag (`[General] EnableReplayApi=1`). A `.bak` backup is created before any atomic modification. |

### Loopback-Pinned TLS Invariant

- Self-signed TLS certificates are accepted **only** for verified loopback connections:
  - LCU client (`internal/riotclient/client.go`): `DialContext` rejects every non-loopback host (`ErrNonLoopbackLCU`) outside `127.0.0.1`, `localhost`, and `::1`.
  - Replay Director (`internal/director/director.go`): `DialContext` is hardcoded to `127.0.0.1:2999` only, with HTTP redirects disabled (`http.ErrUseLastResponse`).
- Every remote HTTPS connection (SGP clusters, BYOK LLM providers, and optional icon CDNs) strictly enforces standard **TLS 1.2+** certificate verification (`InsecureSkipVerify: false`).

---

## 2. Exact Network Allowlist

RiftSensei contains **no telemetry, no analytics, no crash-reporting SDK, no auto-updater ping, and no central RiftSensei server**. The complete set of endpoints the binary can contact is listed below.

### Local Loopback Endpoints

| Endpoint | Direction | Purpose |
| --- | --- | --- |
| `http://127.0.0.1:18765` (range `18765..18800`) | Listen | Local RiftSensei Studio HTTP API & embedded SPA (`embed.FS`). Never binds `0.0.0.0`. |
| `https://127.0.0.1:<lcu-port>` | Outbound | Read-only local League Client Update (LCU) API discovered from `lockfile` or `LeagueClientUx.exe` flags. |
| `https://127.0.0.1:2999/replay/*` | Outbound | Official Riot local Replay API (`/replay/game`, `/replay/playback`, `/replay/render`) for `.rofl` playback only. |
| `http://127.0.0.1:11434` | Outbound (optional) | Local Ollama server when explicitly selected as the BYOK provider. |

### Tencent CN SGP Clusters (10)

Defined in [`internal/riotclient/sgp_servers.go`](internal/riotclient/sgp_servers.go). Strict TLS verification enforced.

| SGP Server ID | RSO Platform | Region Label | HTTPS Endpoint |
| --- | --- | --- | --- |
| `TENCENT_HN1` | `HN1` | 艾欧尼亚 (电信一) | `https://hn1-k8s-sgp.lol.qq.com:21019` |
| `TENCENT_HN10` | `HN10` | 黑色玫瑰 (电信十) | `https://hn10-k8s-sgp.lol.qq.com:21019` |
| `TENCENT_TJ100` | `TJ100` | 联盟四区 (TJ100) | `https://tj100-sgp.lol.qq.com:21019` |
| `TENCENT_TJ101` | `TJ101` | 联盟五区 (TJ101) | `https://tj101-sgp.lol.qq.com:21019` |
| `TENCENT_NJ100` | `NJ100` | 联盟一区 (NJ100) | `https://nj100-sgp.lol.qq.com:21019` |
| `TENCENT_GZ100` | `GZ100` | 联盟二区 (GZ100) | `https://gz100-sgp.lol.qq.com:21019` |
| `TENCENT_CQ100` | `CQ100` | 联盟三区 (CQ100) | `https://cq100-sgp.lol.qq.com:21019` |
| `TENCENT_BGP2` | `BGP2` | 峡谷之巅 (BGP2) | `https://bgp2-k8s-sgp.lol.qq.com:21019` |
| `TENCENT_PBE` | `PBE` | 国服体验服 (PBE) | `https://pbe-sgp.lol.qq.com:21019` |
| `TENCENT_PREPBE` | `PREPBE` | 国服预体验服 (PREPBE) | `https://prepbe-sgp.lol.qq.com:21019` |

### Global Riot SGP Clusters (16)

Defined in [`internal/riotclient/sgp_servers.go`](internal/riotclient/sgp_servers.go). Strict TLS verification enforced.

| SGP Server ID | RSO Platform | Region Label | HTTPS Endpoint |
| --- | --- | --- | --- |
| `KR` | `KR` | 韩服 (KR) | `https://kr-red.lol.sgp.pvp.net` |
| `EUW` | `EUW1` | 欧西 (EUW) | `https://euw-red.lol.sgp.pvp.net` |
| `NA1` | `NA1` | 美服 (NA1) | `https://na-red.lol.sgp.pvp.net` |
| `JP` | `JP1` | 日服 (JP) | `https://jp-red.lol.sgp.pvp.net` |
| `TW2` | `TW2` | 台服 (TW2) | `https://tw2-red.lol.sgp.pvp.net` |
| `SG2` | `SG2` | 新加坡 (SG2) | `https://sg2-red.lol.sgp.pvp.net` |
| `PH2` | `PH2` | 菲律宾 (PH2) | `https://ph2-red.lol.sgp.pvp.net` |
| `VN2` | `VN2` | 越南 (VN2) | `https://vn2-red.lol.sgp.pvp.net` |
| `TH2` | `TH2` | 泰国 (TH2) | `https://th2-red.lol.sgp.pvp.net` |
| `BR1` | `BR1` | 巴西 (BR1) | `https://br-red.lol.sgp.pvp.net` |
| `OC1` | `OC1` | 大洋洲 (OC1) | `https://oc-red.lol.sgp.pvp.net` |
| `TR1` | `TR1` | 土耳其 (TR1) | `https://tr-red.lol.sgp.pvp.net` |
| `LA1` | `LA1` | 拉美北 (LA1) | `https://la1-red.lol.sgp.pvp.net` |
| `LA2` | `LA2` | 拉美南 (LA2) | `https://la2-red.lol.sgp.pvp.net` |
| `RU` | `RU` | 俄服 (RU) | `https://ru-red.lol.sgp.pvp.net` |
| `PBE` | `PBE1` | 美服体验服 (PBE) | `https://pbe-red.lol.sgp.pvp.net` |

### Optional User-Configured BYOK Endpoints

Requests go **directly from your machine to the selected model provider** with zero relay proxy:

- `https://generativelanguage.googleapis.com` (Google Gemini)
- `https://api.anthropic.com` (Anthropic Claude)
- `https://api.openai.com` (OpenAI)
- `https://api.deepseek.com` (DeepSeek)
- `http://127.0.0.1:11434` (Local Ollama — requires no API key)
- Any custom `baseUrl` explicitly entered by the user in Settings (`⌘,` / `Ctrl+,`).

### Optional Asset CDNs (Cached Locally)

Champion icons, item icons, and Rift map assets are cached locally inside `~/.riftsensei/assets-cache/` (3.5s fetch timeout, 4 MiB response cap). If offline or blocked, RiftSensei immediately serves deterministic geometric SVG fallbacks with HTTP `200 OK`:

- `https://raw.communitydragon.org/latest` (CommunityDragon — champion icons & `2dlevelminimap.png` Rift map)
- `https://ddragon.leagueoflegends.com/api/versions.json` & `https://ddragon.leagueoflegends.com/cdn` (DataDragon version lookup & fallback icons)

---

## 3. Privacy, Local Key Storage & HTTP Hardening

- **Local-only storage (`~/.riftsensei/`)**:
  - `~/.riftsensei/` directory is created with mode `0700`.
  - `~/.riftsensei/config.json` is written atomically with mode **`0600`** (owner read/write only) and contains your BYOK `provider`, `model`, `baseUrl`, and `apiKey`. Permissions are re-enforced to `0600` on every load.
  - `rules.json` and `audits.json` stay strictly local (`0644`).
- **Response masking & error redaction**:
  - `GET /api/config`, `POST /api/config`, and `GET /api/status` never return the raw API key; they emit only `apiKeyMasked` (for example `sk-...abcd` or `***...abcd`) and boolean `hasApiKey`.
  - Upstream BYOK errors scrub the configured secret string (length `>= 6`) before returning to the UI.
- **Browser origin guard & bounds**:
  - Mutating `/api/*` requests carrying a non-loopback `Origin` header are rejected with HTTP `403`.
  - Wildcard CORS (`*`) is never sent.
  - Responses include `X-Content-Type-Options: nosniff`.
  - Request bodies are capped (`2 MiB` standard API payloads, `20 MiB` match imports).
- **Repository hygiene & optional `.env` loading**:
  - Local environment files (`.env`, `.env*`, `*.env`, `personal-credentials.env`) are strictly gitignored. Keys loaded from process env or untracked local `.env` files are masked identically on every HTTP response and never printed, logged, or embedded in release binaries or `dist-pages/`.
  - CI runs a hard `git ls-files` gate on every push and pull request that fails if any `.env` or credential file is ever tracked.

---

## 4. Verify It Yourself (1-Line Self-Audit Commands)

Do not take our word for it. Run these commands against your own running process or downloaded binary:

### Verify Listener Is Strictly Loopback

macOS / Linux:

```bash
lsof -nP -iTCP -sTCP:LISTEN | grep -i riftsensei
```

Expected: only `127.0.0.1:18765` (or another port inside `18765..18800`), never `*:18765` or `0.0.0.0:18765`.

Windows (PowerShell):

```powershell
Get-NetTCPConnection -State Listen | Where-Object { $_.OwningProcess -in (Get-Process riftsensei* -ErrorAction SilentlyContinue).Id } | Select-Object LocalAddress,LocalPort,State
```

### Inspect All Active Outbound Connections

macOS / Linux:

```bash
lsof -nP -iTCP -sTCP:ESTABLISHED -a -c riftsensei
```

Windows (PowerShell):

```powershell
Get-NetTCPConnection -State Established | Where-Object { $_.OwningProcess -in (Get-Process riftsensei* -ErrorAction SilentlyContinue).Id } | Select-Object LocalAddress,LocalPort,RemoteAddress,RemotePort
```

### Audit Compiled Binary Strings for Memory / Injection / Overlay APIs

macOS / Linux:

```bash
strings ./bin/riftsensei-windows-amd64.exe | grep -iE 'ReadProcessMemory|WriteProcessMemory|OpenProcess|VirtualAllocEx|CreateRemoteThread|SetWindowsHookEx|liveclientdata|d3d11\.dll|dxgi\.dll' || echo "CLEAN: no memory, injection, or live-game overlay symbols"
```

### Verify Config File Permissions & Release Checksums

```bash
ls -la ~/.riftsensei/config.json
# Expected: -rw-------

# macOS
shasum -a 256 -c SHA256SUMS.txt

# Linux
sha256sum -c SHA256SUMS.txt
```

Windows (PowerShell):

```powershell
Get-FileHash .\riftsensei-windows-amd64.exe -Algorithm SHA256
```

---

## 5. Supported Versions & Vulnerability Disclosure

| Version | Security Support |
| --- | --- |
| Latest release (`v*` tag) & `main` | Supported |
| Older tags | Upgrade to latest release |

If you discover a security vulnerability (for example: loopback origin bypass, secret leakage, unintended non-loopback TLS bypass, or unsafe file write), please report it privately via **GitHub Security Advisories** before opening a public issue. Do not include live API keys, LCU `lockfile` tokens, or personal match tokens in bug reports.

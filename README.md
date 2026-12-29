**English** | [简体中文](README.zh-CN.md)

# RiftSensei

Single-binary League of Legends spatial review studio and official 3D Replay API director.

No Electron. No memory reading. No DLL injection. No live in-game overlay. One statically compiled Go binary (`CGO_ENABLED=0`) embeds the entire React 19 studio, runs offline with a built-in S16 sandbox on macOS/Linux, and connects read-only to Tencent CN and global Riot clients on Windows.

![RiftSensei spatial review showcase](docs/assets/showcase.gif)

---

## Live Zero-Install Web Demo

Every push to `main` builds and deploys a standalone browser edition (`cd web && pnpm build:pages` -> `dist-pages/`) to GitHub Pages. Explore the built-in 5-match S16 (Patch 26.24) spatial sandbox, scrub the win-probability timeline, hold `Tab` to inspect point-in-time inventories, and test `⌘K` without downloading a binary or installing the game client.

The static demo now supports **direct-browser BYOK**: keys are persisted locally in `localStorage` (with a one-click browser wipe) and connect directly to **Gemini**, **OpenAI**, **DeepSeek**, browser-direct **Anthropic**, or CORS-enabled local **Ollama**.

---

## Capabilities

### Graphite Rift Stage, Pure-Blind Fog of War & Counterfactuals

- 10s backend samples interpolated smoothly at 60fps across all 10 champions, rendered on an authentic dark-graphite Summoner's Rift terrain with event-anchored movement trajectories.
- Logistic win-probability curve (`wpPct`) automatically isolates the Top-3 turning points (`>= 60s` spacing) with emerald dashed `optimal` vs crimson solid `actual` telestration vectors. Dark under-stroke halos keep arrows legible over crowded fights, and pit micro-labels auto-fade under contention.
- **Minimal Counterfactual What-If (`PivotPoint.counterfactual`)**: zero-slider dual WP curves (`actual` vs `optimal stop-loss`) over `[t-10s..t+90s]` rendered as an emerald dashed overlay on `FinalCutTimeline` with a `60s` gold/WP swing summary.
- **Pure-Blind First-Person Fog of War (`V`)**: strict 2-state toggle (`all-vision ↔ pure-blind`) driven by allied champions, standing turrets, base fountain, and live ward lifecycles (`WARD_PLACED` + `WARD_KILL` truncation), completely hiding out-of-vision enemies with crisp `last seen · Xs ago` markers.
- **Dual-mode `Tab` HUD & Matchup Micro-Chart**: hold `Tab` to toggle `实时快照` (summoner spells, keystone rune, 6 core items + 7th trinket slot) and `伤转与视野` (damage dealt / share %, damage-to-gold conversion %, damage taken, vision score). A collapsible 2-hero Matchup Micro-Chart compares live `Δgold`, `Δlevel`, `ΔCS`, and full-match gold lead curve.

![RiftSensei spatial stage](docs/assets/studio-stage.png)

![RiftSensei hold-Tab 5v5 scoreboard](docs/assets/studio-tab.png)

### Live History Sync, Sandbox Auto-Isolation & Native `.rofl` Support

- **First-connect sync & throttled hydration**: automatically pulls recent match summaries on LCU attach (`historySyncLimit`: `10`/`20`/`50`, default `20`), wired to the sidebar refresh button (`POST /api/matches/sync`). A background hydrator fetches full 10s spatial timelines at `1.5s` spacing and pauses automatically during `InProgress` matches.
- **Sandbox auto-isolation**: hides the 5 built-in sandbox matches automatically once real or imported matches exist (re-enableable via `showSandboxMatches`).
- **Pure-Go `.rofl` parser & drag-and-drop import**: zero-dependency bounded head/tail scanning (`< 1 MiB` RAM, ROFL v1 / ROFL2), automatic local `Replays` folder discovery, and drag-and-drop window import (`POST /api/matches/import-rofl`). Upgrades to full SGP/LCU timelines when online, falls back cleanly to metadata-only view offline, and supports direct Windows `.rofl` launch when LCU is unavailable.

### One-Click Official `127.0.0.1:2999` 3D Replay Director & Live Follow

- Press `Enter` to seek the official local Replay API (`https://127.0.0.1:2999/replay/*`) with a `5s` pre-roll, `0.5×` slow motion, and isometric camera offset centered on the selected pivot.
- **Live Follow** keeps the 2D spatial canvas synchronized with the active `.rofl` replay clock.
- **Windows Zero-Console Engine & Tray Polish**: `CreateToolhelp32Snapshot` process discovery (zero `OpenProcess`, zero PowerShell polling when League is closed, PID-cached single CIM read, mandatory `CREATE_NO_WINDOW` / `HideWindow: true`), native Win32 `ShellExecuteW` browser launch (no `rundll32.exe` subprocess), auto-derived WeGame root path (`game.cfg` & `Replays`), single left-click tray wake, and `立即同步最新战绩` tray menu item.
- **5-tab Settings Center** (`⌘,` / `Ctrl+,`): covers stage/director defaults, client paths and bidirectional `EnableReplayApi=1/0` toggle (with `.bak` backup), AI preferences with optional `autoPostGameAudit` (default off) / `mainRole` / `coachNote` prompt injection / one-click API key clear, storage stats/cleanup & rules JSON import/export, `openBrowserOnLaunch`, zero-CGO Win32 silent tray auto-start, and a **manual 1-click `检查新版本` button** (queries GitHub Releases API only when clicked—zero auto-updater ping). Frontend bundles are code-split via Vite `manualChunks` (`vendor-react`, `vendor-icons`, `byok-engine`).

### Multi-Match Evolution Profile (`G`) & Summoner Scout (`S`)

- Press `G` to toggle the Multi-Match Evolution Profile (`GET /api/evolution`), aggregating spatial **death heatmaps**, **high-unspent-gold leak deaths**, chronological **`GD@14` trends**, the **rule violation leaderboard**, and confirmed batch backfill auditing.
- Pinned at the top-right is a **zero-token static Deliberate Practice card** (`practiceBrief`) with 1-click save to Tactical Rules (zero popups or tray notifications).
- Click any heatmap death point, trend node, or rule violation to jump straight into the corresponding match and timestamp.
- **Independent Read-Only Summoner Scout (`S`)**: queries same-shard players via `/api/scout/summoner` and `/api/scout/matches/{matchId}` and loads games temporarily on stage without ever polluting your personal archive or `G` Evolution stats.

### Universal Streaming BYOK Coaching

- Connect directly from your machine (zero relay proxy) to **Gemini**, **Anthropic Claude**, **OpenAI**, **DeepSeek**, or local **Ollama**.
- **`AI 解帧` (`F`)**: on-stage streaming breakdown anchored to the current timestamp and movement frame.
- **Pure Semantic Audit (`R`)**: sends compressed timeline, economy, unspent-gold, death, and pivot windows alongside your enabled rules directly to your configured model—never hardcoded fake AI verdicts.
- **Command Brain (`⌘K` / `Ctrl+K`)**: 6 structured tool calls (`inspect_timeline_window`, `seek_replay_director`, `list_tactical_rules`, `save_tactical_rule`, `get_pool_summary`, `draw_tactical_vectors`), natural-language rule management, and subtitle/note distillation.

![RiftSensei Command Brain palette](docs/assets/studio-cmdk.png)

### Offline 170+ Champion / 200+ Item Catalog & LCU Live Sync

- Zero-dependency embedded S16 (Patch 26.24) metadata catalog covering 170+ champions and 200+ items with recursive `From` recipe component consumption for accurate historical 6-slot inventories.
- Live LCU sync (`/lol-game-data/assets/v1/*`) merges new patches at runtime without rebuilding.
- Local disk/memory icon cache (CommunityDragon / DataDragon) falls back cleanly to `200 OK` geometric SVGs when offline.

---

## Single-Binary Downloads

Published automatically on every `v*` tag with `SHA256SUMS.txt`:

| Platform | Binary | Notes |
| --- | --- | --- |
| Windows x64 | `riftsensei-windows-amd64.exe` | Tray daemon (`-H=windowsgui`), custom `RS` `.syso` icon, single-instance wake-existing-tab |
| macOS Apple Silicon | `riftsensei-darwin-arm64` | Runs offline sandbox or live LCU on M-series Macs |
| macOS Intel | `riftsensei-darwin-amd64` | Runs offline sandbox or live LCU on x86-64 Macs |
| Linux x64 | `riftsensei-linux-amd64` | Offline sandbox, imported JSON reviews, and local Ollama workflows |

Verify integrity against the release `SHA256SUMS.txt`:

```bash
# macOS
shasum -a 256 -c SHA256SUMS.txt

# Linux
sha256sum -c SHA256SUMS.txt
```

```powershell
# Windows (PowerShell)
Get-FileHash .\riftsensei-windows-amd64.exe -Algorithm SHA256
```

---

## Keyboard Shortcuts

| Shortcut | Action |
| --- | --- |
| `Space` | Play / pause timeline |
| `J` / `K` | Next / previous match (Linear/Vim convention) |
| `1` / `2` / `3` | Snap to Top-3 pivot and overlay telestration vectors |
| `←` / `→` | Step `-5s` / `+5s` (hold `Shift` for `±15s`) |
| `Enter` | Seek official 3D Replay Director (`5s` pre-roll, `0.5×` speed) |
| `Tab` | Hold for dual-mode 5v5 HUD (`实时快照` spells/runes/7th trinket \| `伤转与视野` combat & vision) |
| `V` | Toggle pure-blind first-person Fog of War (`all-vision ↔ pure-blind`) |
| `S` | Open independent read-only Summoner Scout modal |
| `F` | Trigger on-stage streaming `AI 解帧` frame analysis |
| `M` | Toggle terrain texture vs minimal wireframe map |
| `R` | Run pure semantic BYOK rule audit |
| `G` | Toggle Multi-Match Evolution Profile |
| `?` | Open shortcut cheat-sheet (with non-blocking onboarding hint pill) |
| `⌘K` / `Ctrl+K` | Open Command Brain (Ask & Rules / distiller) |
| `⌘,` / `Ctrl+,` | Open 5-tab Settings Center (BYOK, `EnableReplayApi=1/0`, storage & autostart) |
| `[` | Toggle left match rail |
| `Esc` | Close active overlay or clear tactical vectors |

---

## Quick Start

### Windows (Live Client & Tray Mode)

1. Launch and sign in to League of Legends. RiftSensei discovers read-only LCU credentials automatically via `lockfile` or `LeagueClientUx.exe` command-line flags across **10 Tencent CN** and **16 global** SGP clusters.
2. Double-click `riftsensei-windows-amd64.exe`. It runs quietly in the system tray (no console window) and opens your default browser. Launching a second copy wakes the existing tab instead of spawning a duplicate engine.
3. For 3D Replay Director, press `⌘,` / `Ctrl+,` and enable `EnableReplayApi=1` (automatically writes a `.bak` backup of `Config/game.cfg`).
4. Pick a match, press `1` / `2` / `3` to inspect pivots, and press `Enter` to drive the official `.rofl` replay.

### macOS / Linux (Offline Sandbox)

```bash
chmod +x riftsensei-darwin-arm64
./riftsensei-darwin-arm64
```

Opens `http://127.0.0.1:18765` with 5 built-in S16 matches. Press `⌘,` to configure Gemini, Claude, OpenAI, DeepSeek, or local Ollama.

### CLI Flags

| Flag | Default | Purpose |
| --- | --- | --- |
| `--port` | `18765` | Starting loopback port on `127.0.0.1` (auto-increments up to `18800`) |
| `--no-open` | `false` | Skip auto-opening the browser on startup |
| `--no-wake` | `false` | Do not wake an existing running instance |
| `--data-dir` | `~/.riftsensei` | Override local config/rules/audit storage directory |
| `--sandbox` | `false` | Force offline sandbox demo mode |
| `--console` | `false` | Keep startup diagnostics concise for console inspection |

### Build From Source

Requires Go `1.22+`, Node.js `22+`, and pnpm `10+`.

```bash
# Build embedded studio + cross-platform binaries
./scripts_build/build_release.sh

# Build static GitHub Pages Web Demo (dist-pages/)
cd web && pnpm install --frozen-lockfile && pnpm build:pages

# Vet & race-test Go engine
go vet ./...
go test -race -count=1 ./...
```

---

## Security & Documentation

RiftSensei binds strictly to `127.0.0.1`, stores API keys exclusively in `~/.riftsensei/config.json` (`0600`, masked on every API response), sleeps silently during `InProgress` gameflow, and never touches game memory or injects DLLs.

- [SECURITY.md](SECURITY.md) — Double Zero-Ban whitepaper, exact 26-cluster SGP & network allowlist, and 1-line self-audit commands.
- [docs/PROTOCOL.md](docs/PROTOCOL.md) — HTTP API contracts, LCU/SGP discovery, Replay camera geometry, and BYOK tool-calling schemas.
- [CONTRIBUTING.md](CONTRIBUTING.md) — Architecture map, dev workflow, and the 5 Anti-Bloat Laws.
- [LICENSE](LICENSE) — MIT License.

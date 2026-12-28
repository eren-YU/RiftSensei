# Contributing to RiftSensei

Thank you for helping keep RiftSensei fast, calm, verifiable, and single-binary.

---

## Architecture Map

RiftSensei is a zero-CGO Go stdlib engine (`CGO_ENABLED=0`, zero external Go dependencies in `go.mod`) that embeds a React 19 + TypeScript + Vite studio via `embed.FS`.

```text
cmd/riftsensei/             Entrypoint, flags (--port, --no-open, --no-wake, --data-dir, --sandbox, --console)
internal/
  contracts/                Canonical JSON contracts shared with web/src/types/contracts.ts
  riotclient/               Read-only LCU discovery, 10 CN + 16 global SGP clusters, 10s normalizer
  director/                 Official 127.0.0.1:2999 Replay API director & safe game.cfg toggle
  pivots/                   Logistic win-probability model & Top-3 pivot detector (>= 60s spacing)
  gamedata/                 Offline S16 (26.24) 170+ champion / 200+ item catalog & LCU live sync
  sandbox/                  Built-in 5-match S16 physics sandbox dataset
  assets/                   Local disk/memory icon cache (CDragon/DDragon) + 200 OK SVG fallback
  store/                    Atomic JSON store in ~/.riftsensei/ (config.json 0600, rules, audits)
  byok/                     Direct 5-provider BYOK gateway (Gemini/Claude/OpenAI/DeepSeek/Ollama)
  desktop/                  Single-instance loopback wake + zero-CGO Win32 tray icon
  server/                   Loopback HTTP server, origin guard, SPA static handler
  webui/                    embed.FS wrapper around internal/webui/dist/
packaging/windows/          Pure stdlib multi-res ICO & AMD64 PE/COFF .syso resource generator
web/                        React 19 + Vite frontend studio (embeds into internal/webui/dist/)
docs/                       Architecture/protocol spec (PROTOCOL.md) and showcase assets
.github/workflows/          CI, GitHub Pages demo deploy, and multi-platform tag releases
```

---

## Local Development Workflow

### Prerequisites

- Go `1.22+`
- Node.js `22+`
- pnpm `10+`

### 1. Run the Frontend Studio (Hot Reload)

Start the Go engine in sandbox mode in one terminal:

```bash
go run ./cmd/riftsensei --sandbox --no-open
```

In a second terminal, start Vite (proxies `/api` to `http://127.0.0.1:18765`):

```bash
cd web
pnpm install
pnpm dev
```

### 2. Build Frontend Bundles

```bash
# Embedded bundle -> internal/webui/dist/ (required before Go builds/tests on a clean clone)
cd web && pnpm build

# Standalone static Web Demo bundle -> dist-pages/ (for GitHub Pages)
cd web && pnpm build:pages
```

### 3. Test & Vet Go Engine

```bash
go vet ./...
go test -race -count=1 ./...
```

### 4. Build Release Binaries

```bash
# Build all default local/cross targets
./scripts_build/build_release.sh

# Windows GUI tray binary (generates embedded icon + manifest .syso first)
go run packaging/windows/gen_syso.go -ico packaging/windows/riftsensei.ico -out cmd/riftsensei/rsrc_windows_amd64.syso
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w -H=windowsgui" \
  -o bin/riftsensei-windows-amd64.exe ./cmd/riftsensei
```

---

## Design Bar: The 5 Anti-Bloat Laws

Every UI PR is reviewed against these five rules. Exceptions require explicit justification.

1. **`100vh` locked shell**: Zero outer scrollbars and zero clipping at both `1440×900` and `1280×800`.
2. **Zero engineering jargon**: Never surface protocol names, raw JSON keys, HTTP codes, or internal enum strings in player-facing copy. Write concise coaching language.
3. **Monochrome Linear discipline**: Graphite obsidian surfaces, `1px` hairline borders, zero emoji clutter, zero rainbow badge soup. Reserve emerald (`optimal`), crimson (`actual`), and amber (unspent gold leak) strictly for semantic meaning.
4. **Calm spatial stage**: Keep ambient callouts concise (`<= 28` characters). Keep the `Tab` scoreboard hidden until held. Ensure champion portraits, leader labels, and dark-halo telestration arrows remain legible over crowded fights; pit labels auto-fade under contention.
5. **Keyboard-first speed & clean runtime**: All shortcuts remain responsive without stealing focus from editable inputs. Zero console errors, zero warnings, zero failed network requests, zero broken images.

---

## Pull Request & Security Guidelines

- **Zero external Go dependencies**: Keep `go.mod` stdlib-only and ensure `CGO_ENABLED=0` cross-compiles cleanly for `darwin/arm64`, `darwin/amd64`, `linux/amd64`, and `windows/amd64`.
- **Respect Double Zero-Ban boundaries**: Never add process memory access, DLL injection, graphics hooks, live-game overlays, or active-match `/liveclientdata/*` polling. See [SECURITY.md](SECURITY.md).
- **Keep TLS exemptions loopback-pinned**: Never relax certificate verification for any remote host.
- **No fake AI verdicts**: Model-backed features (`AI 解帧`, `R` semantic audit, `⌘K` tool calling, rule distillation) must call the user's configured BYOK endpoint — never hardcode mock rule verdicts disguised as AI output.
- **No secrets in Git**: Never commit `.env`, `*.env`, `personal-credentials.env`, API keys, or League `lockfile` tokens. CI rejects any tracked env file.
- **Contract parity**: When changing `internal/contracts/types.go`, update `web/src/types/contracts.ts` and [docs/PROTOCOL.md](docs/PROTOCOL.md) in the same PR.
- **Focused verification**: Paste exact output of `go vet ./...`, `go test -race -count=1 ./...`, and `cd web && pnpm build && pnpm build:pages` in your PR description. For UI changes, attach `1440×900` and `1280×800` screenshots.

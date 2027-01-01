# cpa-plugin-gemini-web2api (Gemini-Web2API for CLIProxyAPI)

<p align="center">
  <a href="./README.md">简体中文</a> | <strong>English</strong>
</p>

<p align="center">
  <a href="https://github.com/Mag1cFall/Gemini-Web2API"><img src="https://img.shields.io/badge/Upstream-Mag1cFall%2FGemini--Web2API-blue?style=flat-square" alt="Upstream Gemini-Web2API" /></a>
  <a href="https://github.com/router-for-me/CLIProxyAPI"><img src="https://img.shields.io/badge/Host-CLIProxyAPI%20C%20ABI%20v1-emerald?style=flat-square" alt="CLIProxyAPI C ABI v1" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-green?style=flat-square" alt="MIT License" /></a>
</p>

> **Upstream Attribution & Acknowledgements**  
> This repository is a native **[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)** dynamic-library plugin port (C ABI v1 / Schema v10) of **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)**, incorporating the in-process SpiderMonkey WAA BotGuard engine from **[Mag1cFall/AIStudio2API](https://github.com/Mag1cFall/AIStudio2API)** for lightweight, headless-browser-free BotGuard attestation.  
> Core protocol components originate from **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)** under the [MIT License](./LICENSE).

---

## Key Features

- **In-Process SpiderMonkey WAA Resident Workers (Default · Zero Chrome Processes · 5–10 ms BotGuard Signing)**:
  - Integrates the same in-process SpiderMonkey WAA runtime used by `cpa-plugin-aistudio2api` (with pure-Go `golang.org/x/image/webp` decoding and zero `libwebp` C dependency), calling Gemini Web's `waa-pa` `Waa/Create` endpoint, caching SHA-256-verified interpreter bundles in `<data_dir>/waa-cache/`, signing paired `{"fxd":{"qh","cid","prqid","prsid"}}` BotGuard proofs (`inner[3]` + `inner[4]`) inside each account's top-level Realm, and auto-refreshing VMs every 11h30m.
  - Uses tens of MBs across shared SpiderMonkey shards instead of multi-GB headless Chrome processes and runs cleanly on headless Linux and Docker hosts.
  - Fully configurable resident worker controls: `resident_worker` (`waa` / `browser` / `off`), `warm_workers` (warm all / warm first N / lazy on-demand), `max_active_workers` (LRU eviction cap), `warm_startup_concurrency`, and `waa_shards`.
- **Dual Desktop & Web Client Profiles · Single Shared Library · Symbol-Isolated C ABI**:
  - Defaults to `desktop` profile emulating the official Gemini Desktop Client (`Electron/36.2.1` + `GeminiWindowsApp/1.29.3 (prod)`, `SOURCE_JXP = 40`, automatic `F6qrid("[null,13]")` Desktop ToS acceptance), with optional `web` profile emulating rolling Chrome 154–159 TLS/HTTP2 fingerprints.
  - Exports strictly the 5 CPA C ABI entrypoints via platform linker scripts (`exports_darwin.txt`, `exports_linux.map`, `exports_windows.def`) so `gemini-web2api` and `aistudio2api` can safely coexist in the same CLIProxyAPI host process. Strictly zero auto-download of external browser binaries.
- **Zero-Stall New Sessions · Low-TTFT & Streaming Reliability**:
  - **Official WebChannel Split-Send & Exact BotGuard Binding**: Sends `ofs=0` (session config + BotGuard) and waits for HTTP 200 ACK before sending `ofs=1` (user prompt), while computing `qh = sha256(inner[0][0] + salt)` and clearing non-branching `prqid`/`prsid` per `yFc` / `_.fxe` rules—eliminating 488-byte `noop`-heartbeat new-session stalls.
  - **AID Auto-Resume & Bounded Turn Recovery**: Automatically resumes interrupted WebChannel streams using the latest `AID` without premature `TYPE=terminate`, and bounds `hNvQHb` recovery polling by stagnant-poll count, hard wall-clock ceiling, and terminal failure phases to eliminate background infinite polling.
  - **Per-Level `routingVariantId`, Multi-Step Thoughts & Optional `web_search` Live Streaming**: Writes per-thinking-level `routingVariantId` into `x-goog-ext-525001261-bin` field 26 (`header[25]`), decodes both legacy `candidate[37][0][0]` and structured `candidate[37][1]` thoughts live, unlocks 48/96-byte live body streaming when optional `web_search` is mounted alongside client tools (such as Codex Desktop, holding only on `RequireWebSearch` or early `EventCitations`), pre-warms generation hosts asynchronously via HTTP/2 `OPTIONS`, and streams `/v1/responses` reasoning summaries by default.
  - **Native CPA Session Affinity Pinning**: Under host-dispatched `scheduler.pick`, filters out `auth_required`, cooling, disabled, and `model_accounts`-excluded candidates via `ExcludeCandidates` and defers (`Handled: false`) to CPA Host's built-in `SessionAffinitySelector` so multi-turn `session_id` / `prompt_cache_key` sessions stay pinned to a single healthy account (with fallback pool-level affinity for direct/legacy callers).
- **Full Google Gemini Web Model & Feature Coverage**:
  - Core chat & reasoning models (`gemini-default`, `gemini-helium`, `gemini-neon` / `gemini-4-neon`, `gemini-3.8-flash`, `gemini-3.5-flash-lite`, `gemini-4-carbon`, `gemini-4-argon`), 3-tier Thinking Levels (`low` / `medium` / `high`), `-task` variants, multimodal image/GIF/video/music/Canvas/Deep Research/Guided Learning/TTS/STT, Interactions API, Context Caching, Responses API, and MCP endpoint.
- **Persistent Per-Account Camoufox Profiles + Ephemeral Chrome Fallback**:
  - **Local Camoufox detection (zero auto-download)**: Persists both `camoufox-fingerprint.json` (C++-level hardware/Canvas/Audio/WebGL/font/timezone/WebRTC isolation) and the per-account browser profile `<accounts_dir>/<id>/camoufox-profile/` across re-logins. Legacy accounts migrating for the first time are pre-seeded with valid Google cookies via WebDriver BiDi; deleting an account removes its profile cleanly.
  - **Local Chrome fallback**: Always launches in a clean temporary isolated/incognito profile so your personal Chrome profile is never touched.
  - Also supports manual Cookie / Playwright StorageState import, background `RotateCookies` rotation, and keyless Guest sessions.
- **Native 4-Protocol Support & All 9 CLIProxyAPI Plugin Capabilities**: `chat-completions`, `responses`, `anthropic`, and `gemini` input/output, plus `auth_provider`, `model_provider`, `model_router`, `scheduler`, `executor`, `request_lifecycle_plugin`, `quota_provider`, `command_line_plugin`, and `management_api` (embedded WebUI migrated to CPA v8 `/v8/management/plugins` + `/v8/management/plugin-routes/gemini-web2api/...` with `X-CPA-Plugin-Generation` auto-refresh and legacy pre-v8 fallback; backend dynamically honors host-provided `BasePath` and `ResourceBasePath`).

---

## Architecture

```mermaid
flowchart LR
    Client["Client (OpenAI / Responses / Claude / Gemini)"] --> CPA["CLIProxyAPI Host"]
    CPA -->|"C ABI v1 (5 Exported Symbols)"| Plugin["gemini-web2api.{dylib,so,dll}"]
    subgraph Plugin["cpa-plugin-gemini-web2api (In-Process)"]
        Router["Model Router & Scheduler"] --> Runtime["Gemini-Web2API PluginRuntime"]
        Runtime --> Pool["Account Pool & Cooldown Store"]
        Runtime --> Mgr["Account Manager (Guest / CookieRotator / Camoufox Profile Login)"]
        Runtime --> Res["Resident Worker Pool (SpiderMonkey WAA / Optional Headless Chrome)"]
        Runtime --> TLS["Desktop JXP(40) / Web Chrome 154-159 uTLS & HTTP2 Client"]
    end
    Res -->|"Waa/Create + Live BotGuard Proof (5-10ms)"| WAA["waa-pa.clients6.google.com"]
    TLS -->|"WebChannel processSession (ofs=0 -> ofs=1) & BatchExecute"| Google["gemini.google.com / geminiweb-pa"]
```

---

## Installation

### Option 1: Install from CLIProxyAPI Plugin Store (Recommended)
Open the CLIProxyAPI Management Center (or EasyCLIProxyAPI desktop app), navigate to **Plugins -> Store**, search for **`Gemini-Web2API`** (`gemini-web2api`), and click **Install**.

### Option 2: Download Prebuilt Binary from GitHub Releases
1. Download the archive for your platform from [Releases](https://github.com/jianli9158/cpa-plugin-gemini-web2api/releases):
   - macOS Apple Silicon: `gemini-web2api_1.3.5_darwin_arm64.zip`
   - macOS Intel: `gemini-web2api_1.3.5_darwin_amd64.zip`
   - Linux x86_64: `gemini-web2api_1.3.5_linux_amd64.zip`
   - Linux ARM64: `gemini-web2api_1.3.5_linux_arm64.zip`
   - Windows x86_64: `gemini-web2api_1.3.5_windows_amd64.zip`
   - Windows ARM64: `gemini-web2api_1.3.5_windows_arm64.zip`
2. Extract the dynamic library (`gemini-web2api.dylib` / `gemini-web2api.so` / `gemini-web2api.dll`) into CLIProxyAPI's plugin directory:
   ```text
   plugins/<goos>/<goarch>/gemini-web2api.{dylib,so,dll}
   ```

### Option 3: Build from Source
#### Prerequisites
- Go 1.26+ with `CGO_ENABLED=1`
- Clang / LLVM C++ toolchain (macOS: Xcode CLT; Linux: Zig 0.16 / Clang; Windows: LLVM-MinGW or MSYS2 `clang64`)
- Prebuilt SpiderMonkey static library (`v159.0-aistudio2api.7`) extracted into `./spidermonkey/` (see [.github/workflows/release.yml](./.github/workflows/release.yml) for download URLs)

#### Build Commands
```bash
git clone https://github.com/jianli9158/cpa-plugin-gemini-web2api.git
cd cpa-plugin-gemini-web2api

# After extracting spidermonkey-v159.0-aistudio2api.7-*.tar.gz into ./spidermonkey:
make build

# Run unit tests (including SpiderMonkey WAA & resident worker pool tests)
make test
```

---

## Configuration (`config.yaml`)

Enable the plugin in CLIProxyAPI's `config.yaml`:

```yaml
plugins:
  enabled: true
  dir: "plugins"
  configs:
    gemini-web2api:
      enabled: true
      data_dir: "~/.gemini-web2api"
      client_profile: "desktop"     # desktop (default official Gemini Desktop SOURCE_JXP=40) | web (Chrome Web)
      resident_worker: "waa"        # waa (default in-process SpiderMonkey) | browser (headless Chrome) | off
      warm_workers: -1              # -1 warm all ready accounts | 0 pure lazy on-demand | N > 0 pre-warm first N
      max_active_workers: 0         # 0 unlimited | N > 0 cap active workers with LRU eviction to standby
      warm_startup_concurrency: 2   # max concurrent cold-start warmups
      waa_shards: 0                 # 0 auto clamp(GOMAXPROCS/2, 2, 6) | 1-16 explicit SpiderMonkey shard cap
      guest_enabled: true
      continue_session: false
      per_account_concurrency: 2
      routing_strategy: "round-robin"
      account_order: ""
      model_accounts: ""
      first_event_hedge: "off"
      first_event_hedge_models: "gemini-4-carbon,gemini-4-argon,gemini-4-neon,gemini-neon,gemini-4-hydrogen,gemini-helium"
      first_event_timeout: "off"
      max_account_switches: -1
      max_quota_switches: "off"
      account_switch_interval: "off"
      task_thinking: false
      account_cooldown: "2m"
      session_ttl: "30m"
      init_timeout: "20s"
      model_prefix: "web/"
      route_unprefixed_models: true
      sync_auth_files: true
      login_browser: "auto" # auto (prefer local Camoufox, fallback to Chrome) | camoufox | chrome
      camoufox_path: ""     # optional: local Camoufox binary or .app path
      chrome_path: ""       # optional: local Chrome/Edge/Brave binary path
```

---

## Account Login & Browser Isolation

- **Camoufox-First Local Detection (Zero Auto-Download)**: In default `login_browser: "auto"` mode, the plugin probes read-only local locations (`camoufox_path`, `GEMINI_CAMOUFOX_PATH` / `CAMOUFOX_PATH`, `~/runtime/camoufox`, `/Applications/Camoufox.app`, platform Camoufox cache directories, and `PATH`).
  - **When Camoufox is installed**: Launches over pure-Go WebDriver BiDi using a persistent per-account `~/.gemini-web2api/accounts/<id>/camoufox-fingerprint.json` and persistent `~/.gemini-web2api/accounts/<id>/camoufox-profile/` directory. Newly logged-in accounts archive their profile automatically, legacy accounts migrating for the first time are pre-seeded with valid Google cookies, subsequent re-logins reuse the saved profile and device trust state, and deleting an account cleans up its profile directory.
  - **When Camoufox is absent or `chrome` is selected**: Launches a clean ephemeral/isolated local Chrome / Edge / Brave temporary-profile window that is removed upon exit.
- **Manual Cookie / StorageState Import**: Paste a Cookie header, Cookie-Editor JSON, Netscape `cookies.txt`, or Playwright `storage-state.json` directly in the embedded WebUI (`/v0/resource/plugins/gemini-web2api/accounts`).

---

## License

Released under the **[MIT License](./LICENSE)**:
- Original project copyright: **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)** (`Copyright (c) 2026 Mag1cFall`).
- CLIProxyAPI native plugin port copyright: `Copyright (c) 2026 jianli9158`.

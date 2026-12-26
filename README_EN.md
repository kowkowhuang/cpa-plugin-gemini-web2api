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
> This repository is a native **[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)** dynamic-library plugin port (C ABI v1 / Schema v10) of **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)**.  
> The core Google Gemini Web protocol stack (`gemini.google.com` Bard/StreamGenerate batch RPC, Chrome 154–159 rolling TLS/HTTP2 fingerprint emulation, automatic Cookie rotation, keyless Guest sessions, multi-account load balancing, and multi-protocol translation) originates from **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)** under the [MIT License](./LICENSE).

---

## Key Features

- **Pure Go Native Shared Library · Zero External Runtime Dependencies**: Uses `Mag1cFall/fhttp` and `bogdanfinn/tls-client` to emulate Chrome 154–159 rolling TLS/HTTP2 fingerprints (including `x-sec-ch-ua-not-a-border` and version pools) with a built-in pure-Go BPE tokenizer directly inside the compiled shared library (`.dylib` / `.so` / `.dll`)—no Python, Node.js, Playwright, and **strictly zero auto-download of external browser binaries** in compliance with CPA Plugin Store guidelines.
- **Full Google Gemini Web Model & Feature Coverage**:
  - **Core Chat & Reasoning Models**: `gemini-default`, `gemini-3.8-flash`, `gemini-3.5-flash-lite`, `gemini-4-carbon`, `gemini-4-argon` (with persistent multi-tier model-rename tracking, `google/` & `models/` prefix compatibility, and custom model mappings), with Thinking Level and `-task` thinking controls.
  - **Feature Variants & Multimodal**: `gemini-3.1-flash-image` (multi-image `n=1..10` generation & editing), `gemini-gif` / `gemini-video-gif`, `gemini-video` (Veo video generation), `gemini-music` (Lyria music), `gemini-canvas`, `gemini-deep-research` (with MCP SSE progress), `gemini-guided-learning`, and audio TTS/STT (`/v1/audio/*`).
  - **Extended Endpoints**: Interactions API (`/v1/interactions`, `/v1beta/interactions`), Gemini Context Caching (`/v1/cachedContents`, `/v1beta/cachedContents`), OpenAI Responses API, and MCP endpoint.
- **Keyless Guest Session + Multi-Source Google Account Pool (Camoufox-First Isolation + Chrome Fallback)**:
  - Out-of-the-box **keyless Guest session** support;
  - **Local Camoufox detection with per-account fingerprint isolation (zero auto-download)**: Detects any locally installed Camoufox binary and launches it over pure-Go WebDriver BiDi with a persistent per-account `camoufox-fingerprint.json` (C++-level hardware, Canvas/Audio seed, WebGL, font, timezone, and WebRTC leak isolation, reused on relogin). Automatically falls back to an isolated local Chrome / Edge / Brave temporary-profile window if Camoufox is not installed;
  - Also supports **Cookie / Playwright StorageState import** and built-in background Cookie rotation (`RotateCookies`).
- **Native 4-Protocol Input/Output**: Accepts and streams `chat-completions` (OpenAI Chat), `responses` (OpenAI Responses), `anthropic` (Claude Messages), and `gemini` (Google Gemini Native) formats.
- **Complete CLIProxyAPI Plugin Capabilities (All 9 Interfaces)**:
  1. `auth_provider`: Supports clicking **"Start Login"** directly in the ECPA / CPA OAuth dashboard (`auth.login_start` / `auth.login_poll`) to launch an isolated local browser (Camoufox when installed, falling back to Chrome) and auto-capture credentials, syncing 1-to-1 with `~/.cli-proxy-api/gemini-web2api-<id>.json`.
  2. `model_provider`: Static + per-credential dynamic discovery of Gemini Web models and capabilities (1M context window).
  3. `model_router`: Routes prefixed (`gemini-web/<model>`), custom `model_mapping` aliases, and unprefixed model requests.
  4. `scheduler`: Delegates to Gemini-Web2API's `AccountPool` (`round-robin` and `fill-first`), per-account concurrency limits, and per-model cooldown tracking.
  5. `executor`: Synchronous & streaming generation, client tool bridging (XML / Native Function Calling), local pure-Go BPE token counting, and multimodal file uploads.
  6. `request_lifecycle_plugin`: Tracks request completion and upstream status codes.
  7. `quota_provider`: Reports account subscription tiers (Free / Plus / Pro / Ultra), status, and per-model cooldown recovery timers in the CPA dashboard with one-click reset.
  8. `command_line_plugin`: Adds `--gemini-web2api-status` and `--gemini-web2api-login` CLI flags.
  9. `management_api` + Embedded Web Console (`/v0/resource/plugins/gemini-web2api/accounts`): Service start/stop toggle, Guest session toggle/relaunch, local Camoufox/Chrome detection & isolated login, Cookie/StorageState account import, cooldown management, and live logs.

---

## Architecture

```mermaid
flowchart LR
    Client["Client (OpenAI / Responses / Claude / Gemini)"] --> CPA["CLIProxyAPI Host"]
    CPA -->|"C ABI v1 (pluginabi)"| Plugin["gemini-web2api.{dylib,so,dll}"]
    subgraph Plugin["cpa-plugin-gemini-web2api (In-Process)"]
        Router["Model Router & Scheduler"] --> Runtime["Gemini-Web2API PluginRuntime"]
        Runtime --> Pool["Account Pool & Cooldown Store"]
        Runtime --> Mgr["Account Manager (Guest / CookieRotator / Camoufox-or-Chrome Login)"]
        Runtime --> TLS["Chrome 154-159 uTLS / HTTP2 Client"]
    end
    TLS -->|"Bard StreamGenerate / BatchExecute RPC"| Google["gemini.google.com Upstream"]
```

---

## Installation

### Option 1: Install from CLIProxyAPI Plugin Store (Recommended)
Open the CLIProxyAPI Management Center (or EasyCLIProxyAPI desktop app), navigate to **Plugins -> Store**, search for **`Gemini-Web2API`** (`gemini-web2api`), and click **Install**.

### Option 2: Download Prebuilt Binary from GitHub Releases
1. Download the archive for your platform from [Releases](https://github.com/jianli9158/cpa-plugin-gemini-web2api/releases):
   - macOS Apple Silicon: `gemini-web2api_1.1.1_darwin_arm64.zip`
   - macOS Intel: `gemini-web2api_1.1.1_darwin_amd64.zip`
   - Linux x86_64: `gemini-web2api_1.1.1_linux_amd64.zip`
   - Linux ARM64: `gemini-web2api_1.1.1_linux_arm64.zip`
   - Windows x86_64: `gemini-web2api_1.1.1_windows_amd64.zip`
2. Extract the dynamic library (`gemini-web2api.dylib` / `gemini-web2api.so` / `gemini-web2api.dll`) into CLIProxyAPI's plugin directory:
   ```text
   plugins/<goos>/<goarch>/gemini-web2api.{dylib,so,dll}
   ```

### Option 3: Build from Source
#### Prerequisites
- Go 1.26+ with `CGO_ENABLED=1`
- C compiler (macOS: Xcode Command Line Tools; Linux: GCC/Clang; Windows: MinGW-w64 / LLVM-MinGW)

#### Build Commands
```bash
git clone https://github.com/jianli9158/cpa-plugin-gemini-web2api.git
cd cpa-plugin-gemini-web2api

# Build dynamic library into dist/plugins/<goos>/<goarch>/
make build

# Run unit tests and dlopen C ABI integration tests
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
      guest_enabled: true
      continue_session: false
      per_account_concurrency: 2
      routing_strategy: "round-robin"
      account_order: ""
      model_accounts: ""
      first_event_hedge: "off"
      first_event_hedge_models: "gemini-4-carbon"
      first_event_timeout: "off"
      max_account_switches: -1
      max_quota_switches: "off"
      account_switch_interval: "off"
      task_thinking: false
      account_cooldown: "2m"
      session_ttl: "30m"
      init_timeout: "20s"
      model_prefix: "gemini-web/"
      route_unprefixed_models: true
      sync_auth_files: true
      login_browser: "auto" # auto (prefer local Camoufox, fallback to Chrome) | camoufox | chrome
      camoufox_path: ""     # optional: local Camoufox binary or .app path
      chrome_path: ""       # optional: local Chrome/Edge/Brave binary path
```

---

## Account Login & Browser Isolation

- **Camoufox-First Local Detection (Zero Auto-Download)**: In default `login_browser: "auto"` mode, the plugin probes read-only local locations (`camoufox_path`, `GEMINI_CAMOUFOX_PATH` / `CAMOUFOX_PATH`, `~/runtime/camoufox`, `/Applications/Camoufox.app`, platform Camoufox cache directories, and `PATH`).
  - **When Camoufox is installed**: Launches an isolated temporary Firefox profile over pure-Go WebDriver BiDi with a persistent per-account `~/.gemini-web2api/accounts/<id>/camoufox-fingerprint.json` (C++-level hardware tier, CPU concurrency, Canvas/Audio/font spacing seeds, WebGL, screen/window geometry, voices, media devices, timezone, and WebRTC IP-leak protection). Re-logging into an existing account automatically reuses its saved fingerprint.
  - **When Camoufox is absent or fails to start**: Seamlessly falls back to an isolated local Chrome / Edge / Brave temporary-profile window.
- **Manual Cookie / StorageState Import**: Paste a Cookie header, Cookie-Editor JSON, Netscape `cookies.txt`, or Playwright `storage-state.json` directly in the embedded WebUI (`/v0/resource/plugins/gemini-web2api/accounts`).

---

## License

Released under the **[MIT License](./LICENSE)**:
- Original project copyright: **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)** (`Copyright (c) 2026 Mag1cFall`).
- CLIProxyAPI native plugin port copyright: `Copyright (c) 2026 jianli9158`.

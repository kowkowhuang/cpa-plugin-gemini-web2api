# cpa-plugin-gemini-web2api (Gemini-Web2API for CLIProxyAPI)

<p align="center">
  <strong>简体中文</strong> | <a href="./README_EN.md">English</a>
</p>

<p align="center">
  <a href="https://github.com/Mag1cFall/Gemini-Web2API"><img src="https://img.shields.io/badge/Upstream-Mag1cFall%2FGemini--Web2API-blue?style=flat-square" alt="Upstream Gemini-Web2API" /></a>
  <a href="https://github.com/router-for-me/CLIProxyAPI"><img src="https://img.shields.io/badge/Host-CLIProxyAPI%20C%20ABI%20v1-emerald?style=flat-square" alt="CLIProxyAPI C ABI v1" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-green?style=flat-square" alt="MIT License" /></a>
</p>

> **项目说明与致谢（Upstream Attribution）**  
> 本项目是将 **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)** 完整移植为 **[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)** 原生动态库插件（Native C ABI v1 / Schema v10）的开源项目。  
> 核心协议栈（`gemini.google.com` Bard/StreamGenerate 批量 RPC、Chrome 154–159 滚动 TLS/HTTP2 指纹伪装、Cookie 自动轮换保活、免登录访客会话池、多账号轮询/填充负载均衡与多协议转换）均源自 **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)**，遵循 [MIT License](./LICENSE)。

---

## 核心特性

- **纯 Go 原生编译 · 零外部运行时依赖**：基于 `Mag1cFall/fhttp` 与 `bogdanfinn/tls-client` 模拟 Chrome 154–159 滚动 TLS/HTTP2 指纹（含 `x-sec-ch-ua-not-a-border`、`Sec-CH-UA` 与平台指纹），内置纯 Go BPE 分词器，直接编译为原生共享库（`.dylib` / `.so` / `.dll`），无需 Python、Node.js、Playwright，且严格遵守 CPA 商店规范，**绝不自动下载任何外部浏览器二进制**。
- **全功能 Google Gemini Web 模型与能力接入**：
  - **核心对话与推理模型**：支持 `gemini-default`、`gemini-3.8-flash`、`gemini-3.5-flash-lite`、`gemini-4-carbon`、`gemini-4-argon`（含自动跟踪官网多层级模型改名、`google/` 与 `models/` 前缀兼容及自定义模型映射），支持思维链（Thinking Levels）与 `-task` 模型思考控制。
  - **专属功能变体与多模态**：支持 `gemini-3.1-flash-image`（多图 `n=1..10` 绘图生成/编辑）、`gemini-gif` / `gemini-video-gif`（动图生成）、`gemini-video`（Veo 视频生成）、`gemini-music`（Lyria 音乐）、`gemini-canvas`、`gemini-deep-research`（深度研究与 MCP 进度推送）、`gemini-guided-learning` 以及语音 TTS/STT（`/v1/audio/*`）。
  - **扩展协议与上下文能力**：支持 Interactions API（`/v1/interactions`、`/v1beta/interactions`）、Gemini Context Caching（`/v1/cachedContents`、`/v1beta/cachedContents`）、OpenAI Responses API 与 MCP 协议端点。
- **免登录访客会话 + 多源 Google 账号池（Camoufox 优先隔离 + Chrome 自动回退）**：
  - 支持**免登录访客（Guest）会话**开箱即用；
  - 支持**本机 Camoufox 环境特征隔离登录**（纯本地识别，绝不自动下载，遵守 CPA 插件商店规范）：检测到本机已安装 Camoufox 时，通过纯 Go WebDriver BiDi 驱动并按账号持久化 `camoufox-fingerprint.json`（C++ 级硬件/Canvas/WebGL/Audio/字体/时区隔离，重登自动复用）；本机未安装或启动异常时**自动无缝回退到本机 Chrome / Edge / Brave 独立临时窗口**；
  - 同时支持 **Cookie / Playwright StorageState 粘贴导入**，内置后台 Cookie 自动轮换（`RotateCookies`）保活。
- **四协议原生输入输出**：同时支持 `chat-completions`（OpenAI Chat）、`responses`（OpenAI Responses）、`anthropic`（Claude Messages）与 `gemini`（Google Gemini Native）请求/流式响应。
- **全套 CLIProxyAPI 插件能力接入（9 大能力）**：
  1. `auth_provider`：支持在 ECPA / CPA 控制台直接点击 **「开始登录」** 一键拉起本机隔离浏览器（检测到 Camoufox 优先使用，未安装时自动回退 Chrome）完成登录与自动轮询（`auth.login_start` / `auth.login_poll`），并 1 对 1 自动同步至 `~/.cli-proxy-api/gemini-web2api-<id>.json`。
  2. `model_provider`：静态目录 + 按账户/访客动态发现模型目录与能力（1M 上下文窗口）。
  3. `model_router`：支持 `gemini-web/<model>` 前缀、自定义 `model_mapping` 别名及无前缀模型名自动路由。
  4. `scheduler`：复用 Gemini-Web2API 原生 `AccountPool`（支持 `round-robin` 轮询与 `fill-first` 填充策略）、按账号并发限制与按模型冷却感知调度。
  5. `executor`：同步/流式生成、客户端工具桥接（XML / Native Function Call）、本地纯 Go BPE Token 计数与多模态文件上传。
  6. `request_lifecycle_plugin`：跟踪请求完成度与状态码。
  7. `quota_provider`：在 CPA 控制台实时展示账户订阅等级（Free / Plus / Pro / Ultra）、状态与按模型冷却恢复倒计时，支持一键重置冷却。
  8. `command_line_plugin`：扩展 `--gemini-web2api-status` 与 `--gemini-web2api-login` 命令行参数。
  9. `management_api` + 内置控制台页面（`/v0/resource/plugins/gemini-web2api/accounts`）：提供服务启停、访客会话启停/重建、本机 Camoufox/Chrome 环境隔离检测与一键登录、Cookie/StorageState 账户导入、冷却清理与实时运行日志。

---

## 架构概览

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

## 安装方式

### 方式一：通过 CLIProxyAPI 插件商店安装（推荐）
在 CLIProxyAPI 管理中心（或 EasyCLIProxyAPI 桌面端）进入 **插件（Plugins） -> 插件商店（Store）**，搜索 **`Gemini-Web2API`**（ID: `gemini-web2api`）点击一键安装。

### 方式二：从 GitHub Releases 下载预编译包
1. 前往 [Releases](https://github.com/jianli9158/cpa-plugin-gemini-web2api/releases) 下载对应平台的压缩包：
   - macOS Apple Silicon: `gemini-web2api_1.1.1_darwin_arm64.zip`
   - macOS Intel: `gemini-web2api_1.1.1_darwin_amd64.zip`
   - Linux x86_64: `gemini-web2api_1.1.1_linux_amd64.zip`
   - Linux ARM64: `gemini-web2api_1.1.1_linux_arm64.zip`
   - Windows x86_64: `gemini-web2api_1.1.1_windows_amd64.zip`
2. 解压出动态库文件（`gemini-web2api.dylib` / `gemini-web2api.so` / `gemini-web2api.dll`），放入 CLIProxyAPI 的插件目录：
   ```text
   plugins/<goos>/<goarch>/gemini-web2api.{dylib,so,dll}
   ```

### 方式三：从源码构建
#### 环境要求
- Go 1.26+（需开启 `CGO_ENABLED=1`）
- C 编译器（macOS: Xcode Command Line Tools；Linux: GCC/Clang；Windows: MinGW-w64 / LLVM-MinGW）

#### 构建命令
```bash
git clone https://github.com/jianli9158/cpa-plugin-gemini-web2api.git
cd cpa-plugin-gemini-web2api

# 编译动态库到 dist/plugins/<goos>/<goarch>/
make build

# 运行完整单元测试与 dlopen C ABI 集成测试
make test
```

---

## 配置说明 (`config.yaml`)

在 CLIProxyAPI 的 `config.yaml` 中启用插件：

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
      login_browser: "auto" # auto (优先本机 Camoufox, 缺失回退 Chrome) | camoufox | chrome
      camoufox_path: ""     # 可选：手动指定本机 Camoufox 可执行文件或 .app 路径
      chrome_path: ""       # 可选：手动指定本机 Chrome/Edge/Brave 路径
```

| 配置项 | 类型 | 默认值 | 说明 |
| :--- | :---: | :---: | :--- |
| `data_dir` | `string` | `"~/.gemini-web2api"` | 插件内部账户凭证、冷却状态与请求历史数据库存储路径 |
| `guest_enabled` | `bool` | `true` | 是否开启免登录访客（`guest`）匿名会话 |
| `proxy` | `string` | `""` | 访问 `gemini.google.com` 的上游代理（支持 `http://`、`https://`、`socks5://` 与逗号分隔代理池） |
| `continue_session` | `bool` | `false` | 是否跨后续请求恢复并续接持久化网页会话（`false` 时每次新建网页会话） |
| `per_account_concurrency` | `int` | `2` | 单 Google 账号最大并发请求数 |
| `routing_strategy` | `string` | `"round-robin"` | 多账号路由策略（`round-robin` 轮询 / `fill-first` 优先占满） |
| `account_order` | `string` | `""` | `fill-first` 模式下逗号分隔的账号优先级顺序 |
| `model_accounts` | `string` | `""` | 按模型限定可用账号（如 `gemini-4-carbon:acc1|acc2`） |
| `stream_tool_text_early` | `bool` | `false` | 普通可选客户端工具请求立即流式发送正文开头，保留工具调用块识别和参数解析。启用后，已发送的工具不可用声明无法撤回重试。 |
| `first_event_hedge` | `string` | `"off"` | 首事件备用请求方式（`off` / `auto` / 正数秒或时长如 `15s`） |
| `first_event_hedge_models` | `string` | `"gemini-4-carbon"` | 启用首事件备用请求的模型列表 |
| `first_event_timeout` | `string` | `"off"` | 单次上游尝试等待首事件的超时时间（`off` 或正数秒） |
| `max_account_switches` | `int` | `-1` | 非配额失败时的单请求最大换号次数（`-1` 尝试全部可用账号） |
| `max_quota_switches` | `string` | `"off"` | 配额耗尽时的单请求最大换号次数（`off`、`0` 或正整数） |
| `account_switch_interval` | `string` | `"off"` | 单请求内换号前的最小间隔（`off` 或正数秒） |
| `task_thinking` | `bool` | `false` | 是否为 `-task` 模型暴露并允许显式指定思考等级 |
| `hidden_models` | `string` | `"gemini-canvas,gemini-guided-learning,predefined-gems"` | 从公开目录隐藏的模型列表；设为空字符串则暴露全部 |
| `account_cooldown` | `string` | `"2m"` | 账号触发限流或异常后的默认冷却时长 |
| `session_ttl` | `string` | `"30m"` | 多轮对话上下文绑定同一账号的保持时长 |
| `init_timeout` | `string` | `"20s"` | 单个账号初始化探测超时时长 |
| `model_mapping` | `map[string]string` | `{}` | 自定义模型别名映射（如 `{"my-gemini": "gemini-4-carbon"}`） |
| `model_prefix` | `string` | `"gemini-web/"` | 模型路由前缀（如 `gemini-web/gemini-4-carbon`） |
| `route_unprefixed_models` | `bool` | `true` | 是否直接路由无前缀 Gemini Web 模型（如 `gemini-4-carbon`、`gemini-3.1-flash-image`） |
| `sync_auth_files` | `bool` | `true` | 导入/删除账号时自动在 `~/.cli-proxy-api/` 下 1 对 1 同步/清理 `gemini-web2api-<id>.json` |
| `login_browser` | `string` | `"auto"` | 本机登录浏览器策略：`auto`（检测到 Camoufox 优先使用，未安装回退 Chrome）、`camoufox`、`chrome`（绝不自动下载） |
| `camoufox_path` | `string` | `""` | 可选：手动指定本机已安装的 Camoufox 路径（亦支持环境变量 `CAMOUFOX_PATH` / `GEMINI_CAMOUFOX_PATH`） |
| `chrome_path` | `string` | `""` | 可选：手动指定本机 Chrome / Edge / Brave 路径（亦支持环境变量 `GEMINI_CHROME_PATH`） |

---

## 账号登录与导入指南

启动 CLIProxyAPI 后，插件会**随服务自动启动**（若开启 `guest_enabled` 且未导入账号，还会自动初始化免登录访客会话）。支持以下三种方式管理账号：

### 方式一：在 ECPA / CPA 控制台直接点击「开始登录」或内置面板启动隔离浏览器（Camoufox 优先 / Chrome 回退）
1. 在 EasyCLIProxyAPI（或 CLIProxyAPI 管理中心）的 **OAuth 登录** 页面或插件内置管理面板（`/v0/resource/plugins/gemini-web2api/accounts`）找到 **`Gemini-Web2API`**，点击 **「开始登录」** 或 **「🦊 启动本机 Camoufox 环境隔离登录」**。
2. **智能检测与隔离策略（严格零自动下载）**：
   - 插件按以下顺序只读探测本机已安装的 Camoufox（不下载任何二进制）：
     1. 配置项 `camoufox_path` / 环境变量 `GEMINI_CAMOUFOX_PATH`、`CAMOUFOX_PATH`
     2. 插件数据目录与运行目录：`~/.gemini-web2api/runtime/camoufox`、`~/runtime/camoufox`、`~/.aistudio2api/runtime/camoufox`、`~/.cli-proxy-api/runtime/camoufox`
     3. 各平台标准安装及缓存路径：macOS `/Applications/Camoufox.app`、`~/Library/Caches/camoufox`；Windows `%LOCALAPPDATA%\camoufox\camoufox\Cache\camoufox.exe`；Linux `~/.cache/camoufox/camoufox-bin`、`/opt/camoufox/camoufox-bin` 及 `PATH`
   - **已安装 Camoufox**：启动独立临时 Profile + 每账号独立持久化的 `~/.gemini-web2api/accounts/<id>/camoufox-fingerprint.json`（C++ 级硬件档位、CPU 核数、Canvas/Audio/字体间距随机种子、WebGL、屏幕/窗口几何、语音列表、媒体设备、时区与 WebRTC 防泄漏隔离），通过纯 Go WebDriver BiDi 捕获凭证并自动关闭窗口；后续该账号点击「隔离重登」时自动复用原指纹，删除账号时一并清理。
   - **未安装 Camoufox（或启动异常）**：在 `login_browser: auto` 模式下自动无缝回退到本机 Chrome / Edge / Brave 独立临时目录窗口完成登录；WebUI 控制台亦支持单次下拉切换 `自动 (Camoufox 优先)` / `仅 Camoufox` / `仅本机 Chrome`。

### 方式二：手动粘贴 Cookie / StorageState 导入（适用于远程服务器）
在插件内置管理面板中粘贴包含 `SAPISID` 与 `__Secure-1PSID` 的浏览器请求头 Cookie 字符串、Cookie-Editor JSON 数组、Netscape `cookies.txt` 或 Playwright `storage-state.json` 内容，点击 **「导入 Cookie / StorageState 账户」**。

### 方式三：免登录访客会话（Guest Session）
开启 `guest_enabled: true` 时，插件会自动维护一个免登录访客会话（`guest`），也可在内置管理面板随时点击 **「重启访客」** 或 **「停止访客」**。

---

## 调用示例

```bash
# 调用 Gemini 4 Carbon 对话模型
curl http://127.0.0.1:8317/v1/chat/completions \
  -H "Authorization: Bearer YOUR_CPA_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-4-carbon",
    "messages": [{"role": "user", "content": "Hello!"}],
    "stream": true
  }'

# 使用 gemini-web/ 前缀显式指定路由到 Gemini-Web2API 插件
curl http://127.0.0.1:8317/v1/chat/completions \
  -H "Authorization: Bearer YOUR_CPA_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-web/gemini-3.8-flash",
    "messages": [{"role": "user", "content": "Explain quantum entanglement"}],
    "stream": true
  }'
```

---

## 开源协议 (License)

本项目基于 **[MIT License](./LICENSE)** 开源：
- 原项目版权归属于 **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)** (`Copyright (c) 2026 Mag1cFall`)。
- CLIProxyAPI 插件适配层版权归属于 `Copyright (c) 2026 jianli9158`。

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
> 本项目是将 **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)** 完整移植为 **[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)** 原生动态库插件（Native C ABI v1 / Schema v10）的开源项目，并融合了 **[Mag1cFall/AIStudio2API](https://github.com/Mag1cFall/AIStudio2API)** 同款进程内 SpiderMonkey WAA 引擎以实现轻量级实时 BotGuard 签发。  
> 核心协议栈（`gemini.google.com` WebChannel `processSession` / BatchExecute RPC、官方桌面客户端 `SOURCE_JXP = 40` 与 Chrome 154–159 滚动 TLS/HTTP2 指纹伪装、Cookie 自动轮换保活、免登录访客会话池、多账号轮询/填充负载均衡与多协议转换）遵循 [MIT License](./LICENSE)。

---

## 核心特性

- **进程内 SpiderMonkey WAA 常驻 Worker（默认开启 · 零 Chrome 进程 · 5–10 ms 实时 BotGuard 签发）**：
  - 完整集成与 `cpa-plugin-aistudio2api` 同款的进程内 SpiderMonkey WAA 引擎（纯 Go `golang.org/x/image/webp` 解码，零 `libwebp` C 依赖），通过 Gemini Web 专用 `waa-pa` 端点（`Waa/Create`）拉取并按 SHA-256 校验缓存解释器至 `<data_dir>/waa-cache/`，在账号顶层 Realm 中实时签发配对的 `{"fxd":{"qh","cid","prqid","prsid"}}` BotGuard 证明（`inner[3]` + `inner[4]`），并内置 11h30m 自动无感刷新；
  - 相比无头 Chrome 常驻池（约 3 GB+ 内存），多账号共享分片 SpiderMonkey 仅占用数十 MB 级增量内存，支持无桌面 Linux / Docker 环境稳定运行；
  - 完整开放可配置常驻 Worker 参数：`resident_worker`（`waa` / `browser` / `off`）、`warm_workers`（全量预热 / 限量预热 / 纯按需懒启动）、`max_active_workers`（LRU 自动淘汰上限）、`warm_startup_concurrency`（启动预热并发限流）与 `waa_shards`（共享分片线程上限）。
- **官方桌面客户端与网页端双画像 · 零外部运行时依赖**：
  - 默认 `desktop` 模式完整模拟官方 Gemini 桌面客户端（`Electron/36.2.1` + `GeminiWindowsApp/1.29.3 (prod)` 身份头、`SOURCE_JXP = 40` 全链路协议源标识与 `F6qrid("[null,13]")` 桌面端条款自动确认），可选 `web` 模式模拟 Chrome 154–159 滚动 TLS/HTTP2 指纹（含 `x-sec-ch-ua-not-a-border`、`Sec-CH-UA` 与平台指纹）；
  - 内置纯 Go BPE 分词器，静态编译为单一共享库（`.dylib` / `.so` / `.dll`），通过导出符号表严格收敛为 5 个 CPA C ABI 入口，可与 `aistudio2api` 等其他 SpiderMonkey 插件安全共存于同一进程；严格遵守 CPA 商店规范，**绝不自动下载任何外部浏览器二进制**。
- **新会话零卡顿 · 首字延迟（TTFT）与流式稳定性深度优化**：
  - **对齐官网 WebChannel 分步发包与 BotGuard 绑定**：严格按官方 `ofs=0`（会话配置与 BotGuard 证明）待 200 ACK 后再发 `ofs=1`（用户提示词）的顺序发包，且按 `yFc` / `_.fxe` 契约计算空正文 `qh` 哈希与非分支空 `prqid`/`prsid`，彻底消除新会话偶发卡在 488 字节仅收 `noop` 心跳的问题；
  - **断流自动续传与后台轮询防死循环**：WebChannel 长轮询遇传输闪断时按最新 `AID` 指数退避自动重连续传，且仅在恢复流程结束后才发送 `TYPE=terminate`；普通 Chat 的 `hNvQHb` 恢复轮询内置停滞次数与总时长上限并在终态失败时立即退出，杜绝后台无限轮询；
  - **思考档位路由变体与实时正文流式放行**：按 `otAQ7b` 策略项解析各思考档位的 `routingVariantId` 并写入 `x-goog-ext-525001261-bin` 第 26 字段（`header[25]`），支持旧版 `candidate[37][0][0]` 与新版结构化分步思考 `candidate[37][1]` 实时流式解码；挂载可选 `web_search` 与客户端函数工具（如 Codex Desktop）时解除整包正文缓冲，正常恢复 48/96 字节实时正文流（仅在强制要求搜索或早到 `EventCitations` 时缓冲）；生成主机异步 HTTP/2 预热，`/v1/responses` 默认实时推送思考流；
  - **多账号会话亲和性完整打通**：`scheduler.pick` 在 CPA 宿主调度下通过 `ExcludeCandidates` 排除失效/冷却/受限账号并交由宿主内置 `SessionAffinitySelector` 按 `session_id` / `prompt_cache_key` 钉住同一账号（非宿主直连模式同步支持池内会话亲和），彻底避免长上下文多轮对话跨号轮询重喂。
- **全功能 Google Gemini Web 模型与能力接入**：
  - **核心对话与推理模型**：支持 `gemini-default`、`gemini-helium`、`gemini-neon` / `gemini-4-neon`、`gemini-3.8-flash`、`gemini-3.5-flash-lite`、`gemini-4-carbon`、`gemini-4-argon`（自动跟踪官网模型改名、`google/` 与 `models/` 前缀兼容及自定义模型映射），支持常规对话三档思维链（`low` / `medium` / `high`）与 `-task` 模型控制。
  - **专属功能变体与多模态**：支持 `gemini-3.1-flash-image`（多图 `n=1..10` 绘图生成/编辑）、`gemini-gif` / `gemini-video-gif`（动图生成）、`gemini-video`（Veo 视频生成）、`gemini-music`（Lyria 音乐）、`gemini-canvas`、`gemini-deep-research`（深度研究与 MCP 进度推送）、`gemini-guided-learning` 以及语音 TTS/STT（`/v1/audio/*`）。
  - **扩展协议与上下文能力**：支持 Interactions API（`/v1/interactions`、`/v1beta/interactions`）、Gemini Context Caching（`/v1/cachedContents`、`/v1beta/cachedContents`）、OpenAI Responses API 与 MCP 协议端点。
- **免登录访客会话 + 多源 Google 账号池（Camoufox 按账号持久化资料复用 + Chrome 临时隔离回退）**：
  - **本机 Camoufox 隔离登录与资料复用**（纯本地识别，绝不自动下载）：检测到本机已安装 Camoufox 时，通过纯 Go WebDriver BiDi 启动并为每个账号在 `<accounts_dir>/<id>/` 下持久化保存独立的 `camoufox-fingerprint.json`（C++ 级硬件/Canvas/WebGL/Audio/字体/时区隔离）与 `camoufox-profile/` 浏览器资料目录；老账号首次迁移自动预注入历史有效 Google Cookie，后续点击「隔离重登」直接复用原环境与登录记忆，删除账号时一并清理；
  - **本机 Chrome 自动回退**：本机未安装 Camoufox 或指定 `chrome` 模式时，使用本机 Chrome / Edge / Brave 独立临时无痕目录完成登录，不污染日常浏览器配置；
  - 同时支持 **Cookie / Playwright StorageState 粘贴导入** 与 **免登录访客（Guest）会话**，内置后台 Cookie 自动轮换（`RotateCookies`）保活。
- **四协议原生输入输出与全套 9 大 CLIProxyAPI 插件能力**：同时支持 `chat-completions`、`responses`、`anthropic` 与 `gemini` 格式，完整接入 `auth_provider`、`model_provider`、`model_router`、`scheduler`、`executor`、`request_lifecycle_plugin`、`quota_provider`、`command_line_plugin` 与 `management_api`（内置账号管理控制台适配 CPA v8 管理接口 `/v8/management/plugins` 与 `/v8/management/plugin-routes/gemini-web2api/...`，自动携带 `X-CPA-Plugin-Generation` 并在旧版宿主回退 `/v0/management/`，后端按宿主下发的 `BasePath` / `ResourceBasePath` 动态注册）。

---

## 架构概览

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

## 安装方式

### 方式一：通过 CLIProxyAPI 插件商店安装（推荐）
在 CLIProxyAPI 管理中心（或 EasyCLIProxyAPI 桌面端）进入 **插件（Plugins） -> 插件商店（Store）**，搜索 **`Gemini-Web2API`**（ID: `gemini-web2api`）点击一键安装。

### 方式二：从 GitHub Releases 下载预编译包
1. 前往 [Releases](https://github.com/jianli9158/cpa-plugin-gemini-web2api/releases) 下载对应平台的压缩包：
   - macOS Apple Silicon: `gemini-web2api_1.3.5_darwin_arm64.zip`
   - macOS Intel: `gemini-web2api_1.3.5_darwin_amd64.zip`
   - Linux x86_64: `gemini-web2api_1.3.5_linux_amd64.zip`
   - Linux ARM64: `gemini-web2api_1.3.5_linux_arm64.zip`
   - Windows x86_64: `gemini-web2api_1.3.5_windows_amd64.zip`
   - Windows ARM64: `gemini-web2api_1.3.5_windows_arm64.zip`
2. 解压出动态库文件（`gemini-web2api.dylib` / `gemini-web2api.so` / `gemini-web2api.dll`），放入 CLIProxyAPI 的插件目录：
   ```text
   plugins/<goos>/<goarch>/gemini-web2api.{dylib,so,dll}
   ```

### 方式三：从源码构建
#### 环境要求
- Go 1.26+（需开启 `CGO_ENABLED=1`）
- Clang / LLVM C++ 工具链（macOS: Xcode Command Line Tools；Linux: Zig 0.16 / Clang；Windows: LLVM-MinGW 或 MSYS2 `clang64`）
- 预编译 SpiderMonkey 静态库（`v159.0-aistudio2api.7`）：解压至仓库根目录 `spidermonkey/`（参考 [release.yml](./.github/workflows/release.yml) 中的平台下载地址）

#### 构建命令
```bash
git clone https://github.com/jianli9158/cpa-plugin-gemini-web2api.git
cd cpa-plugin-gemini-web2api

# 将对应平台 spidermonkey-v159.0-aistudio2api.7-*.tar.gz 解压至 ./spidermonkey 后执行：
make build

# 运行完整单元测试（含 SpiderMonkey WAA 与常驻 Worker 池测试）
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
      client_profile: "desktop"     # desktop (默认官方桌面客户端 SOURCE_JXP=40) | web (Chrome 网页端)
      resident_worker: "waa"        # waa (默认进程内 SpiderMonkey) | browser (共享无头 Chrome) | off
      warm_workers: -1              # -1 全部就绪账号预热 | 0 纯按需懒加载 | N > 0 预热前 N 个账号
      max_active_workers: 0         # 0 不限制活跃数 | N > 0 超限时按 LRU 淘汰最久未用账号回待机态
      warm_startup_concurrency: 2   # 冷启动预热最大并发数
      waa_shards: 0                 # 0 自动 clamp(GOMAXPROCS/2, 2, 6) | 1-16 显式指定分片线程上限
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
      login_browser: "auto" # auto (优先本机 Camoufox, 缺失回退 Chrome) | camoufox | chrome
      camoufox_path: ""     # 可选：手动指定本机 Camoufox 可执行文件或 .app 路径
      chrome_path: ""       # 可选：手动指定本机 Chrome/Edge/Brave 路径
```

| 配置项 | 类型 | 默认值 | 说明 |
| :--- | :---: | :---: | :--- |
| `data_dir` | `string` | `"~/.gemini-web2api"` | 插件内部账户凭证、WAA 解释器缓存（`waa-cache/`）、冷却状态与请求历史数据库存储路径 |
| `client_profile` | `string` | `"desktop"` | 上游请求客户端画像：`desktop`（默认官方 Gemini 桌面客户端 `GeminiWindowsApp/1.29.3`，`SOURCE_JXP=40`）或 `web`（滚动 Chrome 154–159 网页端，`requestSource=1`） |
| `resident_worker` | `string` | `"waa"` | 常驻 BotGuard Worker 后端：`waa`（默认进程内 SpiderMonkey 引擎，低内存、零 Chrome、支持 Linux/Docker）、`browser`（共享本机无头 Chrome CDP）、`off`（关闭）；兼容旧项 `resident_browser: true`（未设 `resident_worker` 时自动映射为 `browser`） |
| `warm_workers` | `int` | `-1` | 启动时预热的常驻 Worker 数量：`-1` 全部就绪账号预热、`0` 纯按需懒加载、`N > 0` 仅预热前 N 个就绪账号 |
| `max_active_workers` | `int` | `0` | 进程内同时保持活跃的常驻 Worker 上限：`0` 不限、`N > 0` 超限时按 LRU 自动淘汰最久未用账号回待机态（下次请求透明拉起） |
| `warm_startup_concurrency` | `int` | `2` | 冷启动预热最大并发数（防止大号池同时启动冲击 CPU 与 `waa-pa`） |
| `waa_shards` | `int` | `0` | SpiderMonkey 共享分片 OS 线程上限：`0` 自动按 `clamp(GOMAXPROCS/2, 2, 6)`，`1–16` 显式指定 |
| `guest_enabled` | `bool` | `true` | 是否开启免登录访客（`guest`）匿名会话 |
| `proxy` | `string` | `""` | 访问 `gemini.google.com` 与 `waa-pa` 的上游代理（支持 `http://`、`https://`、`socks5://` 与逗号分隔代理池） |
| `continue_session` | `bool` | `false` | 是否跨后续请求恢复并续接持久化网页会话（`false` 时每次新建网页会话） |
| `per_account_concurrency` | `int` | `2` | 单 Google 账号最大并发请求数 |
| `routing_strategy` | `string` | `"round-robin"` | 多账号路由策略（`round-robin` 轮询 / `fill-first` 优先占满） |
| `account_order` | `string` | `""` | `fill-first` 模式下逗号分隔的账号优先级顺序 |
| `model_accounts` | `string` | `""` | 按模型限定可用账号（如 `gemini-4-neon:acc1\|acc2`） |
| `stream_tool_text_early` | `bool` | `false` | 普通可选客户端工具请求立即流式发送正文开头，保留工具调用块识别和参数解析。启用后，已发送的工具不可用声明无法撤回重试。 |
| `first_event_hedge` | `string` | `"off"` | 首事件备用请求方式（`off` / `auto` / 正数秒或时长如 `25s`） |
| `first_event_hedge_models` | `string` | `"gemini-4-carbon,gemini-4-argon,gemini-4-neon,gemini-neon,gemini-4-hydrogen,gemini-helium"` | 启用首事件备用请求的模型列表 |
| `first_event_timeout` | `string` | `"off"` | 单次上游尝试等待首事件的超时时间（`off`、正数秒或时长如 `180s`） |
| `max_account_switches` | `int` | `-1` | 非配额失败时的单请求最大换号次数（`-1` 尝试全部可用账号） |
| `max_quota_switches` | `string` | `"off"` | 配额耗尽时的单请求最大换号次数（`off`、`0` 或正整数） |
| `account_switch_interval` | `string` | `"off"` | 单请求内换号前的最小间隔（`off` 或正数秒） |
| `task_thinking` | `bool` | `false` | 是否为 `-task` 模型暴露并允许显式指定思考等级 |
| `hidden_models` | `string` | `"gemini-canvas,gemini-guided-learning,predefined-gems"` | 从公开目录隐藏的模型列表；设为空字符串则暴露全部 |
| `account_cooldown` | `string` | `"2m"` | 账号触发限流或异常后的默认冷却时长 |
| `session_ttl` | `string` | `"30m"` | 多轮对话上下文绑定同一账号的保持时长 |
| `init_timeout` | `string` | `"20s"` | 单个账号初始化探测超时时长 |
| `model_mapping` | `map[string]string` | `{}` | 自定义模型别名映射（如 `{"my-gemini": "gemini-4-neon"}`） |
| `model_prefix` | `string` | `"web/"` | 暴露给 CPA 目录与路由的统一模型前缀（默认所有模型均带 `web/` 前缀，如 `web/gemini-4-neon`，避免与 `aistudio2api` 同名冲突；同时兼容 `gemini-web/` 路由别名） |
| `publish_unprefixed_models` | `bool` | `false` | 为旧客户端保留无前缀目录 ID，继续接受明确的前缀路由。启用前需检查其他供应商的同名模型。 |
| `route_unprefixed_models` | `bool` | `true` | 是否直接路由无前缀 Gemini Web 模型（如 `gemini-4-neon`、`gemini-helium`） |
| `sync_auth_files` | `bool` | `true` | 导入/删除账号时自动在 `~/.cli-proxy-api/` 下 1 对 1 同步/清理 `gemini-web2api-<id>.json` |
| `login_browser` | `string` | `"auto"` | 本机登录浏览器策略：`auto`（检测到 Camoufox 优先使用，未安装回退 Chrome）、`camoufox`、`chrome`（绝不自动下载） |
| `camoufox_path` | `string` | `""` | 可选：手动指定本机已安装的 Camoufox 路径（亦支持环境变量 `CAMOUFOX_PATH` / `GEMINI_CAMOUFOX_PATH`） |
| `chrome_path` | `string` | `""` | 可选：手动指定本机 Chrome / Edge / Brave 路径（亦支持环境变量 `GEMINI_CHROME_PATH`） |

---

## 账号登录与导入指南

启动 CLIProxyAPI 后，插件会**随服务自动启动**（若开启 `guest_enabled` 且未导入账号，还会自动初始化免登录访客会话）。支持以下三种方式管理账号：

### 方式一：在 ECPA / CPA 控制台直接点击「开始登录」或内置面板启动隔离浏览器（Camoufox 优先 / Chrome 回退）
1. 在 EasyCLIProxyAPI（或 CLIProxyAPI 管理中心）的 **OAuth 登录** 页面或插件内置管理面板（`/v0/resource/plugins/gemini-web2api/accounts`）找到 **`Gemini-Web2API`**，点击 **「开始登录」** 或 **「启动本机隔离浏览器登录」**。
2. **智能检测与隔离策略（严格零自动下载）**：
   - 插件按以下顺序只读探测本机已安装的 Camoufox（不下载任何二进制）：
     1. 配置项 `camoufox_path` / 环境变量 `GEMINI_CAMOUFOX_PATH`、`CAMOUFOX_PATH`
     2. 插件数据目录与运行目录：`~/.gemini-web2api/runtime/camoufox`、`~/runtime/camoufox`、`~/.aistudio2api/runtime/camoufox`、`~/.cli-proxy-api/runtime/camoufox`
     3. 各平台标准安装及缓存路径：macOS `/Applications/Camoufox.app`、`~/Library/Caches/camoufox`；Windows `%LOCALAPPDATA%\camoufox\camoufox\Cache`（支持 `config.json` `active_version`、`browsers/*/*` 多版本缓存与直装路径）；Linux `~/.cache/camoufox`、`/opt/camoufox/camoufox-bin` 及 `PATH`
   - **已安装 Camoufox（按账号持久化资料复用）**：为每个账号在 `~/.gemini-web2api/accounts/<id>/` 下独立持久化保存 `camoufox-fingerprint.json`（C++ 级硬件/Canvas/Audio/字体/WebGL/屏幕/时区/WebRTC 防泄漏指纹）与 `camoufox-profile/` 浏览器资料目录；新增账号登录成功后自动归档资料目录，老账号首次迁移会自动预注入历史有效 Google Cookie，后续点击「隔离重登」直接复用同一浏览器资料（保留邮箱记忆与设备信任状态），删除账号时一并清理。
   - **未安装 Camoufox（或指定 Chrome）**：使用本机 Chrome / Edge / Brave 独立临时无痕目录窗口完成登录，退出即清理临时目录，不污染本机日常 Chrome 资料。

### 方式二：手动粘贴 Cookie / StorageState 导入（适用于远程服务器）
在插件内置管理面板中粘贴包含 `SAPISID` 与 `__Secure-1PSID` 的浏览器请求头 Cookie 字符串、Cookie-Editor JSON 数组、Netscape `cookies.txt` 或 Playwright `storage-state.json` 内容，点击 **「导入 Cookie / StorageState 账户」**。

### 方式三：免登录访客会话（Guest Session）
开启 `guest_enabled: true` 时，插件会自动维护一个免登录访客会话（`guest`），也可在内置管理面板随时点击 **「重启访客」** 或 **「停止访客」**。

---

## 调用示例

```bash
# 调用 Gemini 4 Neon 对话模型（带思考强度控制）
curl http://127.0.0.1:8317/v1/chat/completions \
  -H "Authorization: Bearer YOUR_CPA_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gemini-4-neon",
    "reasoning_effort": "medium",
    "messages": [{"role": "user", "content": "Hello!"}],
    "stream": true
  }'

# 使用 web/ 前缀显式指定路由到 Gemini-Web2API 插件
curl http://127.0.0.1:8317/v1/chat/completions \
  -H "Authorization: Bearer YOUR_CPA_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "web/gemini-helium",
    "messages": [{"role": "user", "content": "Explain quantum entanglement"}],
    "stream": true
  }'
```

---

## 开源协议 (License)

本项目基于 **[MIT License](./LICENSE)** 开源：
- 原项目版权归属于 **[Mag1cFall/Gemini-Web2API](https://github.com/Mag1cFall/Gemini-Web2API)** (`Copyright (c) 2026 Mag1cFall`)。
- CLIProxyAPI 插件适配层版权归属于 `Copyright (c) 2026 jianli9158`。

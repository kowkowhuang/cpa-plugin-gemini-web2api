package cpa

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Mag1cFall/Gemini-Web2API/internal/app"
	"github.com/Mag1cFall/Gemini-Web2API/internal/chromeauth"
	"github.com/Mag1cFall/Gemini-Web2API/internal/config"
	"github.com/Mag1cFall/Gemini-Web2API/internal/pluginabi"
	"github.com/Mag1cFall/Gemini-Web2API/internal/pluginapi"
)

type HostCallFunc func(method string, payload []byte) ([]byte, error)

type browserCacheEntry struct {
	key       chromeauth.BrowserDetectionOptions
	status    chromeauth.BrowserStatus
	expiresAt time.Time
}

type Plugin struct {
	mu             sync.RWMutex
	applyMu        sync.Mutex
	inflightWG     sync.WaitGroup
	ctx            context.Context
	cancel         context.CancelFunc
	pluginCfg        PluginConfig
	appCfg           config.Config
	dataDir          string
	mgmtBasePath     string
	resourceBasePath string
	runtime          *app.PluginRuntime
	hostCall       HostCallFunc
	loginStateMu   sync.Mutex
	loginStates    map[string]*loginSessionState
	chromeLogin    sync.Mutex
	browserCacheMu sync.Mutex
	browserCache   *browserCacheEntry
	catalogCacheMu sync.RWMutex
	catalogCache   *modelCatalogCache
	hostAliasesMu  sync.RWMutex
	hostAliases    map[string][]pluginapi.ModelAlias
	serviceStopped atomic.Bool
	lastRegisterNs atomic.Int64
	rrCursor       atomic.Uint64
}

type loginSessionState struct {
	CreatedAt       time.Time
	InitialAccounts map[string]struct{}
	Provider        string
	BrowserEngine   string
	FallbackReason  string
	Done            bool
	AccountID       string
	Email           string
	ErrorMessage    string
}

func NewPlugin(hostCall HostCallFunc) *Plugin {
	ctx, cancel := context.WithCancel(context.Background())
	return &Plugin{
		ctx:         ctx,
		cancel:      cancel,
		hostCall:    hostCall,
		loginStates: make(map[string]*loginSessionState),
	}
}

const (
	defaultManagementBasePath = "/v0/management"
	defaultResourceBasePath   = "/v0/resource/plugins/" + PluginID
)

func normalizeRoutePrefix(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func (p *Plugin) setManagementPaths(basePath, resourceBasePath string) {
	bp := normalizeRoutePrefix(basePath)
	rp := normalizeRoutePrefix(resourceBasePath)
	p.mu.Lock()
	if bp != "" {
		p.mgmtBasePath = bp
	}
	if rp != "" {
		p.resourceBasePath = rp
	}
	p.mu.Unlock()
}

func (p *Plugin) managementBasePath() string {
	p.mu.RLock()
	bp := p.mgmtBasePath
	p.mu.RUnlock()
	if bp != "" {
		return bp
	}
	return defaultManagementBasePath
}

func (p *Plugin) resourceBasePathValue() string {
	p.mu.RLock()
	rp := p.resourceBasePath
	p.mu.RUnlock()
	if rp != "" {
		return rp
	}
	return defaultResourceBasePath
}

func (p *Plugin) SetHostCall(fn HostCallFunc) {
	p.mu.Lock()
	p.hostCall = fn
	p.mu.Unlock()
}

func (p *Plugin) AppConfig() config.Config {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.appCfg
}

func (p *Plugin) baseContext() context.Context {
	p.mu.RLock()
	ctx := p.ctx
	p.mu.RUnlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (p *Plugin) hasHostCall() bool {
	p.mu.RLock()
	fn := p.hostCall
	p.mu.RUnlock()
	return fn != nil
}

func (p *Plugin) invalidateBrowserCache() {
	p.browserCacheMu.Lock()
	p.browserCache = nil
	p.browserCacheMu.Unlock()
}

func (p *Plugin) Runtime() (*app.PluginRuntime, error) {
	return p.ensureRuntime(false)
}

func (p *Plugin) ensureRuntime(allowStopped bool) (*app.PluginRuntime, error) {
	if !allowStopped && p.serviceStopped.Load() {
		return nil, pluginabi.NewError("service_stopped", "gemini-web2api service is currently stopped", 503)
	}
	p.mu.RLock()
	rt := p.runtime
	p.mu.RUnlock()
	if rt != nil {
		return rt, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !allowStopped && p.serviceStopped.Load() {
		return nil, pluginabi.NewError("service_stopped", "gemini-web2api service is currently stopped", 503)
	}
	if p.runtime != nil {
		return p.runtime, nil
	}
	pcfg, cfg, dataDir, err := ParsePluginConfig(nil)
	if err != nil {
		return nil, err
	}
	p.pluginCfg = pcfg
	p.appCfg = cfg
	p.dataDir = dataDir
	stopped := p.serviceStopped.Load()
	autoStart := !stopped && boolOrDefault(pcfg.AutoStart, true)
	guestEnabled := !stopped && boolOrDefault(pcfg.GuestEnabled, true)
	rt, err = app.NewPluginRuntime(p.ctx, cfg, dataDir, autoStart, guestEnabled)
	if err != nil {
		return nil, err
	}
	p.runtime = rt
	return rt, nil
}

type rpcLifecycleRequest struct {
	ConfigYAML    []byte `json:"config_yaml"`
	SchemaVersion uint32 `json:"schema_version"`
}

type rpcRegistration struct {
	SchemaVersion uint32             `json:"schema_version"`
	Metadata      pluginapi.Metadata `json:"metadata"`
	Capabilities  rpcCapabilities    `json:"capabilities"`
}

type rpcCapabilities struct {
	ModelProvider          bool                         `json:"model_provider"`
	AuthProvider           bool                         `json:"auth_provider"`
	Scheduler              bool                         `json:"scheduler"`
	ModelRouter            bool                         `json:"model_router"`
	Executor               bool                         `json:"executor"`
	ExecutorModelScope     pluginapi.ExecutorModelScope `json:"executor_model_scope"`
	ExecutorInputFormats   []string                     `json:"executor_input_formats,omitempty"`
	ExecutorOutputFormats  []string                     `json:"executor_output_formats,omitempty"`
	RequestLifecyclePlugin bool                         `json:"request_lifecycle_plugin"`
	CommandLinePlugin      bool                         `json:"command_line_plugin"`
	ManagementAPI          bool                         `json:"management_api"`
	QuotaProvider          bool                         `json:"quota_provider"`
}

func (p *Plugin) HandleMethod(method string, raw []byte) (any, error) {
	switch strings.TrimSpace(method) {
	case pluginabi.MethodPluginRegister:
		return p.handleRegister(raw)
	case pluginabi.MethodPluginReconfigure, "plugin.reload":
		return p.handleReload(raw)
	case pluginabi.MethodPluginQuiesce, "plugin.stop":
		return p.handleQuiesce()
	case pluginabi.MethodPluginShutdown:
		return p.handleShutdown()

	// Auth Provider
	case pluginabi.MethodAuthIdentifier:
		return p.handleAuthIdentifier()
	case pluginabi.MethodAuthParse:
		return p.handleAuthParse(raw)
	case pluginabi.MethodAuthLoginStart:
		return p.handleAuthLoginStart(raw)
	case pluginabi.MethodAuthLoginPoll:
		return p.handleAuthLoginPoll(raw)
	case pluginabi.MethodAuthRefresh:
		return p.handleAuthRefresh(raw)

	// Model Provider & Router
	case pluginabi.MethodModelStatic:
		return p.handleModelStatic(raw)
	case pluginabi.MethodModelForAuth:
		return p.handleModelForAuth(raw)
	case pluginabi.MethodModelRoute:
		return p.handleModelRoute(raw)

	// Executor
	case pluginabi.MethodExecutorIdentifier, "executor.prepare":
		return p.handleExecutorIdentifier()
	case pluginabi.MethodExecutorExecute:
		return p.handleExecutorExecute(raw)
	case pluginabi.MethodExecutorExecuteStream:
		return p.handleExecutorExecuteStream(raw)
	case pluginabi.MethodExecutorCountTokens:
		return p.handleExecutorCountTokens(raw)
	case pluginabi.MethodExecutorHTTPRequest, "executor.http":
		return p.handleExecutorHTTPRequest(raw)

	// Scheduler & Request Lifecycle & Quota
	case pluginabi.MethodSchedulerPick:
		return p.handleSchedulerPick(raw)
	case pluginabi.MethodRequestComplete:
		return p.handleRequestComplete(raw)
	case pluginabi.MethodQuotaIdentifier:
		return p.handleQuotaIdentifier()
	case pluginabi.MethodQuotaDescribe:
		return p.handleQuotaDescribe()
	case pluginabi.MethodQuotaFetch:
		return p.handleQuotaFetch(raw)
	case pluginabi.MethodQuotaReset:
		return p.handleQuotaReset(raw)

	// CLI & Management API
	case pluginabi.MethodCommandLineRegister, "cli.register":
		return p.handleCLIRegister()
	case pluginabi.MethodCommandLineExecute, "cli.execute":
		return p.handleCLIRun(raw)
	case pluginabi.MethodManagementRegister, "management.routes":
		return p.handleManagementRegister(raw)
	case pluginabi.MethodManagementHandle:
		return p.handleManagementHandle(raw)

	default:
		return nil, pluginabi.NewError("unsupported_method", fmt.Sprintf("unsupported plugin method %s", method), 501)
	}
}

func (p *Plugin) handleRegister(raw []byte) (any, error) {
	var req rpcLifecycleRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			var alt struct {
				ConfigYAML string `json:"config_yaml"`
			}
			if json.Unmarshal(raw, &alt) == nil && alt.ConfigYAML != "" {
				req.ConfigYAML = []byte(alt.ConfigYAML)
			}
		}
	}
	if err := p.applyConfig(req.ConfigYAML); err != nil {
		return nil, err
	}
	return rpcRegistration{
		SchemaVersion: pluginabi.SchemaVersion,
		Metadata: pluginapi.Metadata{
			Name:             PluginID,
			Version:          PluginVersion,
			Author:           "jianli9158 (Upstream: Mag1cFall)",
			GitHubRepository: "https://github.com/jianli9158/cpa-plugin-gemini-web2api",
			ConfigFields: []pluginapi.ConfigField{
				{
					Name:        "data_dir",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "~/.gemini-web2api",
					Description: "Directory storing Gemini Web accounts, SQLite request ledger, and cooldowns",
				},
				{
					Name:        "proxy",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "",
					Description: "Optional upstream HTTP/SOCKS5 proxy URL (comma-separated proxy pool supported)",
				},
				{
					Name:        "guest_enabled",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     true,
					Description: "Enable anonymous guest session fallback when no signed-in account is available",
				},
				{
					Name:        "save_history",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Save generated conversations to Google Gemini Web account history",
				},
				{
					Name:        "continue_session",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Resume persisted Gemini Web conversation sessions across subsequent requests",
				},
				{
					Name:        "per_account_concurrency",
					Type:        pluginapi.ConfigFieldTypeInteger,
					Default:     2,
					Description: "Maximum concurrent generation requests per Gemini Web account",
				},
				{
					Name:        "routing_strategy",
					Type:        pluginapi.ConfigFieldTypeEnum,
					Default:     "round-robin",
					EnumValues:  []string{"round-robin", "fill-first"},
					Description: "Account load balancing strategy (round-robin or fill-first)",
				},
				{
					Name:        "client_profile",
					Type:        pluginapi.ConfigFieldTypeEnum,
					Default:     config.Defaults["CLIENT_PROFILE"],
					EnumValues:  []string{"desktop", "web"},
					Description: "Upstream client identity profile: desktop (Windows Gemini Desktop App SOURCE_JXP=40) or web (Chrome browser SOURCE_BARD_WEB=1)",
				},
				{
					Name:        "resident_worker",
					Type:        pluginapi.ConfigFieldTypeEnum,
					Default:     config.Defaults["RESIDENT_WORKER"],
					EnumValues:  []string{"waa", "browser", "off"},
					Description: "Resident BotGuard worker mode: waa (default, lightweight in-process SpiderMonkey WAA ~30-60MB RAM, zero Chrome), browser (isolated shared headless Chrome), or off",
				},
				{
					Name:        "warm_workers",
					Type:        pluginapi.ConfigFieldTypeInteger,
					Default:     -1,
					Description: "Number of ready accounts to pre-warm on startup: -1 warms all ready accounts, 0 uses pure on-demand lazy activation, N > 0 pre-warms first N accounts",
				},
				{
					Name:        "max_active_workers",
					Type:        pluginapi.ConfigFieldTypeInteger,
					Default:     0,
					Description: "Maximum concurrent active resident workers in memory: 0 is unlimited, N > 0 evicts least-recently-used idle workers back to standby",
				},
				{
					Name:        "warm_startup_concurrency",
					Type:        pluginapi.ConfigFieldTypeInteger,
					Default:     2,
					Description: "Maximum concurrent cold-start worker initializations during startup warmup (default 2)",
				},
				{
					Name:        "waa_shards",
					Type:        pluginapi.ConfigFieldTypeInteger,
					Default:     0,
					Description: "Maximum SpiderMonkey JSContext shard OS threads for waa mode: 0 auto-scales clamp(GOMAXPROCS/2, 2, 6), positive integer sets explicit cap (1-16)",
				},
				{
					Name:        "resident_browser",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Legacy alias for resident_worker: browser (kept for backwards compatibility when resident_worker is omitted)",
				},
				{
					Name:        "publish_unprefixed_models",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Publish unprefixed catalog IDs for existing clients while keeping explicit routing aliases",
				},
				{
					Name:        "route_unprefixed_models",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     true,
					Description: "Route Gemini Web models when accounts or guest session are available",
				},
				{
					Name:        "sync_auth_files",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     true,
					Description: "Automatically sync imported Gemini Web accounts to CLIProxyAPI auths/ directory",
				},
				{
					Name:        "fake_stream",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Fake streaming: collect full response upstream before streaming events to client",
				},
				{
					Name:        "stream_tool_text_early",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Stream opening text early for optional client tools while retaining tool call parsing",
				},
				{
					Name:        "account_order",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "",
					Description: "Comma-separated account IDs ordered by priority for fill-first routing",
				},
				{
					Name:        "model_accounts",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "",
					Description: "Comma-separated model:acc1|acc2 bindings restricting specific models to specific accounts",
				},
				{
					Name:        "first_event_hedge",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     config.Defaults["FIRST_EVENT_HEDGE"],
					Description: "First-event backup hedge mode (off, auto, or positive duration/seconds)",
				},
				{
					Name:        "first_event_hedge_models",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     config.Defaults["FIRST_EVENT_HEDGE_MODELS"],
					Description: "Comma-separated model IDs eligible for first-event backup hedging",
				},
				{
					Name:        "first_event_timeout",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     config.Defaults["FIRST_EVENT_TIMEOUT"],
					Description: "Per-attempt timeout waiting for the first upstream event (off or positive seconds)",
				},
				{
					Name:        "max_account_switches",
					Type:        pluginapi.ConfigFieldTypeInteger,
					Default:     -1,
					Description: "Maximum account switches per request for non-quota failures (-1 tries all available accounts)",
				},
				{
					Name:        "max_quota_switches",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     config.Defaults["MAX_QUOTA_SWITCHES"],
					Description: "Maximum account switches per request on quota exhaustion (off, 0, or positive integer)",
				},
				{
					Name:        "account_switch_interval",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     config.Defaults["ACCOUNT_SWITCH_INTERVAL"],
					Description: "Minimum delay before switching accounts within a request (off or positive seconds)",
				},
				{
					Name:        "task_thinking",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Expose chat thinking levels on -task models and allow explicit thinking level selection",
				},
				{
					Name:        "hidden_models",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     config.Defaults["HIDDEN_MODELS"],
					Description: "Comma-separated model IDs (or predefined-gems) hidden from public API; set empty string to expose all",
				},
				{
					Name:        "login_browser",
					Type:        pluginapi.ConfigFieldTypeEnum,
					Default:     "auto",
					EnumValues:  []string{"auto", "camoufox", "chrome"},
					Description: "Local login browser strategy: auto (prefer installed Camoufox for fingerprint isolation, fallback to Chrome), camoufox, or chrome (never auto-downloads binaries)",
				},
				{
					Name:        "camoufox_path",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "",
					Description: "Optional path to a locally installed Camoufox executable or macOS Camoufox.app bundle",
				},
				{
					Name:        "chrome_path",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "",
					Description: "Optional path to a locally installed Chrome / Chromium / Edge / Brave executable",
				},
				{
					Name:        "model_mapping",
					Type:        pluginapi.ConfigFieldTypeObject,
					Default:     map[string]string{},
					Description: "Custom model alias map (YAML/JSON map or comma-separated alias:target string)",
				},
				{
					Name:        "model_prefix",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "web/",
					Description: "Model ID and routing prefix for all Gemini Web models (default: web/)",
				},
				{
					Name:        "account_cooldown",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "2m",
					Description: "Default cooldown duration after rate limit or transient account failure",
				},
				{
					Name:        "session_ttl",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "30m",
					Description: "Duration to pin multi-turn conversation sessions to the same account",
				},
				{
					Name:        "init_timeout",
					Type:        pluginapi.ConfigFieldTypeString,
					Default:     "20s",
					Description: "Timeout for initial account handshake and model catalog fetch",
				},
				{
					Name:        "log_level",
					Type:        pluginapi.ConfigFieldTypeEnum,
					Default:     "info",
					EnumValues:  []string{"debug", "info", "warn", "error"},
					Description: "Internal plugin runtime log level",
				},
				{
					Name:        "log_file",
					Type:        pluginapi.ConfigFieldTypeBoolean,
					Default:     false,
					Description: "Write rotating gemini-web2api.log file inside data_dir",
				},
			},
		},
		Capabilities: rpcCapabilities{
			ModelProvider:      true,
			AuthProvider:       true,
			Scheduler:          true,
			ModelRouter:        true,
			Executor:           true,
			ExecutorModelScope: pluginapi.ExecutorModelScopeBoth,
			ExecutorInputFormats: []string{
				"chat-completions",
				"responses",
				"anthropic",
				"gemini",
			},
			ExecutorOutputFormats: []string{
				"chat-completions",
				"responses",
				"anthropic",
				"gemini",
			},
			RequestLifecyclePlugin: false,
			CommandLinePlugin:      true,
			ManagementAPI:          true,
			QuotaProvider:          true,
		},
	}, nil
}

func (p *Plugin) handleReload(raw []byte) (any, error) {
	return p.handleRegister(raw)
}

func (p *Plugin) applyConfig(configYAML []byte) error {
	p.applyMu.Lock()
	defer p.applyMu.Unlock()

	pcfg, cfg, dataDir, err := ParsePluginConfig(configYAML)
	if err != nil {
		return err
	}
	p.invalidateBrowserCache()
	p.invalidateCatalogCache()

	p.mu.Lock()
	prevRT := p.runtime
	dirChanged := prevRT != nil && (prevRT.DataDir != dataDir || prevRT.AuthDir != pcfg.AccountsDir)
	p.pluginCfg = pcfg
	p.appCfg = cfg
	p.dataDir = dataDir
	p.lastRegisterNs.Store(time.Now().UnixNano())
	p.serviceStopped.Store(false)
	baseCtx := p.ctx

	var oldRT *app.PluginRuntime
	if dirChanged {
		oldRT = prevRT
		p.runtime = nil
		prevRT = nil
	}
	rt := prevRT
	p.mu.Unlock()

	// Close the replaced runtime BEFORE creating the new one so oldRT.Close()
	// does not close the newly opened global rotating log file.
	if oldRT != nil {
		_ = oldRT.Close()
	}

	created := false
	if rt == nil {
		newRT, newErr := app.NewPluginRuntime(baseCtx, cfg, dataDir, boolOrDefault(pcfg.AutoStart, true), boolOrDefault(pcfg.GuestEnabled, true))
		if newErr != nil {
			return newErr
		}
		p.mu.Lock()
		p.runtime = newRT
		p.mu.Unlock()
		rt = newRT
		created = true
	}

	if !created && rt != nil {
		rt.ApplyConfig(cfg, boolOrDefault(pcfg.GuestEnabled, true))
		if rt.Accounts != nil {
			rt.Accounts.Resume(boolOrDefault(pcfg.GuestEnabled, true))
		}
	}
	if boolOrDefault(pcfg.SyncAuthFiles, true) && rt != nil {
		p.setHostAuthFilesDisabled(rt, false)
	}
	return nil
}

func (p *Plugin) handleQuiesce() (any, error) {
	p.serviceStopped.Store(true)
	p.mu.RLock()
	rt := p.runtime
	syncAuth := boolOrDefault(p.pluginCfg.SyncAuthFiles, true)
	p.mu.RUnlock()
	if rt != nil && rt.Accounts != nil {
		rt.Accounts.Pause()
	}
	if syncAuth {
		p.setHostAuthFilesDisabled(rt, true)
	}
	return struct{}{}, nil
}

func (p *Plugin) handleShutdown() (any, error) {
	p.applyMu.Lock()
	defer p.applyMu.Unlock()

	p.serviceStopped.Store(true)
	p.mu.Lock()
	rt := p.runtime
	syncAuth := boolOrDefault(p.pluginCfg.SyncAuthFiles, true)
	p.runtime = nil
	cancel := p.cancel
	p.ctx, p.cancel = context.WithCancel(context.Background())
	p.mu.Unlock()

	// Cancel inflight requests first and wait for background stream handlers
	// to exit before closing the runtime or letting the host clear FFI tables.
	if cancel != nil {
		cancel()
	}
	inflightDone := make(chan struct{})
	go func() {
		p.inflightWG.Wait()
		close(inflightDone)
	}()
	select {
	case <-inflightDone:
	case <-time.After(10 * time.Second):
	}

	p.loginStateMu.Lock()
	clear(p.loginStates)
	p.loginStateMu.Unlock()
	p.invalidateBrowserCache()
	p.invalidateCatalogCache()
	if syncAuth {
		p.setHostAuthFilesDisabled(rt, true)
	}
	if rt != nil {
		_ = rt.Close()
	}
	return struct{}{}, nil
}

func (p *Plugin) callHost(method string, req any) (json.RawMessage, error) {
	p.mu.RLock()
	fn := p.hostCall
	p.mu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("host callback is unavailable")
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	raw, err := fn(method, payload)
	if err != nil {
		return nil, err
	}
	var env pluginabi.Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("decode host envelope for %s: %w", method, err)
	}
	if !env.OK {
		if env.Error != nil {
			return nil, env.Error
		}
		return nil, fmt.Errorf("host callback %s failed", method)
	}
	return env.Result, nil
}

func (p *Plugin) logHost(callbackID, level, message string, fields map[string]string) {
	req := map[string]any{
		"host_callback_id": strings.TrimSpace(callbackID),
		"level":            level,
		"message":          message,
		"fields":           fields,
	}
	_, _ = p.callHost(pluginabi.MethodHostLog, req)
}

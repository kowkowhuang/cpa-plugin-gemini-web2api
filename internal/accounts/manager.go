// Package accounts 管理账号的初始化、恢复、Cookie 轮换与运行期增删
package accounts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Mag1cFall/Gemini-Web2API/internal/auth"
	"github.com/Mag1cFall/Gemini-Web2API/internal/balancer"
	"github.com/Mag1cFall/Gemini-Web2API/internal/chromeauth"
	"github.com/Mag1cFall/Gemini-Web2API/internal/config"
	"github.com/Mag1cFall/Gemini-Web2API/internal/gemini"
	"github.com/Mag1cFall/Gemini-Web2API/internal/logging"
	"github.com/Mag1cFall/Gemini-Web2API/internal/proxypool"
	"github.com/Mag1cFall/Gemini-Web2API/internal/resident"
)

// Settings 是账号生命周期使用的配置
type Settings struct {
	// InitTimeout 是单个账号一次初始化的超时
	InitTimeout time.Duration
	// RetryInterval 是初始化失败后再次初始化的间隔
	RetryInterval time.Duration
	// Proxy 是以逗号分隔的代理池，未设置固定代理的账号与访客会话从中分配
	Proxy string
	// SaveHistory 表示生成请求写入官网历史记录
	SaveHistory bool
	// AuthDir 是管理端导入的账号写入的目录
	AuthDir string
	// Concurrency 是每个账号同时进行的上游请求数
	Concurrency int
	// ClientProfile 是账号上游请求模拟身份（"desktop" 或 "web"）
	ClientProfile string
	// DataDir 是插件数据目录，用于存放 WAA 解释器磁盘缓存等持久化文件
	DataDir string
	// ResidentWorker 控制常驻 Worker 模式："waa" | "browser" | "off"（空且 ResidentBrowser=false 时默认 off）
	ResidentWorker string
	// WarmWorkers 控制启动预热数量（-1 全部，0 按需懒加载，N > 0 预热前 N 个）
	WarmWorkers int
	// MaxActiveWorkers 控制活跃常驻 Worker 上限（0 不限，N > 0 超限时 LRU 淘汰）
	MaxActiveWorkers int
	// WarmStartupConcurrency 控制冷启动预热并发度（<= 0 默认 2）
	WarmStartupConcurrency int
	// WAAShards 控制 SpiderMonkey 分片线程上限（<= 0 自动）
	WAAShards int
	// ResidentBrowser 旧版兼容项：未显式配置 ResidentWorker 且为真时启用无头 Chrome 常驻模式
	ResidentBrowser bool
	// ChromePath 是可选的本机 Chrome / Chromium / Edge / Brave 路径覆盖
	ChromePath string
	// GuestEnabled 表示是否启用访客会话
	GuestEnabled bool
}

// Manager 为每个账号运行初始化、失败恢复与 Cookie 轮换，并支持运行期增删
type Manager struct {
	ctx      context.Context
	pool     *balancer.AccountPool
	mu       sync.Mutex
	settings Settings
	accounts map[string]*managed
	order    []string
	// guest 是访客会话的生命周期
	guest *managed
	// operations 串行化同一账号的停止与重启
	operations sync.Map
	// proxies 是未设置固定代理的账号共用的代理池，proxyCheck 请求立即检测代理池
	proxies    *proxypool.Pool
	proxyCheck chan struct{}
	// guestMu 串行化访客会话的重启
	guestMu sync.Mutex
	// initSlots 是各出口（代理 URL，直连为空）同时进行的账号初始化名额，由 mu 保护
	initSlots map[string]chan struct{}
	// proxyCancel 与 proxyDone 管理后台代理巡检协程的暂停与退出
	proxyCancel context.CancelFunc
	proxyDone   chan struct{}
	// paused 表示服务已暂停，停止账号轮换、访客保活与代理巡检
	paused bool
	// guestEnabled 表示是否允许启动或自动重建访客会话
	guestEnabled bool
	// pausedCooldowns 在 Pause 期间按账号暂存尚未过期的运行期冷却，Resume 启动时恢复
	pausedCooldowns map[string][]balancer.Cooldown
	// resident 是统一常驻 Worker 管理器（支持进程内 SpiderMonkey WAA 与无头 Chrome 两种后端）
	resident *resident.Manager
}

func buildResidentManagerOptions(settings Settings) resident.ManagerOptions {
	mode := resident.NormalizeWorkerMode(settings.ResidentWorker, settings.ResidentBrowser, resident.WorkerModeOff)
	cacheDir := ""
	if strings.TrimSpace(settings.DataDir) != "" {
		cacheDir = filepath.Join(strings.TrimSpace(settings.DataDir), "waa-cache")
	}
	return resident.ManagerOptions{
		Mode:                   mode,
		WarmWorkers:            settings.WarmWorkers,
		MaxActiveWorkers:       settings.MaxActiveWorkers,
		WarmStartupConcurrency: settings.WarmStartupConcurrency,
		WAAShards:              settings.WAAShards,
		CacheDir:               cacheDir,
		ChromePath:             strings.TrimSpace(settings.ChromePath),
	}
}

// initsPerExit 是同一出口上同时进行的账号初始化数
const initsPerExit = 2

type managed struct {
	account   auth.LoadedAccount
	cancel    context.CancelFunc
	done      chan struct{}
	firstDone chan struct{}
}

// operate 占用账号的操作锁，返回释放函数
func (m *Manager) operate(accountID string) func() {
	lock, _ := m.operations.LoadOrStore(accountID, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

// New 创建账号管理器，ctx 结束时全部账号停止
func New(ctx context.Context, pool *balancer.AccountPool, settings Settings) *Manager {
	manager := &Manager{
		ctx: ctx, pool: pool, settings: settings, accounts: make(map[string]*managed),
		proxies: proxypool.New(config.SplitList(settings.Proxy)), proxyCheck: make(chan struct{}, 1),
		guestEnabled: settings.GuestEnabled,
		resident: resident.NewManager(ctx, buildResidentManagerOptions(settings)),
	}
	pool.OnTransportError(manager.requestProxyCheck)
	pool.OnCaptcha(manager.handleCaptcha)
	return manager
}

// SetGuestEnabled 更新是否允许启动访客会话
func (m *Manager) SetGuestEnabled(enabled bool) {
	m.mu.Lock()
	m.guestEnabled = enabled
	m.settings.GuestEnabled = enabled
	m.mu.Unlock()
}

func (m *Manager) isPaused() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paused
}

func (m *Manager) isGuestEnabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.guestEnabled
}

// Pool 返回账号池
func (m *Manager) Pool() *balancer.AccountPool {
	return m.pool
}

// Settings 返回当前账号配置
func (m *Manager) Settings() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings
}

// ResidentStatus 返回常驻模拟客户端池与各账号热加载状态
func (m *Manager) ResidentStatus() resident.PoolStatus {
	if m == nil || m.resident == nil {
		return resident.PoolStatus{Accounts: []resident.AccountStatus{}}
	}
	return m.resident.Status()
}

// Start 登记并启动全部账号与访客会话，返回后首轮初始化全部结束；若启动前已进入 Pause，则仅登记账号不启动后台协程
func (m *Manager) Start(accounts []auth.LoadedAccount) {
	for _, account := range accounts {
		m.proxies.SetFixed(account.ID, fixedProxy(account))
	}
	var wait sync.WaitGroup
	for _, account := range accounts {
		wait.Add(1)
		m.launch(account, nil, nil, wait.Done)
	}
	if m.isGuestEnabled() && !m.isPaused() {
		wait.Add(1)
		m.launchGuest(nil, wait.Done)
	}
	wait.Wait()
	m.startProxyWatcher()
}

func (m *Manager) startProxyWatcher() {
	m.mu.Lock()
	if m.paused || m.proxyCancel != nil || m.ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	done := make(chan struct{})
	m.proxyCancel = cancel
	m.proxyDone = done
	m.mu.Unlock()
	go func() {
		defer close(done)
		m.watchProxies(ctx)
	}()
}

func (m *Manager) stopProxyWatcher() {
	m.mu.Lock()
	cancel := m.proxyCancel
	done := m.proxyDone
	m.proxyCancel = nil
	m.proxyDone = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// Pause 暂停全部账号后台保活协程、访客重读与代理巡检，同时释放空闲连接并快照尚未到期的冷却状态
func (m *Manager) Pause() {
	cooldowns := m.pool.Cooldowns()
	m.mu.Lock()
	if m.paused {
		m.mu.Unlock()
		return
	}
	m.paused = true
	if len(cooldowns) > 0 {
		byAccount := make(map[string][]balancer.Cooldown)
		for _, cd := range cooldowns {
			byAccount[cd.Account] = append(byAccount[cd.Account], cd)
		}
		m.pausedCooldowns = byAccount
	} else {
		m.pausedCooldowns = nil
	}
	ids := append([]string(nil), m.order...)
	m.mu.Unlock()

	m.stopProxyWatcher()

	m.guestMu.Lock()
	m.mu.Lock()
	guest := m.guest
	m.guest = nil
	m.mu.Unlock()
	if guest != nil && guest.cancel != nil {
		guest.cancel()
		<-guest.done
	}
	if client := m.pool.Client(gemini.GuestID); client != nil {
		client.CloseIdleConnections()
	}
	m.pool.Remove(gemini.GuestID)
	m.proxies.Release(gemini.GuestID)
	m.guestMu.Unlock()

	for _, id := range ids {
		unlock := m.operate(id)
		_, _ = m.stop(id)
		if client := m.pool.Client(id); client != nil {
			client.SetResident(nil)
			client.CloseIdleConnections()
		}
		unlock()
	}
	if m.resident != nil {
		m.resident.StopAll()
	}
}

func (m *Manager) takePausedCooldowns(accountID string) []balancer.Cooldown {
	m.mu.Lock()
	saved := m.pausedCooldowns[accountID]
	delete(m.pausedCooldowns, accountID)
	m.mu.Unlock()
	if len(saved) == 0 {
		return nil
	}
	now := time.Now()
	var active []balancer.Cooldown
	for _, cd := range saved {
		if now.Before(cd.Until) {
			active = append(active, cd)
		}
	}
	return active
}

// Resume 恢复被 Pause 暂停的账号轮换、访客保活与代理巡检，并保留尚未到期的运行期冷却
func (m *Manager) Resume(guestEnabled bool) {
	m.mu.Lock()
	m.guestEnabled = guestEnabled
	m.settings.GuestEnabled = guestEnabled
	if !m.paused {
		m.mu.Unlock()
		return
	}
	m.paused = false
	ids := append([]string(nil), m.order...)
	m.mu.Unlock()

	for _, id := range ids {
		unlock := m.operate(id)
		m.mu.Lock()
		entry := m.accounts[id]
		pausedNow := m.paused
		hasWorker := entry != nil && entry.cancel != nil
		m.mu.Unlock()
		if !pausedNow && entry != nil && !entry.account.Disabled && !hasWorker && m.ctx.Err() == nil {
			m.launch(entry.account, nil, nil, func() {})
		}
		unlock()
	}
	// Restore any remaining unexpired cooldowns (e.g. accounts added directly to pool or disabled)
	m.mu.Lock()
	leftover := m.pausedCooldowns
	m.pausedCooldowns = nil
	m.mu.Unlock()
	if len(leftover) > 0 {
		now := time.Now()
		var rest []balancer.Cooldown
		for _, cds := range leftover {
			for _, cd := range cds {
				if now.Before(cd.Until) {
					rest = append(rest, cd)
				}
			}
		}
		if len(rest) > 0 {
			m.pool.RestoreCooldowns(rest)
		}
	}
	if guestEnabled && m.ctx.Err() == nil {
		m.guestMu.Lock()
		m.mu.Lock()
		hasGuest := m.guest != nil
		pausedNow := m.paused
		m.mu.Unlock()
		if !hasGuest && !pausedNow {
			m.launchGuest(nil, func() {})
		}
		m.guestMu.Unlock()
	}
	m.startProxyWatcher()
}

// Close 停止全部账号、访客及代理巡检协程，并关闭池内所有客户端的空闲连接与后台遥测
func (m *Manager) Close() {
	m.mu.Lock()
	m.paused = true
	m.mu.Unlock()
	m.stopProxyWatcher()

	m.guestMu.Lock()
	m.mu.Lock()
	guest := m.guest
	m.guest = nil
	ids := append([]string(nil), m.order...)
	m.mu.Unlock()
	if guest != nil && guest.cancel != nil {
		guest.cancel()
		<-guest.done
	}
	if client := m.pool.Client(gemini.GuestID); client != nil {
		client.CloseIdleConnections()
	}
	m.guestMu.Unlock()

	closed := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		unlock := m.operate(id)
		_, _ = m.stop(id)
		if client := m.pool.Client(id); client != nil {
			client.CloseIdleConnections()
		}
		closed[id] = struct{}{}
		unlock()
	}
	for _, acc := range m.pool.Status().Accounts {
		if _, ok := closed[acc.AccountID]; ok {
			continue
		}
		if client := m.pool.Client(acc.AccountID); client != nil {
			client.SetResident(nil)
			client.CloseIdleConnections()
		}
	}
	if m.resident != nil {
		m.resident.Close()
	}
}

// guestReloadInterval 是访客会话重读首页与模型目录的间隔，与账号的默认轮换间隔相同
const guestReloadInterval = 10 * time.Minute

// chromeWaitInterval 是等待本机 Chrome 更新被拒续签材料时的轮询间隔
var chromeWaitInterval = guestReloadInterval

// launchGuest 创建访客客户端并启动其生命周期，firstDone 在首轮初始化结束时调用；previous 不为 nil 时它在新客户端首轮初始化结束前继续处理请求
func (m *Manager) launchGuest(previous *managed, firstDone func()) {
	settings := m.Settings()
	proxy, source := m.poolProxy(gemini.GuestID)
	info := balancer.AccountInfo{Source: balancer.SourceGuest, Proxy: proxy, ProxySource: source}
	if previous == nil {
		m.pool.Register(gemini.GuestID, info, false)
	} else {
		m.pool.SetInfo(gemini.GuestID, info)
	}
	client, err := gemini.NewGuestClient(proxy, settings.Concurrency)
	if err != nil {
		m.handover(gemini.GuestID, nil, previous)
		m.pool.MarkFailed(gemini.GuestID, err)
		logging.Error(gemini.GuestID, "访客会话创建失败", "错误", err)
		firstDone()
		return
	}
	if previous == nil {
		oldClient := m.pool.Client(gemini.GuestID)
		m.pool.SetClient(gemini.GuestID, client)
		if oldClient != nil && oldClient != client {
			oldClient.CloseIdleConnections()
		}
	}
	m.mu.Lock()
	if m.paused || !m.guestEnabled || m.ctx.Err() != nil {
		m.mu.Unlock()
		client.CloseIdleConnections()
		m.handover(gemini.GuestID, nil, previous)
		firstDone()
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	entry := &managed{cancel: cancel, done: make(chan struct{})}
	m.guest = entry
	m.mu.Unlock()
	go func() {
		defer close(entry.done)
		m.runGuest(ctx, proxy, client, previous, firstDone)
	}()
}

// withAccountProxyHint 在容器内经环回代理遇到网络连接或超时失败时附加宿主机代理排障说明
func withAccountProxyHint(proxyURL string, err error) error {
	if errors.Is(err, gemini.ErrTransport) || errors.Is(err, context.DeadlineExceeded) {
		return proxypool.WithLoopbackHint(proxyURL, err)
	}
	return err
}

// runGuest 初始化访客会话直到成功，之后定期重读首页与模型目录，重读失败时保留原有参数；首轮初始化结束时换下 previous
func (m *Manager) runGuest(ctx context.Context, proxy string, client *gemini.Client, previous *managed, firstDone func()) {
	first := sync.OnceFunc(firstDone)
	defer first()
	for {
		settings := m.Settings()
		started := time.Now()
		initContext, cancel := context.WithTimeout(ctx, settings.InitTimeout)
		err := client.Init(initContext)
		cancel()
		if ctx.Err() != nil {
			return
		}
		m.handover(gemini.GuestID, client, previous)
		previous = nil
		if err == nil {
			client.ObserveCatalog()
			m.pool.MarkReady(gemini.GuestID)
			logging.Info(gemini.GuestID, "访客会话就绪", "模型", len(client.Models()), "耗时", time.Since(started))
			break
		}
		err = withAccountProxyHint(proxy, err)
		retry := retryInterval(settings.RetryInterval, err)
		if m.pool.MarkFailed(gemini.GuestID, err) {
			logging.Warn(gemini.GuestID, "访客会话初始化失败", "耗时", time.Since(started), "下次重试", retry, "错误", err)
		}
		first()
		if !sleep(ctx, retry) {
			return
		}
	}
	first()
	for sleep(ctx, rotationWait(guestReloadInterval)) {
		if !m.waitCaptchaCooldown(ctx, gemini.GuestID) {
			return
		}
		before := catalogOf(client)
		initContext, cancel := context.WithTimeout(ctx, m.Settings().InitTimeout)
		err := client.Init(initContext)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			err = withAccountProxyHint(proxy, err)
			if errors.Is(err, gemini.ErrCaptcha) {
				m.pool.ReportFailure(gemini.GuestID, "", err)
				if !m.waitCaptchaCooldown(ctx, gemini.GuestID) {
					return
				}
				continue
			}
			m.pool.RecordError(gemini.GuestID, err)
			logging.Warn(gemini.GuestID, "访客会话重读失败", "下次", guestReloadInterval, "错误", err)
			continue
		}
		client.ObserveCatalog()
		logCatalogChange(gemini.GuestID, before, catalogOf(client))
	}
}

// StopGuest 停止并从账号池与代理池中移除访客会话
func (m *Manager) StopGuest() {
	m.guestMu.Lock()
	defer m.guestMu.Unlock()
	m.mu.Lock()
	m.guestEnabled = false
	m.settings.GuestEnabled = false
	entry := m.guest
	m.guest = nil
	m.mu.Unlock()
	if entry != nil {
		entry.cancel()
		<-entry.done
	}
	if client := m.pool.Client(gemini.GuestID); client != nil {
		client.CloseIdleConnections()
	}
	m.pool.Remove(gemini.GuestID)
	m.proxies.Release(gemini.GuestID)
}

// RelaunchGuest 重新创建并启动访客会话
func (m *Manager) RelaunchGuest() {
	m.SetGuestEnabled(true)
	if m.isPaused() {
		return
	}
	m.relaunchGuest()
}

// Add 登记并启动一个新导入的账号，返回后首轮初始化结束
func (m *Manager) Add(account auth.LoadedAccount) error {
	defer m.operate(account.ID)()
	m.mu.Lock()
	entry := m.accounts[account.ID]
	m.mu.Unlock()
	if entry != nil {
		if entry.firstDone != nil {
			select {
			case <-entry.firstDone:
			case <-m.ctx.Done():
				return m.ctx.Err()
			}
		}
		return nil
	}
	firstDone := make(chan struct{})
	var once sync.Once
	m.launch(account, nil, firstDone, func() { once.Do(func() { close(firstDone) }) })
	select {
	case <-firstDone:
	case <-m.ctx.Done():
		return m.ctx.Err()
	}
	return nil
}

// WaitFirstInit 等待账号首轮初始化结束（若正在初始化中）
func (m *Manager) WaitFirstInit(ctx context.Context, accountID string) {
	m.mu.Lock()
	entry := m.accounts[accountID]
	m.mu.Unlock()
	if entry == nil || entry.firstDone == nil {
		return
	}
	select {
	case <-entry.firstDone:
	case <-ctx.Done():
	case <-m.ctx.Done():
	}
}

// handover 在替换启动时让账号池改用 client，再停止 previous 的生命周期并回收旧客户端连接池；previous 为 nil 时不做任何事
func (m *Manager) handover(accountID string, client *gemini.Client, previous *managed) {
	if previous == nil {
		return
	}
	oldClient := m.pool.Client(accountID)
	if client != nil {
		m.pool.SetClient(accountID, client)
	}
	if previous.cancel != nil {
		previous.cancel()
		<-previous.done
	}
	if oldClient != nil && oldClient != client {
		oldClient.CloseIdleConnections()
	}
}

// chromeVersionFor 返回账号当前应使用的 Chrome 主版本，由测试替换以模拟跨版本切换日
var chromeVersionFor = gemini.ChromeVersion

func (m *Manager) targetChromeVersion(accountID string) int {
	if gemini.NormalizeClientProfile(m.Settings().ClientProfile) == gemini.ClientProfileDesktop {
		return gemini.DesktopChromiumMajor()
	}
	return chromeVersionFor(accountID)
}

// launch 创建账号客户端并启动其生命周期，firstDone 在首轮初始化结束或账号停用时调用；有认证文件的账号以文件当前的 Cookie、续签材料与设置启动；previous 不为 nil 时它在新客户端首轮初始化结束前继续处理请求
func (m *Manager) launch(account auth.LoadedAccount, previous *managed, firstDoneCh chan struct{}, firstDone func()) {
	if account.File != nil {
		account = account.File.Account()
	}
	settings := m.Settings()
	account.Source.ClientProfile = settings.ClientProfile
	account.Source.Chrome = m.targetChromeVersion(account.ID)
	account, entry := m.register(account, previous, firstDoneCh, &firstDone)
	if account.Disabled || m.isPaused() {
		m.handover(account.ID, nil, previous)
		firstDone()
		return
	}

	account.Source.Concurrency = settings.Concurrency
	client, err := gemini.NewClient(account.Source, account.ProxyURL, settings.SaveHistory)
	if err != nil {
		m.handover(account.ID, nil, previous)
		m.pool.MarkFailed(account.ID, err)
		logging.Error(account.ID, "账号创建失败", "错误", err)
		firstDone()
		return
	}
	if previous == nil {
		oldClient := m.pool.Client(account.ID)
		m.pool.SetClient(account.ID, client)
		if oldClient != nil && oldClient != client {
			oldClient.CloseIdleConnections()
		}
	}
	if saved := m.takePausedCooldowns(account.ID); len(saved) > 0 {
		m.pool.RestoreCooldowns(saved)
	}
	if !m.start(entry, func(ctx context.Context) {
		m.run(ctx, account, client, previous, firstDone)
	}) {
		client.CloseIdleConnections()
		m.handover(account.ID, nil, previous)
		firstDone()
	}
}

// register 为账号分配代理并在账号池登记（previous 为 nil）或更新它的信息，返回带实际代理的账号与写入管理表的条目
func (m *Manager) register(account auth.LoadedAccount, previous *managed, firstDoneCh chan struct{}, firstDone *func()) (auth.LoadedAccount, *managed) {
	proxy, source := m.accountProxy(account)
	account.ProxyURL = proxy
	info := balancer.AccountInfo{Source: "cookie", Profile: account.Profile, Proxy: proxy, ProxySource: source}
	switch {
	case account.OAuth != nil:
		info.Source = "chrome"
	case strings.EqualFold(account.Browser, chromeauth.BrowserSourceCamoufox):
		info.Source = chromeauth.BrowserSourceCamoufox
	case strings.EqualFold(account.Browser, chromeauth.BrowserSourceChromeIncognito):
		info.Source = chromeauth.BrowserSourceChromeIncognito
	}
	if account.File != nil {
		info.Path = account.File.Path()
	}
	if previous == nil {
		m.pool.Register(account.ID, info, account.Disabled)
	} else {
		m.pool.SetInfo(account.ID, info)
	}
	if firstDoneCh == nil {
		firstDoneCh = make(chan struct{})
		orig := *firstDone
		var once sync.Once
		*firstDone = func() {
			once.Do(func() { close(firstDoneCh) })
			if orig != nil {
				orig()
			}
		}
	}
	entry := &managed{account: account, firstDone: firstDoneCh}
	m.mu.Lock()
	if _, exists := m.accounts[account.ID]; !exists {
		m.order = append(m.order, account.ID)
	}
	m.accounts[account.ID] = entry
	m.mu.Unlock()
	return account, entry
}

// start 在 m.ctx 下启动账号生命周期 run，停止函数与结束信号记入 entry；服务已暂停或已退出时返回 false
func (m *Manager) start(entry *managed, run func(ctx context.Context)) bool {
	m.mu.Lock()
	if m.paused || m.ctx.Err() != nil {
		m.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(m.ctx)
	entry.cancel, entry.done = cancel, make(chan struct{})
	m.mu.Unlock()
	go func() {
		defer close(entry.done)
		run(ctx)
	}()
	return true
}

// initSlot 返回出口 proxy 上的账号初始化名额
func (m *Manager) initSlot(proxy string) chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.initSlots == nil {
		m.initSlots = make(map[string]chan struct{})
	}
	slot := m.initSlots[proxy]
	if slot == nil {
		slot = make(chan struct{}, initsPerExit)
		m.initSlots[proxy] = slot
	}
	return slot
}

// networkRetryInterval 是连接失败或初始化超时后重新初始化的间隔上限
const networkRetryInterval = 10 * time.Second

// retryInterval 返回初始化失败后的重试间隔：连接失败与超时不超过 networkRetryInterval，人机验证拦截为出口停用时长，其余错误为配置值
func retryInterval(configured time.Duration, err error) time.Duration {
	switch {
	case errors.Is(err, gemini.ErrTransport) || errors.Is(err, context.DeadlineExceeded):
		return min(configured, networkRetryInterval)
	case errors.Is(err, gemini.ErrCaptcha):
		return balancer.CaptchaCooldown
	}
	return configured
}

// run 初始化账号直到成功，之后按轮换页给出的间隔轮换 Cookie 直到 ctx 结束；首轮初始化结束时换下 previous
func (m *Manager) run(ctx context.Context, account auth.LoadedAccount, client *gemini.Client, previous *managed, firstDone func()) {
	first := sync.OnceFunc(firstDone)
	defer first()
	for {
		settings := m.Settings()
		started := time.Now()
		err := m.initialize(ctx, client, account.ProxyURL, settings.InitTimeout)
		if ctx.Err() != nil {
			return
		}
		m.handover(account.ID, client, previous)
		previous = nil
		if err == nil {
			client.ObserveCatalog()
			m.pool.MarkReady(account.ID)
			logReady(account, client, time.Since(started))
			break
		}
		err = withAccountProxyHint(account.ProxyURL, err)
		retry := retryInterval(settings.RetryInterval, err)
		if gemini.IsAuthenticationError(err) && account.OAuth == nil {
			retry = max(retry, time.Hour)
		}
		if m.pool.MarkFailed(account.ID, err) {
			logging.Error(account.ID, "账号初始化失败", "耗时", time.Since(started), "下次重试", retry, "错误", err)
		} else {
			logging.Debug(account.ID, "账号初始化失败", "错误", err)
		}
		first()
		if !sleep(ctx, retry) {
			return
		}
	}
	first()
	detachResident := m.attachResidentAsync(ctx, account, client)
	defer detachResident()
	m.runRotation(ctx, account, client)
}

// attachResidentAsync 将就绪账号热加载到常驻 Worker 池（WAA 模式下立即绑定轻量句柄并按配额后台预热，Browser 模式下异步挂载隔离页），返回卸载函数供账号停止/替换/停用时热卸载。
func (m *Manager) attachResidentAsync(ctx context.Context, account auth.LoadedAccount, client *gemini.Client) func() {
	if m.resident == nil || !m.resident.Enabled() || client == nil {
		return func() {}
	}
	var (
		mu       sync.Mutex
		detached bool
		attached gemini.ResidentRuntime
	)
	profile := m.Settings().ClientProfile
	cfg := resident.AccountConfig{
		AccountID:     account.ID,
		ProxyURL:      account.ProxyURL,
		ClientProfile: profile,
		AuthUser:      account.Source.AuthUser,
		Cookies:       client.CookiesSnapshot,
		OnCookiesUpdated: func(cookies []gemini.Cookie) {
			if mergeErr := client.MergeCookies(cookies); mergeErr != nil {
				logging.Debug(account.ID, "合并常驻 Worker Cookie 失败", "错误", mergeErr)
			}
		},
	}
	bind := func() {
		session, err := m.resident.Attach(ctx, cfg)
		mu.Lock()
		alreadyDetached := detached
		if !alreadyDetached && session != nil {
			attached = session
		}
		mu.Unlock()

		if alreadyDetached {
			if session != nil {
				m.resident.Detach(account.ID, session)
			}
			client.SetResident(nil)
			return
		}
		if session != nil {
			client.SetResident(session)
		}
		if err != nil && ctx.Err() == nil {
			logging.Warn(account.ID, "账号常驻 Worker 热加载暂未就绪，请求将自动回退无令牌通道并在后台自愈", "错误", err)
		}
	}
	if m.resident.Mode() == resident.WorkerModeWAA {
		// WAA Attach is non-blocking (warmup runs in background), so bind the handle synchronously before any first request arrives.
		bind()
	} else {
		go bind()
	}

	return func() {
		mu.Lock()
		detached = true
		sess := attached
		attached = nil
		mu.Unlock()
		client.SetResident(nil)
		if sess != nil {
			m.resident.Detach(account.ID, sess)
		}
	}
}

// runRotation 在账号首轮初始化完成后按轮换间隔持续轮换 Cookie，直到 ctx 结束或需要切换 Chrome 主版本
func (m *Manager) runRotation(ctx context.Context, account auth.LoadedAccount, client *gemini.Client) {
	rotator := gemini.NewCookieRotator(client)
	for {
		if !m.waitCaptchaCooldown(ctx, account.ID) {
			return
		}

		started := time.Now()
		before := catalogOf(client)
		next, err := rotator.Rotate(ctx)
		if ctx.Err() != nil {
			return
		}
		state := m.state(account.ID)
		switch {
		case err == nil:
			client.ObserveCatalog()
			logCatalogChange(account.ID, before, catalogOf(client))
			if state == balancer.StateAuthRequired || state == balancer.StateUnavailable {
				m.pool.MarkReady(account.ID)
				logging.Info(account.ID, "账号恢复就绪", "耗时", time.Since(started))
			} else {
				m.pool.ClearBackgroundError(account.ID)
			}
			logging.Debug(account.ID, "Cookie 轮换完成", "耗时", time.Since(started), "下次", next)
			if target := m.targetChromeVersion(account.ID); target != client.ChromeVersion() {
				logging.Info(account.ID, "Chrome 版本池前进，替换账号客户端", "旧版本", client.ChromeVersion(), "新版本", target)
				go m.replaceClient(account.ID, client)
				return
			}
		case rotationTooSoon(err):
			logging.Debug(account.ID, "Cookie 轮换过早", "下次", next)
		case gemini.IsAuthenticationError(err):
			if account.OAuth == nil {
				next = max(next, time.Hour)
			}
			if m.pool.MarkFailed(account.ID, err) {
				logging.Warn(account.ID, "账号会话失效", "下次检查", next, "错误", err)
			}
		case errors.Is(err, gemini.ErrAccountRestricted):
			if m.pool.MarkFailed(account.ID, err) {
				logging.Warn(account.ID, "账号不可用", "下次检查", next, "错误", err)
			}
		case errors.Is(err, gemini.ErrCaptcha):
			m.pool.ReportFailure(account.ID, "", err)
			continue
		default:
			m.pool.RecordError(account.ID, err)
			logging.Warn(account.ID, "Cookie 轮换失败", "下次", next, "错误", err)
		}
		if !sleep(ctx, rotationWait(next)) {
			return
		}
	}
}

// replaceClient 在账号的 Chrome 主版本前进后整体替换客户端，新客户端首轮初始化结束前旧客户端继续处理请求
func (m *Manager) replaceClient(accountID string, previous *gemini.Client) {
	if m.ctx.Err() != nil {
		return
	}
	defer m.operate(accountID)()
	if m.ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	entry := m.accounts[accountID]
	m.mu.Unlock()
	if entry == nil || entry.account.Disabled || m.pool.Client(accountID) != previous {
		return
	}
	_ = m.await(func(firstDone func()) { m.launch(entry.account, entry, nil, firstDone) })
}

// rotationJitter 是周期轮换的随机错峰上限，避免同一出口的多个账号同时发出轮换与重读请求
const rotationJitter = 30 * time.Second

// rotationWait 在长周期轮换间隔上加随机错峰，短间隔与设备绑定主动刷新保持原值
func rotationWait(next time.Duration) time.Duration {
	if next < guestReloadInterval {
		return next
	}
	return next + rand.N(rotationJitter)
}

// waitCaptchaCooldown 在账号处于人机验证冷却期间暂停后台请求，冷却结束、被手动清除或 ctx 取消时返回
func (m *Manager) waitCaptchaCooldown(ctx context.Context, accountID string) bool {
	for {
		until := m.pool.CaptchaCooldownUntil(accountID)
		wait := time.Until(until)
		if until.IsZero() || wait <= 0 {
			return true
		}
		changed := m.pool.Changed()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-changed:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// initialize 占用出口 proxy 上的一个初始化名额后，在 timeout 内完成客户端首页与用量初始化
func (m *Manager) initialize(ctx context.Context, client *gemini.Client, proxy string, timeout time.Duration) error {
	slot := m.initSlot(proxy)
	select {
	case slot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-slot }()
	return initialize(ctx, client, timeout)
}
// initialize 读取首页参数、模型目录、偏好与用量；官网不提供该账号用量数据时（例如 Google Workspace 账号）照常就绪
func initialize(ctx context.Context, client *gemini.Client, timeout time.Duration) error {
	initContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := client.Init(initContext); err != nil {
		return err
	}
	if _, err := client.FetchUsage(initContext); err != nil && !errors.Is(err, gemini.ErrUsageUnavailable) {
		return err
	}
	return nil
}

// rotationTooSoon 判断轮换失败是否为距上次轮换过近的 429，排除人机验证拦截
func rotationTooSoon(err error) bool {
	var protocolErr *gemini.ProtocolError
	return !errors.Is(err, gemini.ErrCaptcha) && errors.As(err, &protocolErr) && protocolErr.Code == 429
}

func logReady(account auth.LoadedAccount, client *gemini.Client, duration time.Duration) {
	fields := []any{"模型", len(client.Models()), "窗口", client.ContextWindow()}
	if tier := client.Tier(); tier != "" {
		fields = append([]any{"层级", tier}, fields...)
	}
	if email := client.Email(); email != "" {
		fields = append([]any{"邮箱", email}, fields...)
	}
	if account.ProxyURL != "" {
		fields = append(fields, "代理", proxypool.Redact(account.ProxyURL))
	}
	fields = append(fields, "耗时", duration)
	logging.Info(account.ID, "账号就绪", fields...)
}

// accountCatalog 是账号的层级与模型 ID，用于发现定期重读后的变化
type accountCatalog struct {
	tier   string
	models []string
}

func catalogOf(client *gemini.Client) accountCatalog {
	catalog := accountCatalog{tier: client.Tier()}
	for _, model := range client.Models() {
		catalog.models = append(catalog.models, model.ID)
	}
	return catalog
}

// logCatalogChange 在账号层级变化时写一条警告，模型目录变化时写一行日志列出增减的模型
func logCatalogChange(accountID string, before, after accountCatalog) {
	if before.tier != after.tier {
		logging.Warn(accountID, "账号订阅层级变化", "层级", before.tier+" → "+after.tier)
	}
	var fields []any
	if added := missingFrom(after.models, before.models); len(added) > 0 {
		fields = append(fields, "新增", strings.Join(added, ","))
	}
	if removed := missingFrom(before.models, after.models); len(removed) > 0 {
		fields = append(fields, "移除", strings.Join(removed, ","))
	}
	if len(fields) > 0 {
		logging.Info(accountID, "账号模型目录变化", fields...)
	}
}

// missingFrom 返回 ids 中不在 others 里的 ID
func missingFrom(ids, others []string) []string {
	var missing []string
	for _, id := range ids {
		if !slices.Contains(others, id) {
			missing = append(missing, id)
		}
	}
	return missing
}

func (m *Manager) state(accountID string) string {
	for _, account := range m.pool.Status().Accounts {
		if account.AccountID == accountID {
			return account.State
		}
	}
	return ""
}

// stop 停止账号的生命周期协程并等待其退出
func (m *Manager) stop(accountID string) (*managed, error) {
	m.mu.Lock()
	entry := m.accounts[accountID]
	var cancel context.CancelFunc
	var done chan struct{}
	if entry != nil && entry.cancel != nil {
		cancel, done = entry.cancel, entry.done
		entry.cancel = nil
	}
	m.mu.Unlock()
	if entry == nil {
		return nil, fmt.Errorf("账号 %q 不存在", accountID)
	}
	if cancel != nil {
		cancel()
		<-done
	}
	return entry, nil
}

// Remove 停止并删除账号与其认证状态文件
func (m *Manager) Remove(accountID string) error {
	defer m.operate(accountID)()
	entry, err := m.stop(accountID)
	if err != nil {
		return err
	}
	m.pool.Remove(accountID)
	m.proxies.Release(accountID)
	m.mu.Lock()
	delete(m.accounts, accountID)
	for index, id := range m.order {
		if id == accountID {
			m.order = append(m.order[:index], m.order[index+1:]...)
			break
		}
	}
	m.mu.Unlock()
	if entry.account.File != nil {
		entry.account.File.Detach()
		path := entry.account.File.Path()
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("删除认证状态 %s: %w", path, err)
		}
		_ = os.Remove(filepath.Join(filepath.Dir(path), chromeauth.CamoufoxFingerprintFileName))
		_ = os.RemoveAll(filepath.Join(filepath.Dir(path), chromeauth.CamoufoxProfileDirName))
		_ = os.Remove(filepath.Dir(path))
	}
	logging.Info(accountID, "账号已删除")
	return nil
}

// SetEnabled 启用或停用账号并写回认证状态
func (m *Manager) SetEnabled(accountID string, enabled bool) error {
	defer m.operate(accountID)()
	entry, err := m.stop(accountID)
	if err != nil {
		return err
	}
	if entry.account.File != nil {
		if err := entry.account.File.SetDisabled(!enabled); err != nil {
			if !entry.account.Disabled {
				_ = m.restart(entry.account)
			}
			return err
		}
	}
	entry.account.Disabled = !enabled
	if !enabled {
		m.pool.SetDisabled(accountID, true)
		logging.Info(accountID, "账号已停用")
		return nil
	}
	m.pool.SetDisabled(accountID, false)
	logging.Info(accountID, "账号已启用")
	return m.restart(entry.account)
}

// SetProxy 修改账号固定代理并重新初始化账号，空值表示从代理池分配，direct 表示直连，pool: 前缀按代理池条目唯一标识解析为真实地址
func (m *Manager) SetProxy(accountID string, proxy string) error {
	resolved, err := m.ResolveProxy(proxy)
	if err != nil {
		return err
	}
	proxy = resolved
	if proxy != "" && proxy != proxypool.Direct {
		if _, err := chromeauth.ValidateProxy(proxy); err != nil {
			return err
		}
	}
	defer m.operate(accountID)()
	entry, err := m.stop(accountID)
	if err != nil {
		return err
	}
	if entry.account.File != nil {
		if err := entry.account.File.SetProxy(proxy); err != nil {
			if !entry.account.Disabled {
				_ = m.restart(entry.account)
			}
			return err
		}
	}
	entry.account.ProxyURL, _ = m.accountProxy(entry.account)
	logging.Info(accountID, "账号代理已更新", "代理", cmp.Or(proxypool.Redact(entry.account.ProxyURL), "直连"))
	return m.restart(entry.account)
}

// TemporaryClient 以停用账号当前的认证状态新建并初始化一个不进入账号池的客户端，账号保持停用
func (m *Manager) TemporaryClient(ctx context.Context, accountID string) (*gemini.Client, error) {
	m.mu.Lock()
	entry := m.accounts[accountID]
	settings := m.settings
	m.mu.Unlock()
	if entry == nil {
		return nil, fmt.Errorf("账号 %q 不存在", accountID)
	}
	account := entry.account
	if account.File != nil {
		account = account.File.Account()
	}
	account.Source.ClientProfile = settings.ClientProfile
	account.Source.Chrome = m.targetChromeVersion(account.ID)
	proxy := fixedProxy(account)
	switch proxy {
	case "":
		proxy = m.importProxy()
	case proxypool.Direct:
		proxy = ""
	}
	account.ProxyURL = proxy
	account.Source.Concurrency = settings.Concurrency
	client, err := gemini.NewClient(account.Source, proxy, settings.SaveHistory)
	if err != nil {
		return nil, err
	}
	if err := m.initialize(ctx, client, proxy, settings.InitTimeout); err != nil {
		client.CloseIdleConnections()
		return nil, withAccountProxyHint(proxy, err)
	}
	return client, nil
}

// Verify 重新初始化账号并返回结果
func (m *Manager) Verify(accountID string) error {
	defer m.operate(accountID)()
	if m.isPaused() {
		return fmt.Errorf("服务已暂停，无法验证账号 %q", accountID)
	}
	entry, err := m.stop(accountID)
	if err != nil {
		return err
	}
	if entry.account.Disabled {
		return fmt.Errorf("账号 %q 已停用", accountID)
	}
	logging.Info(accountID, "账号重新验证")
	if err := m.restart(entry.account); err != nil {
		return err
	}
	for _, account := range m.pool.Status().Accounts {
		if account.AccountID == accountID && account.State != balancer.StateReady && account.State != balancer.StateCooldown {
			if strings.TrimSpace(account.LastError) != "" {
				return errors.New(account.LastError)
			}
			return fmt.Errorf("账号 %q 验证未就绪 (状态: %s)", accountID, account.State)
		}
	}
	return nil
}

// SetSettings 修改账号配置并并行以新设置替换受影响账号的客户端，新客户端首轮初始化结束前旧客户端照常处理请求：代理池变化时为分到的代理有变化的账号与访客会话，历史记录变化时为全部账号，并发设置变化时为全部账号与访客会话
func (m *Manager) SetSettings(settings Settings) {
	m.mu.Lock()
	previous := m.settings
	m.settings = settings
	m.guestEnabled = settings.GuestEnabled
	paused := m.paused
	ids := append([]string(nil), m.order...)
	m.mu.Unlock()
	if previous.Proxy != settings.Proxy {
		m.proxies.SetProxies(config.SplitList(settings.Proxy))
		if !paused {
			m.requestProxyCheck()
		}
	}
	prevResOpts := buildResidentManagerOptions(previous)
	nextResOpts := buildResidentManagerOptions(settings)
	residentChanged := prevResOpts != nextResOpts
	residentReattach := prevResOpts.Mode != nextResOpts.Mode || (nextResOpts.Mode == resident.WorkerModeBrowser && prevResOpts.ChromePath != nextResOpts.ChromePath)
	if m.resident != nil && residentChanged {
		if residentReattach || nextResOpts.Mode == resident.WorkerModeOff {
			for _, id := range ids {
				if client := m.pool.Client(id); client != nil {
					client.SetResident(nil)
				}
			}
		}
		m.resident.Configure(nextResOpts)
	}
	if paused {
		return
	}
	var wait sync.WaitGroup
	for _, id := range ids {
		wait.Add(1)
		go func() {
			defer wait.Done()
			defer m.operate(id)()
			m.mu.Lock()
			entry := m.accounts[id]
			m.mu.Unlock()
			if entry == nil || entry.account.Disabled || m.isPaused() {
				return
			}
			account := entry.account
			proxyChanged := usesGlobalProxy(account) && m.proxies.Assign(id) != account.ProxyURL
			profileChanged := gemini.NormalizeClientProfile(previous.ClientProfile) != gemini.NormalizeClientProfile(settings.ClientProfile)
			if proxyChanged || profileChanged || (residentReattach && nextResOpts.Mode != resident.WorkerModeOff) || previous.SaveHistory != settings.SaveHistory || previous.Concurrency != settings.Concurrency {
				_ = m.await(func(firstDone func()) { m.launch(account, entry, nil, firstDone) })
			}
		}()
	}
	if settings.GuestEnabled && (previous.Proxy != settings.Proxy || previous.Concurrency != settings.Concurrency) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			m.relaunchGuest()
		}()
	}
	wait.Wait()
}

// usesGlobalProxy 报告账号没有固定代理、从代理池分配
func usesGlobalProxy(account auth.LoadedAccount) bool {
	return fixedProxy(account) == ""
}

// restart 以新客户端重新启动账号并等待首轮初始化结束
func (m *Manager) restart(account auth.LoadedAccount) error {
	return m.await(func(firstDone func()) { m.launch(account, nil, nil, firstDone) })
}

// await 调用 launch 并等待它的首轮初始化结束或服务停止
func (m *Manager) await(launch func(firstDone func())) error {
	done := make(chan struct{})
	launch(sync.OnceFunc(func() { close(done) }))
	select {
	case <-done:
		return nil
	case <-m.ctx.Done():
		return m.ctx.Err()
	}
}

// IDs 返回按登记顺序排列的账号 ID
func (m *Manager) IDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.order...)
}



// ImportCookie 从 Cookie Header、浏览器导出的 JSON 或 Netscape cookies.txt 导入账号并启动
func (m *Manager) ImportCookie(ctx context.Context, cookies string, id string, proxy string, authUser int) (string, error) {
	resolvedProxy, err := m.ResolveProxy(proxy)
	if err != nil {
		return "", err
	}
	path, _, err := chromeauth.ImportCookies(ctx, chromeauth.CookieImportOptions{Cookies: cookies, ID: id, Output: m.Settings().AuthDir, Proxy: resolvedProxy, RequestProxy: m.importProxy(), AuthUser: authUser})
	if err != nil {
		return "", err
	}
	return m.addFile(path)
}

// UpdateAccountCookie 按原账号邮箱在粘贴的新 Cookie 中匹配会话后就地更新该账号凭据，直接写入原认证文件并保留原账号 ID，不匹配时原凭据不动
func (m *Manager) UpdateAccountCookie(ctx context.Context, id string, expectedEmail string, cookies string) (string, error) {
	var targetPath string
	var previousFile *auth.File
	m.mu.Lock()
	if entry := m.accounts[id]; entry != nil && entry.account.File != nil {
		previousFile = entry.account.File
		targetPath = previousFile.Path()
	}
	m.mu.Unlock()
	path, _, err := chromeauth.UpdateAccountCookies(ctx, chromeauth.CookieImportOptions{
		Cookies: cookies, ID: id, ExpectedEmail: expectedEmail, Output: m.Settings().AuthDir, TargetPath: targetPath, RequestProxy: m.importProxy(),
	})
	if err != nil {
		return "", err
	}
	if previousFile != nil {
		previousFile.Detach()
	}
	return m.addFile(path)
}

// ImportState 校验 setup --remote 上传的认证状态，写入认证目录后新增或更新账号
func (m *Manager) ImportState(data []byte) (string, error) {
	var state auth.StorageState
	if err := json.Unmarshal(data, &state); err != nil {
		return "", fmt.Errorf("认证状态无效: %w", err)
	}
	state.Metadata.ID = chromeauth.AccountID(state.Metadata.ID)
	path := filepath.Join(m.Settings().AuthDir, state.Metadata.ID, "storage-state.json")
	state.Metadata = auth.Inherit(path, state.Metadata)
	file, err := auth.New(path, state)
	if err != nil {
		return "", err
	}
	unlock := m.operate(state.Metadata.ID)
	m.mu.Lock()
	existing := m.accounts[state.Metadata.ID]
	m.mu.Unlock()
	if err := file.Write(); err != nil {
		unlock()
		return "", err
	}
	if existing != nil && existing.account.File != nil {
		existing.account.File.Detach()
	}
	unlock()
	return m.addFile(file.Path())
}

// addFile 读取认证状态文件，账号已存在时以新文件替换该账号的客户端并在新客户端首轮初始化结束前由旧客户端处理请求，否则新增
func (m *Manager) addFile(path string) (string, error) {
	file, err := auth.Load(path)
	if err != nil {
		return "", err
	}
	account := file.Account()
	m.mu.Lock()
	_, exists := m.accounts[account.ID]
	m.mu.Unlock()
	if exists {
		defer m.operate(account.ID)()
		m.mu.Lock()
		previous := m.accounts[account.ID]
		m.mu.Unlock()
		if previous != nil && previous.account.File != nil && previous.account.File != account.File {
			previous.account.File.Detach()
		}
		logging.Info(account.ID, "账号认证已更新")
		return account.ID, m.await(func(firstDone func()) { m.launch(account, previous, nil, firstDone) })
	}
	logging.Info(account.ID, "账号已导入")
	return account.ID, m.Add(account)
}

// SetPairingRenewal 更新账号的远程配对续签凭据摘要并写回
func (m *Manager) SetPairingRenewal(accountID string, digest string) error {
	m.mu.Lock()
	entry := m.accounts[accountID]
	m.mu.Unlock()
	if entry == nil {
		return fmt.Errorf("账号 %q 不存在", accountID)
	}
	return entry.account.File.SetPairingRenewal(digest)
}

// PairingRenewal 返回账号保存的远程配对续签凭据摘要，账号不存在或没有远程配对时为空
func (m *Manager) PairingRenewal(accountID string) string {
	m.mu.Lock()
	entry := m.accounts[accountID]
	m.mu.Unlock()
	if entry == nil {
		return ""
	}
	return entry.account.File.Metadata().PairingRenewal
}

func sleep(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

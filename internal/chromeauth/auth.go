package chromeauth

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"

	"strings"
	"time"

	"github.com/Mag1cFall/Gemini-Web2API/internal/auth"
	"github.com/Mag1cFall/Gemini-Web2API/internal/gemini"
	"github.com/Mag1cFall/Gemini-Web2API/internal/proxypool"
)

const (
	defaultImportLanguage = "en-US,en;q=0.9"
	storageFileName       = "storage-state.json"
)

var slugPattern = regexp.MustCompile(`[^a-z0-9]+`)


// pendingImport 是通过验证后写入 path 的认证状态与验证请求使用的代理；path 为空时在验证首页邮箱后写入 output/<id>/storage-state.json
type pendingImport struct {
	state        auth.StorageState
	path         string
	output       string
	requestProxy string
}

// CookieImportOptions 保存 Cookie 导入参数，Cookies 为 Cookie Header、Playwright storage-state.json、浏览器导出的 JSON 或 Netscape cookies.txt
type CookieImportOptions struct {
	Cookies      string
	ID           string
	Output       string
	Proxy        string
	RequestProxy string
	// AuthUser 是目标账号在浏览器多账号登录中的序号，即官网地址 /u/N 中的 N
	AuthUser int
	// ExpectedEmail 是就地更新账号时核对的原账号邮箱，空值时按原状态文件中的邮箱或账号 ID 匹配
	ExpectedEmail string
	// TargetPath 是就地更新已有账号时的原状态文件路径，非空时保留原账号 ID 并直接覆盖该路径
	TargetPath string
}

const maxCookieAuthUsers = 10

// ImportCookies 从 Cookie 文本生成账号状态，返回状态文件路径与模型数；ID 留空时在验证通过后按首页邮箱自动生成
func ImportCookies(ctx context.Context, options CookieImportOptions) (string, int, error) {
	id := ""
	if strings.TrimSpace(options.ID) != "" {
		id = AccountID(options.ID)
		if id == "" {
			return "", 0, fmt.Errorf("id 必须包含英文字母或数字")
		}
	}
	if options.AuthUser < 0 {
		return "", 0, fmt.Errorf("authuser 不能为负数")
	}
	cookies, err := parseCookies(options.Cookies)
	if err != nil {
		return "", 0, err
	}
	path := ""
	if id != "" {
		path = filepath.Join(options.Output, id, storageFileName)
	}
	metadata, requestProxy, err := importIdentity(path, auth.Metadata{
		ID:       id,
		Proxy:    options.Proxy,
		Source:   auth.ImportSource{Browser: "cookie-header"},
		Language: defaultImportLanguage,
		AuthUser: options.AuthUser,
	}, options.RequestProxy)
	if err != nil {
		return "", 0, err
	}
	pending := pendingImport{state: auth.StorageState{Cookies: cookies, Metadata: metadata}, path: path, output: options.Output, requestProxy: requestProxy}
	paths, modelCount, err := validateAndWriteImport(ctx, pending)
	if err != nil {
		return "", 0, withMissingCookieHint(cookies, err)
	}
	return paths[0], modelCount, nil
}

// UpdateAccountCookies 按原账号邮箱在粘贴的 Cookie 中匹配会话（多账号 Cookie 逐个序号核对），命中后更新账号状态并保留原有代理与设置，不匹配时原文件不动；TargetPath 非空时直接覆盖原路径并保留原账号 ID
func UpdateAccountCookies(ctx context.Context, options CookieImportOptions) (string, int, error) {
	id := strings.TrimSpace(options.ID)
	path := strings.TrimSpace(options.TargetPath)
	if path == "" {
		id = AccountID(id)
		if id == "" {
			return "", 0, fmt.Errorf("id 必须包含英文字母或数字")
		}
		path = filepath.Join(options.Output, id, storageFileName)
	} else if id == "" {
		return "", 0, fmt.Errorf("id 必须包含英文字母或数字")
	}
	cookies, err := parseCookies(options.Cookies)
	if err != nil {
		return "", 0, err
	}
	metadata, requestProxy, err := importIdentity(path, auth.Metadata{
		ID: id, Proxy: options.Proxy, Source: auth.ImportSource{Browser: "cookie-header"},
		Language: defaultImportLanguage,
	}, options.RequestProxy)
	if err != nil {
		return "", 0, err
	}
	expectedEmail := strings.ToLower(strings.TrimSpace(cmp.Or(options.ExpectedEmail, metadata.Email)))
	var seenEmails []string
	for authUser := range maxCookieAuthUsers {
		sessionCookies := append([]auth.StateCookie(nil), cookies...)
		source := gemini.AccountSource{
			ID: id, Cookies: auth.GeminiCookies(sessionCookies),
			Language: metadata.Language, AuthUser: authUser, Chrome: gemini.ChromeVersion(id),
			DisableTelemetry: true,
			Save: func(updated []gemini.Cookie) error {
				sessionCookies = auth.StateCookies(updated)
				return nil
			},
		}
		client, err := newValidationClient(source, requestProxy)
		if err != nil {
			return "", 0, fmt.Errorf("验证账号 %s: %w", id, err)
		}
		attempt, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = client.Init(attempt)
		foundEmail := strings.ToLower(strings.TrimSpace(client.Email()))
		matched := err == nil && foundEmail != "" && ((expectedEmail != "" && foundEmail == expectedEmail) || (expectedEmail == "" && AccountID(foundEmail) == id))
		if matched {
			if _, usageErr := client.FetchUsage(attempt); usageErr != nil && !errors.Is(usageErr, gemini.ErrUsageUnavailable) {
				err = usageErr
			}
			cancel()
			modelCount := len(client.Models())
			client.CloseIdleConnections()
			if err != nil {
				return "", 0, fmt.Errorf("验证账号 %s: %w", id, withMissingCookieHint(cookies, withImportProxyHint(requestProxy, err)))
			}
			metadata.AuthUser = authUser
			metadata.Email = foundEmail
			file, err := auth.New(path, auth.StorageState{Cookies: sessionCookies, Metadata: metadata})
			if err != nil {
				return "", 0, err
			}
			if err := file.Write(); err != nil {
				return "", 0, err
			}
			return file.Path(), modelCount, nil
		}
		cancel()
		client.CloseIdleConnections()
		if authUser > 0 && (err != nil || foundEmail == "" || slices.Contains(seenEmails, foundEmail)) {
			break
		}
		if err != nil {
			return "", 0, fmt.Errorf("验证账号 %s: %w", id, withMissingCookieHint(cookies, withImportProxyHint(requestProxy, err)))
		}
		if foundEmail != "" {
			seenEmails = append(seenEmails, foundEmail)
		}
	}
	return "", 0, fmt.Errorf("这份 Cookie 不属于 %s", cmp.Or(expectedEmail, id))
}

// importIdentity 返回写入 path 的账号身份与导入请求使用的代理：账号已导入过时沿用它的停用标记、配对续签摘要与未重新填写的固定代理
func importIdentity(path string, metadata auth.Metadata, fallback string) (auth.Metadata, string, error) {
	metadata.Proxy = strings.TrimSpace(metadata.Proxy)
	if path != "" {
		metadata = auth.Inherit(path, metadata)
	}
	fixed, requestProxy, err := importProxies(metadata.Proxy, fallback)
	metadata.Proxy = fixed
	return metadata, requestProxy, err
}

func importProxies(proxy string, fallback string) (string, string, error) {
	proxy = strings.TrimSpace(proxy)
	if proxy == proxypool.Direct {
		return proxy, "", nil
	}
	fixed, err := ValidateProxy(proxy)
	if err != nil {
		return "", "", err
	}
	return fixed, cmp.Or(fixed, fallback), nil
}

// withImportProxyHint 在导入遇到网络连接或超时失败时为容器内的环回代理附加排障说明
func withImportProxyHint(proxyURL string, err error) error {
	if errors.Is(err, gemini.ErrTransport) || errors.Is(err, context.DeadlineExceeded) {
		return proxypool.WithLoopbackHint(proxyURL, err)
	}
	return err
}

// ValidateProxy 校验 HTTP、HTTPS、SOCKS4 或 SOCKS5 代理 URL 并返回去掉空白的值
func ValidateProxy(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" {
		return "", fmt.Errorf("proxy 必须是 http、https、socks4、socks4a、socks5 或 socks5h URL")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks4", "socks4a", "socks5", "socks5h":
		return value, nil
	default:
		return "", fmt.Errorf("proxy 必须是 http、https、socks4、socks4a、socks5 或 socks5h URL")
	}
}

// validationClient 是导入与发现验证账号时使用的最小客户端接口，便于离线测试替换上游
type validationClient interface {
	Init(context.Context) error
	FetchUsage(context.Context) (gemini.UsageInfo, error)
	Email() string
	Models() []gemini.Model
	CloseIdleConnections()
}

var newValidationClient = func(source gemini.AccountSource, proxyURL string) (validationClient, error) {
	return gemini.NewClient(source, proxyURL, false)
}

// validatePendingItem 以首页、模型目录与用量请求验证单个账号并返回其模型 ID 列表
func validatePendingItem(ctx context.Context, item *pendingImport) ([]string, error) {
	sourceID := cmp.Or(item.state.Metadata.ID, "cookie")
	source := gemini.AccountSource{
		ID: sourceID, Cookies: auth.GeminiCookies(item.state.Cookies),
		Language: item.state.Metadata.Language, AuthUser: item.state.Metadata.AuthUser, Chrome: gemini.ChromeVersion(sourceID),
		DisableTelemetry: true,
		Save: func(cookies []gemini.Cookie) error {
			item.state.Cookies = auth.StateCookies(cookies)
			return nil
		},
	}
	client, err := newValidationClient(source, item.requestProxy)
	if err != nil {
		return nil, fmt.Errorf("验证账号 %s: %w", sourceID, err)
	}
	accountContext, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = client.Init(accountContext)
	if err == nil {
		if _, usageErr := client.FetchUsage(accountContext); usageErr != nil && !errors.Is(usageErr, gemini.ErrUsageUnavailable) {
			err = usageErr
		}
	}
	cancel()
	email := client.Email()
	models := client.Models()
	client.CloseIdleConnections()
	if err != nil {
		return nil, fmt.Errorf("验证账号 %s: %w", sourceID, withImportProxyHint(item.requestProxy, err))
	}
	if trimmed := strings.ToLower(strings.TrimSpace(email)); trimmed != "" {
		item.state.Metadata.Email = trimmed
	}
	if item.state.Metadata.ID == "" {
		id := AccountID(email)
		if id == "" {
			return nil, fmt.Errorf("未从首页识别到账号邮箱，请通过 --id 指定账号名称")
		}
		item.state.Metadata.ID = id
		item.path = filepath.Join(item.output, id, storageFileName)
		item.state.Metadata = auth.Inherit(item.path, item.state.Metadata)
	}
	ids := make([]string, 0, len(models))
	for _, model := range models {
		ids = append(ids, model.ID)
	}
	return ids, nil
}

func writeValidatedImports(pending []pendingImport, modelSets [][]string) ([]string, int, error) {
	models := make(map[string]struct{})
	for _, set := range modelSets {
		for _, id := range set {
			models[id] = struct{}{}
		}
	}
	paths := make([]string, len(pending))
	for index, item := range pending {
		file, err := auth.New(item.path, item.state)
		if err != nil {
			return nil, 0, err
		}
		if err := file.Write(); err != nil {
			return nil, 0, err
		}
		paths[index] = file.Path()
	}
	return paths, len(models), nil
}

// validateAndWriteImport 以首页、模型目录与用量请求验证单个账号，通过后写入认证状态
func validateAndWriteImport(ctx context.Context, item pendingImport) ([]string, int, error) {
	ids, err := validatePendingItem(ctx, &item)
	if err != nil {
		return nil, 0, err
	}
	return writeValidatedImports([]pendingImport{item}, [][]string{ids})
}

// AccountID 返回邮箱对应的账号 ID
func AccountID(email string) string {
	return strings.Trim(slugPattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(email)), "-"), "-")
}

// withMissingCookieHint 在官网按未登录拒绝 Cookie 时指出缺少的 gemini.google.com 站点 Cookie 或 __Secure-1PSIDTS
func withMissingCookieHint(cookies []auth.StateCookie, err error) error {
	if !errors.Is(err, gemini.ErrSignedOut) {
		return err
	}
	hasAccounts := hasAccountsSessionCookie(cookies)
	hasOSID := hasAccounts || hasGeminiCookie(cookies, "OSID")
	hasSecureOSID := hasAccounts || hasGeminiCookie(cookies, "__Secure-OSID")
	hasPSIDTS := hasGoogleCookie(cookies, "__Secure-1PSIDTS")
	switch {
	case !hasOSID && !hasSecureOSID && !hasPSIDTS:
		return fmt.Errorf("%w：Cookie 中没有 OSID、__Secure-OSID、__Secure-1PSIDTS，官网按未登录应答，请复制完整的 Cookie", err)
	case !hasOSID && !hasSecureOSID:
		return fmt.Errorf("%w：Cookie 中没有 OSID、__Secure-OSID，官网按未登录应答，请复制完整的 Cookie", err)
	case !hasOSID:
		return fmt.Errorf("%w：Cookie 中没有 OSID，官网按未登录应答，请复制完整的 Cookie", err)
	case !hasSecureOSID:
		return fmt.Errorf("%w：Cookie 中没有 __Secure-OSID，官网按未登录应答，请复制完整的 Cookie", err)
	case !hasPSIDTS:
		return fmt.Errorf("%w：Cookie 中没有 __Secure-1PSIDTS，官网按未登录应答，复制 Cookie 时带上这一项", err)
	default:
		return err
	}
}

// hasAccountsSessionCookie 报告 Cookie 列表中是否包含 accounts.google.com 的登录会话 Cookie（有该会话时打开首页可经 ServiceLogin/SetOSID 自动签发 gemini.google.com 的 OSID）
func hasAccountsSessionCookie(cookies []auth.StateCookie) bool {
	return slices.ContainsFunc(cookies, func(cookie auth.StateCookie) bool {
		if cookie.Name != "LSID" && cookie.Name != "__Host-1PLSID" && cookie.Name != "__Host-3PLSID" {
			return false
		}
		domain := strings.ToLower(strings.TrimSpace(cookie.Domain))
		return domain == "accounts.google.com" || domain == ".accounts.google.com"
	})
}

// hasGeminiCookie 报告 Cookie 列表中是否包含发往 gemini.google.com 的指定 Cookie（排除 console.cloud.google.com 等其他子域的同名 Cookie）
func hasGeminiCookie(cookies []auth.StateCookie, name string) bool {
	return slices.ContainsFunc(cookies, func(cookie auth.StateCookie) bool {
		if cookie.Name != name {
			return false
		}
		domain := strings.ToLower(strings.TrimSpace(cookie.Domain))
		return domain == "gemini.google.com" || domain == ".gemini.google.com" || domain == ".google.com" || domain == "google.com"
	})
}

// hasGoogleCookie 报告 Cookie 列表中是否包含发往 google.com 或 gemini.google.com 的指定 Cookie
func hasGoogleCookie(cookies []auth.StateCookie, name string) bool {
	return hasGeminiCookie(cookies, name)
}

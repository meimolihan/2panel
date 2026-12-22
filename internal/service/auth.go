package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/2panel-dev/2panel/internal/console"
	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/repo"
	"golang.org/x/crypto/bcrypt"
)

var (
	settingRepo repo.SettingRepo

	tokenMutex sync.RWMutex
	// tokens maps the SHA-256 digest of a session token to its expiry.
	// The raw token is never stored: only its digest, so a leaked database
	// row cannot be replayed as a live session.
	tokens = make(map[string]time.Time)
)

const (
	SettingInitialized     = "auth_initialized"
	SettingUserName        = "UserName"
	SettingPassword        = "Password"
	SettingDefaultPassword = "DefaultPassword"

	// SettingTokenPrefix namespaces persisted session tokens inside the
	// settings table. Each row's key is "<prefix><sha256(token)>" and its
	// value is the expiry timestamp (RFC3339).
	SettingTokenPrefix = "AuthToken:"

	defaultUserName = "admin"
	tokenTTL        = 24 * time.Hour
)

// TokenTTLSeconds reports the lifetime of issued tokens, used by the HTTP
// layer to size the auth cookie.
func TokenTTLSeconds() int {
	return int(tokenTTL.Seconds())
}

type AuthService struct{}

var authService AuthService

// InitAuth initializes the admin account with a random default password on
// first launch, mirroring the behavior of 1Panel's install-time password.
//
// It also restores previously persisted sessions and starts the background
// token sweeper on every launch — including existing installations, where the
// account is already initialized.
func InitAuth() {
	// Restore live sessions and start the sweeper regardless of whether this
	// is a first run: a restart must not invalidate logged-in browsers.
	restoreTokens()
	StartTokenSweeper()

	initialized, err := authService.Initialized()
	if err != nil || initialized {
		return
	}
	pwd := generatePassword()
	pwdHash, err := hashPassword(pwd)
	if err != nil {
		log.Printf("init auth password hash failed: %v", err)
		return
	}
	if err := settingRepo.Set(SettingUserName, defaultUserName); err != nil {
		log.Printf("init auth username failed: %v", err)
		return
	}
	if err := settingRepo.Set(SettingPassword, pwdHash); err != nil {
		log.Printf("init auth password failed: %v", err)
		return
	}
	if err := settingRepo.Set(SettingDefaultPassword, pwd); err != nil {
		log.Printf("init auth default password failed: %v", err)
		return
	}
	if err := settingRepo.Set(SettingInitialized, "1"); err != nil {
		log.Printf("init auth flag failed: %v", err)
		return
	}
	log.Printf("admin account initialized, default password: %s (please change it after first login)", pwd)
	fmt.Printf("  %s\n", console.Paint("⚠ 默认密码 "+pwd+"，首次登录后请立即修改。", console.StyleYellow))
}

func (u *AuthService) Initialized() (bool, error) {
	if _, err := settingRepo.Get(SettingInitialized); err != nil {
		return false, nil
	}
	return true, nil
}

func (u *AuthService) Status() dto.AuthStatus {
	initialized, _ := u.Initialized()
	status := dto.AuthStatus{Initialized: initialized}
	if !initialized {
		return status
	}
	if setting, err := settingRepo.Get(SettingUserName); err == nil {
		status.UserName = setting.Value
	}
	if setting, err := settingRepo.Get(SettingDefaultPassword); err == nil && len(setting.Value) != 0 {
		status.HasDefaultPasswd = true
		status.DefaultPassword = setting.Value
	}
	return status
}

func (u *AuthService) Login(req dto.Login, remoteAddr string) (dto.LoginInfo, error) {
	ip := clientIP(remoteAddr)
	name := strings.TrimSpace(req.Name)
	if len(name) == 0 {
		return dto.LoginInfo{}, errors.New("用户名不能为空")
	}
	if len(req.Password) == 0 {
		return dto.LoginInfo{}, errors.New("密码不能为空")
	}
	if loginLocked(ip) {
		return dto.LoginInfo{}, errors.New("尝试次数过多，请 5 分钟后再试")
	}
	userName, err := settingRepo.Get(SettingUserName)
	if err != nil || userName.Value != name {
		registerLoginFailure(ip)
		return dto.LoginInfo{}, errors.New("用户名或密码错误")
	}
	pwdSetting, err := settingRepo.Get(SettingPassword)
	if err != nil || !passwordMatches(pwdSetting.Value, req.Password) {
		registerLoginFailure(ip)
		return dto.LoginInfo{}, errors.New("用户名或密码错误")
	}
	clearLoginFailures(ip)
	token, err := generateToken()
	if err != nil {
		return dto.LoginInfo{}, err
	}
	expire := time.Now().Add(tokenTTL)
	tokenMutex.Lock()
	tokens[tokenDigest(token)] = expire
	tokenMutex.Unlock()
	// Persist so the session survives a service restart. Failure here is not
	// fatal: the in-memory session still works for this process lifetime.
	if err := persistToken(token, expire); err != nil {
		log.Printf("persist session token failed: %v", err)
	}
	return dto.LoginInfo{Token: token, Name: name}, nil
}

// ---------------------------------------------------------------------------
// 会话 token：内存热缓存 + SQLite 持久层
//
// token 本身只存在于客户端（httpOnly cookie），服务端仅保存其 SHA-256
// 摘要与过期时间，因此数据库泄露也无法直接劫持会话。持久化的目的是让
// 服务重启（升级、手动重启、崩溃恢复）后已登录会话继续可用，而不是让
// 所有在线用户被强制登出。
// ---------------------------------------------------------------------------

// tokenDigest returns the storage key for a raw token.
func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// persistToken stores the token digest and its expiry in the settings table.
func persistToken(token string, expire time.Time) error {
	return settingRepo.Set(SettingTokenPrefix+tokenDigest(token), expire.UTC().Format(time.RFC3339))
}

// removePersistedToken drops the persisted row for a token.
func removePersistedToken(token string) {
	_ = settingRepo.Delete(SettingTokenPrefix + tokenDigest(token))
}

// restoreTokens reloads persisted sessions on startup so that a restart does
// not invalidate every logged-in browser. Expired rows are pruned.
func restoreTokens() {
	rows, err := settingRepo.ListByPrefix(SettingTokenPrefix)
	if err != nil {
		log.Printf("restore session tokens failed: %v", err)
		return
	}
	now := time.Now()
	restored, pruned := 0, 0
	tokenMutex.Lock()
	for _, row := range rows {
		digest := strings.TrimPrefix(row.Key, SettingTokenPrefix)
		if digest == "" {
			continue
		}
		expire, perr := time.Parse(time.RFC3339, row.Value)
		if perr != nil {
			pruned++
			continue
		}
		if now.After(expire) {
			pruned++
			continue
		}
		tokens[digest] = expire
		restored++
	}
	tokenMutex.Unlock()
	if pruned > 0 {
		_ = settingRepo.DeletePrefix(SettingTokenPrefix)
		// Re-persist only the live rows so the table holds no stale digests.
		tokenMutex.RLock()
		for digest, expire := range tokens {
			_ = settingRepo.Set(SettingTokenPrefix+digest, expire.UTC().Format(time.RFC3339))
		}
		tokenMutex.RUnlock()
	}
	if restored > 0 {
		log.Printf("restored %d active session(s) from previous run", restored)
	}
}

// VerifyToken reports whether the token is a live session.
func (u *AuthService) VerifyToken(token string) bool {
	if len(token) == 0 {
		return false
	}
	digest := tokenDigest(token)
	tokenMutex.RLock()
	expire, ok := tokens[digest]
	tokenMutex.RUnlock()
	if !ok {
		return false
	}
	if time.Now().After(expire) {
		tokenMutex.Lock()
		delete(tokens, digest)
		tokenMutex.Unlock()
		removePersistedToken(token)
		return false
	}
	return true
}

// Logout invalidates the session on both the cache and the persistent store.
func (u *AuthService) Logout(token string) {
	if len(token) == 0 {
		return
	}
	tokenMutex.Lock()
	delete(tokens, tokenDigest(token))
	tokenMutex.Unlock()
	removePersistedToken(token)
}

func (u *AuthService) ChangePassword(req dto.ChangePassword) error {
	pwdSetting, err := settingRepo.Get(SettingPassword)
	if err != nil || !passwordMatches(pwdSetting.Value, req.OldPassword) {
		return errors.New("旧密码错误")
	}
	if len(req.NewPassword) < 8 {
		return errors.New("新密码长度至少 8 位")
	}
	if len(req.NewPassword) > 64 {
		return errors.New("新密码长度不能超过 64 位")
	}
	newHash, err := hashPassword(req.NewPassword)
	if err != nil {
		return err
	}
	if err := settingRepo.Set(SettingPassword, newHash); err != nil {
		return err
	}
	if err := settingRepo.Set(SettingDefaultPassword, ""); err != nil {
		return err
	}
	return nil
}

// hashPassword produces a bcrypt hash for storage. bcrypt embeds its own salt
// and is intentionally slow against offline brute force.
func hashPassword(pwd string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// passwordMatches reports whether the candidate password matches the stored
// value. Both the current bcrypt format and the legacy unsalted SHA-256 hex
// format (written by older releases) are accepted, so existing accounts keep
// working without a forced password reset.
func passwordMatches(stored, candidate string) bool {
	if stored == "" {
		return false
	}
	if strings.HasPrefix(stored, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(candidate)) == nil
	}
	return stored == legacyHashPassword(candidate)
}

func legacyHashPassword(pwd string) string {
	sum := sha256.Sum256([]byte(pwd))
	return hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------------------
// 登录防爆破：按客户端 IP 计数连续失败，超过阈值后锁定一段时间。
// ---------------------------------------------------------------------------

const (
	maxLoginAttempts = 5
	loginLockWindow  = 5 * time.Minute
)

var loginAttempts = struct {
	mu       sync.Mutex
	failures map[string]int
	lockedAt map[string]time.Time
}{failures: make(map[string]int), lockedAt: make(map[string]time.Time)}

func clientIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

func loginLocked(ip string) bool {
	loginAttempts.mu.Lock()
	defer loginAttempts.mu.Unlock()
	if lockedAt, ok := loginAttempts.lockedAt[ip]; ok {
		if time.Since(lockedAt) < loginLockWindow {
			return true
		}
		delete(loginAttempts.lockedAt, ip)
		delete(loginAttempts.failures, ip)
	}
	return false
}

func registerLoginFailure(ip string) {
	loginAttempts.mu.Lock()
	defer loginAttempts.mu.Unlock()
	loginAttempts.failures[ip]++
	if loginAttempts.failures[ip] >= maxLoginAttempts {
		loginAttempts.lockedAt[ip] = time.Now()
	}
}

func clearLoginFailures(ip string) {
	loginAttempts.mu.Lock()
	defer loginAttempts.mu.Unlock()
	delete(loginAttempts.failures, ip)
	delete(loginAttempts.lockedAt, ip)
}

// ---------------------------------------------------------------------------
// token 定期清理：过期 token 只会在验签时被懒删除，这里兜底防止 map 无限增长，
// 同时清掉持久层里的过期行，避免 settings 表无限膨胀。
// ---------------------------------------------------------------------------

var sweepOnce sync.Once

// StartTokenSweeper launches the background cleanup loop. It is safe to call
// multiple times; only the first call starts the goroutine. It must be called
// on every startup (not only on first-run initialization), otherwise expired
// sessions are never proactively reclaimed on an existing installation.
func StartTokenSweeper() {
	sweepOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(10 * time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				sweepExpiredTokens()
			}
		}()
	})
}

func sweepExpiredTokens() {
	now := time.Now()
	var expired []string
	tokenMutex.Lock()
	for digest, expire := range tokens {
		if now.After(expire) {
			delete(tokens, digest)
			expired = append(expired, digest)
		}
	}
	tokenMutex.Unlock()
	// Drop the matching persisted rows so the table does not grow forever.
	for _, digest := range expired {
		_ = settingRepo.Delete(SettingTokenPrefix + digest)
	}
}

func generateToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token failed: %v", err)
	}
	return hex.EncodeToString(buf), nil
}

var pwdAlphabet = []byte("abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789")

func generatePassword() string {
	buf := make([]byte, 12)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(pwdAlphabet))))
		if err != nil {
			return "12345678"
		}
		buf[i] = pwdAlphabet[n.Int64()]
	}
	return string(buf)
}

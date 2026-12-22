package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/2panel-dev/2panel/internal/database"
	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/repo"
)

func loginRequest(name, password string) dto.Login {
	return dto.Login{Name: name, Password: password}
}

// resetTokenCache clears the in-memory session cache, simulating a service
// restart where the process memory is gone but the database survives.
func resetTokenCache() {
	tokenMutex.Lock()
	tokens = make(map[string]time.Time)
	tokenMutex.Unlock()
}

// TestSessionTokenSurvivesRestart is the regression guard for the bug where
// every logged-in browser received 401 after the service restarted (e.g.
// right after an upgrade). Sessions must be persisted so a restart keeps
// working browsers logged in.
func TestSessionTokenSurvivesRestart(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}
	if err := database.Init(filepath.Join(dataDir, "2panel.db")); err != nil {
		t.Fatalf("init database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// Seed the admin account so Login succeeds.
	settingRepo := &repo.SettingRepo{}
	hash, err := hashPassword("test-password")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if err := settingRepo.Set(SettingUserName, defaultUserName); err != nil {
		t.Fatalf("seed username: %v", err)
	}
	if err := settingRepo.Set(SettingPassword, hash); err != nil {
		t.Fatalf("seed password: %v", err)
	}

	info, err := authService.Login(loginRequest("admin", "test-password"), "127.0.0.1:1234")
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	token := info.Token
	if token == "" {
		t.Fatal("login returned empty token")
	}
	if !authService.VerifyToken(token) {
		t.Fatal("freshly issued token should verify")
	}

	// The raw token must not be persisted in clear text.
	rows, err := settingRepo.ListByPrefix(SettingTokenPrefix)
	if err != nil {
		t.Fatalf("list persisted tokens: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("persisted token rows = %d, want 1", len(rows))
	}
	if strings.Contains(rows[0].Key, token) {
		t.Error("persisted token key must not contain the raw token")
	}
	if strings.Contains(rows[0].Value, token) {
		t.Error("persisted token value must not contain the raw token")
	}

	// Simulate a restart: in-memory cache is lost, database survives.
	resetTokenCache()
	if authService.VerifyToken(token) {
		t.Error("token must not verify before sessions are restored")
	}

	restoreTokens()
	if !authService.VerifyToken(token) {
		t.Error("token must still verify after a restart once sessions are restored")
	}

	// Logout must remove the session from both cache and storage.
	authService.Logout(token)
	if authService.VerifyToken(token) {
		t.Error("logged-out token must not verify")
	}
	resetTokenCache()
	restoreTokens()
	if authService.VerifyToken(token) {
		t.Error("logged-out token must not come back after restore")
	}
}

// TestExpiredSessionIsNotRestored ensures expired sessions are pruned on
// startup instead of being resurrected as live sessions.
func TestExpiredSessionIsNotRestored(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}
	if err := database.Init(filepath.Join(dataDir, "2panel.db")); err != nil {
		t.Fatalf("init database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	settingRepo := &repo.SettingRepo{}
	expired := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	if err := settingRepo.Set(SettingTokenPrefix+"deadbeef", expired); err != nil {
		t.Fatalf("seed expired token: %v", err)
	}

	resetTokenCache()
	restoreTokens()
	if len(tokens) != 0 {
		t.Errorf("restored %d sessions, want 0 (expired rows must be pruned)", len(tokens))
	}
}

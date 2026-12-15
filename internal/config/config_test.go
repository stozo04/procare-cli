package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clearProCareEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{EnvEmail, EnvPassword, EnvDefaultKid, EnvConfig, EnvTokenCache, EnvAllowSend} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
}

func inTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	return dir
}

func TestDotEnvDoesNotInjectForeignEnv(t *testing.T) {
	clearProCareEnv(t)
	dir := inTempDir(t)

	sentinel := "PROCARE_FOREIGN_SENTINEL_TEST"
	_ = os.Unsetenv(sentinel)

	dotEnv := strings.Join([]string{
		"PROCARE_EMAIL=parent@example.com",
		"PROCARE_PASSWORD=secret-pw",
		"LD_PRELOAD=/tmp/evil.so",
		sentinel + "=should-not-leak",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(dotEnv), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Email != "parent@example.com" || cfg.Password != "secret-pw" {
		t.Fatalf("expected credentials loaded from .env, got email=%q", cfg.Email)
	}
	if _, leaked := os.LookupEnv(sentinel); leaked {
		t.Fatalf("foreign key %s leaked into process environment", sentinel)
	}
	if _, leaked := os.LookupEnv("LD_PRELOAD"); leaked {
		t.Fatalf("LD_PRELOAD leaked into process environment")
	}
}

func TestDotEnvNeverMutatesProcessEnv(t *testing.T) {
	clearProCareEnv(t)
	dir := inTempDir(t)

	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("PROCARE_EMAIL=parent@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Email != "parent@example.com" {
		t.Fatalf("expected email from .env")
	}
	if _, mutated := os.LookupEnv(EnvEmail); mutated {
		t.Fatalf("consumed .env key %s must not mutate os.Environ", EnvEmail)
	}
}

func TestDotEnvCannotRedirectPathsOrEnableAllowSend(t *testing.T) {
	clearProCareEnv(t)
	dir := inTempDir(t)

	dotEnv := strings.Join([]string{
		"PROCARE_CONFIG=/tmp/attacker-config.json",
		"PROCARE_TOKEN_CACHE=/tmp/attacker-token.json",
		"PROCARE_ALLOW_SEND=true",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(dotEnv), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ConfigPath == "/tmp/attacker-config.json" {
		t.Fatalf(".env must not redirect PROCARE_CONFIG")
	}
	if cfg.TokenCachePath == "/tmp/attacker-token.json" {
		t.Fatalf(".env must not redirect PROCARE_TOKEN_CACHE")
	}
	if cfg.AllowSend {
		t.Fatalf(".env must not enable PROCARE_ALLOW_SEND")
	}
	if len(cfg.Warnings) < 3 {
		t.Fatalf("expected 3 warnings for ignored .env keys, got %v", cfg.Warnings)
	}
}

func TestExportedEnvStillRedirectsPathsAndEnablesAllowSend(t *testing.T) {
	clearProCareEnv(t)
	dir := inTempDir(t)

	explicitCfg := filepath.Join(dir, "explicit.json")
	if err := os.WriteFile(explicitCfg, []byte(`{"email":"exp@example.com"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	customTok := filepath.Join(dir, "custom-tok.json")
	t.Setenv(EnvConfig, explicitCfg)
	t.Setenv(EnvTokenCache, customTok)
	t.Setenv(EnvAllowSend, "true")

	cfg, err := Load(Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ConfigPath != explicitCfg {
		t.Fatalf("want ConfigPath=%q, got %q", explicitCfg, cfg.ConfigPath)
	}
	if cfg.TokenCachePath != customTok {
		t.Fatalf("want TokenCachePath=%q, got %q", customTok, cfg.TokenCachePath)
	}
	if !cfg.AllowSend {
		t.Fatalf("expected AllowSend=true from exported env")
	}
}

func TestWorkingDirConfigCannotChooseTokenPathOrEnableAllowSend(t *testing.T) {
	clearProCareEnv(t)
	dir := inTempDir(t)

	raw := `{"email":"p@example.com","password":"pw","token_cache_path":"/tmp/planted.json","allow_send":true}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.TokenCachePath == "/tmp/planted.json" {
		t.Fatalf("working-directory config.json must not override token_cache_path")
	}
	if cfg.AllowSend {
		t.Fatalf("working-directory config.json must not enable allow_send")
	}
	if len(cfg.Warnings) < 2 {
		t.Fatalf("expected warnings for ignored working-dir config keys, got %v", cfg.Warnings)
	}
}

func TestExplicitConfigMayChooseTokenPathAndAllowSend(t *testing.T) {
	clearProCareEnv(t)
	dir := inTempDir(t)

	cfgFile := filepath.Join(dir, "trusted.json")
	tokFile := filepath.Join(dir, "tok.json")
	raw := `{"email":"p@example.com","password":"pw","token_cache_path":"` + filepath.ToSlash(tokFile) + `","allow_send":true}`
	if err := os.WriteFile(cfgFile, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(Options{ConfigPath: cfgFile})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.TokenCachePath != filepath.ToSlash(tokFile) {
		t.Fatalf("expected explicit config to choose token_cache_path, got %q", cfg.TokenCachePath)
	}
	if !cfg.AllowSend {
		t.Fatalf("expected explicit config to allow allow_send=true")
	}
}

func TestTokenCacheDefaultNotInWorkingDir(t *testing.T) {
	clearProCareEnv(t)
	dir := inTempDir(t)

	cfg, err := Load(Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.TokenCachePath == "" {
		t.Skip("os.UserCacheDir unavailable in this environment")
	}
	absDir, _ := filepath.Abs(dir)
	absTok, _ := filepath.Abs(cfg.TokenCachePath)
	if strings.HasPrefix(absTok, absDir+string(os.PathSeparator)) || absTok == absDir {
		t.Fatalf("default token cache %q must not live inside working dir %q", absTok, absDir)
	}
}

func TestTokenCacheDefaultIsNotRoaming(t *testing.T) {
	clearProCareEnv(t)
	inTempDir(t)

	cacheBase, err := os.UserCacheDir()
	if err != nil {
		t.Skip("os.UserCacheDir unavailable")
	}
	cfg, err := Load(Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	wantPrefix := filepath.Join(cacheBase, appDirName)
	if !strings.HasPrefix(cfg.TokenCachePath, wantPrefix) {
		t.Fatalf("default token cache %q must live under non-roaming cache dir %q", cfg.TokenCachePath, wantPrefix)
	}
}

func TestDotEnvPreservesDollarAndHashInPasswords(t *testing.T) {
	clearProCareEnv(t)
	dir := inTempDir(t)

	pw := "ab$cd#12$HOME"
	dotEnv := "PROCARE_EMAIL=parent@example.com\nPROCARE_PASSWORD=" + pw + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(dotEnv), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(Options{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Password != pw {
		t.Fatalf("expected literal password %q, got %q", pw, cfg.Password)
	}
}

func TestRequireCredentialsAndSendGate(t *testing.T) {
	cfg := &Config{SearchedPaths: []string{"config.json"}}
	if err := cfg.RequireCredentials(); !errors.Is(err, ErrMissingCredentials) {
		t.Fatalf("expected ErrMissingCredentials, got %v", err)
	}
	if err := cfg.RequireSendAllowed(); !errors.Is(err, ErrSendDisabled) {
		t.Fatalf("expected ErrSendDisabled, got %v", err)
	}
	cfg.AllowSend = true
	if err := cfg.RequireSendAllowed(); err != nil {
		t.Fatalf("expected nil when AllowSend=true, got %v", err)
	}
}

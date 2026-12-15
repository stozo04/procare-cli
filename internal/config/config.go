// Package config resolves runtime configuration and credential discovery.
package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Environment variable names — frozen external contract.
const (
	EnvEmail      = "PROCARE_EMAIL"
	EnvPassword   = "PROCARE_PASSWORD"
	EnvDefaultKid = "PROCARE_DEFAULT_KID"
	EnvConfig     = "PROCARE_CONFIG"
	EnvTokenCache = "PROCARE_TOKEN_CACHE"
	EnvAllowSend  = "PROCARE_ALLOW_SEND"
)

const (
	defaultConfigName = "config.json"
	appDirName        = "procare-cli"
	userTokenName     = "token.json"
	legacyTokenName   = ".token.json"
)

// ErrMissingCredentials reports that email or password could not be resolved.
var ErrMissingCredentials = errors.New("missing credentials")

// ErrSendDisabled reports that messages send is gated off by default.
var ErrSendDisabled = errors.New("messaging send is disabled")

// Config is the fully resolved configuration handed to commands.
type Config struct {
	Email      string
	Password   string
	DefaultKid string
	AllowSend  bool

	ConfigPath           string
	ConfigExists         bool
	SearchedPaths        []string
	TokenCachePath       string
	TokenCacheIsDefault  bool
	ConfigMayChoosePaths bool
	ConfigMayEnableSend  bool
	Warnings             []string
}

type configSource int

const (
	sourceWorkingDir configSource = iota
	sourceExplicit
	sourceUserDir
)

func (s configSource) isTrusted() bool { return s != sourceWorkingDir }

type fileConfig struct {
	Email          *string `json:"email"`
	Password       *string `json:"password"`
	DefaultKid     *string `json:"default_kid"`
	TokenCachePath *string `json:"token_cache_path"`
	AllowSend      *bool   `json:"allow_send"`
}

// Options carries values already known from command-line flags.
type Options struct {
	ConfigPath string
}

// Load resolves configuration with precedence:
// flags > exported env > .env (allowlisted map only) > config.json > defaults.
func Load(opts Options) (*Config, error) {
	dotenv := readDotEnv(".env")

	cfg := &Config{}

	path, source, searched := discoverConfigPath(opts.ConfigPath)
	cfg.ConfigPath = path
	cfg.SearchedPaths = searched
	cfg.ConfigMayChoosePaths = source.isTrusted()
	cfg.ConfigMayEnableSend = source.isTrusted()
	cfg.Warnings = ignoredDotenvTrustedKeys(dotenv)

	fc, exists, err := readFileConfig(path)
	if err != nil {
		return nil, err
	}
	cfg.ConfigExists = exists
	applyFile(cfg, fc, source)
	applyEnv(cfg, dotenv)
	resolveTokenCachePath(cfg, fc, source)

	return cfg, nil
}

func resolveTokenCachePath(cfg *Config, fc fileConfig, source configSource) {
	if v, ok := exportedOnly(EnvTokenCache); ok && v != "" {
		cfg.TokenCachePath = v
		return
	}
	if fc.TokenCachePath != nil && *fc.TokenCachePath != "" {
		if source.isTrusted() {
			cfg.TokenCachePath = *fc.TokenCachePath
			return
		}
		cfg.Warnings = append(cfg.Warnings, fmt.Sprintf(
			"token_cache_path in %s is ignored: a working-directory config.json can't choose where the session token is written; "+
				"pass --config, export %s or %s, or move the file to <user-config-dir>/%s/%s",
			cfg.ConfigPath, EnvConfig, EnvTokenCache, appDirName, defaultConfigName))
	}
	cfg.TokenCachePath = defaultTokenCachePath()
	cfg.TokenCacheIsDefault = true
}

func ignoredDotenvTrustedKeys(dotenv map[string]string) []string {
	var warnings []string
	for _, key := range []string{EnvConfig, EnvTokenCache, EnvAllowSend} {
		if _, inDotenv := dotenv[key]; !inDotenv {
			continue
		}
		if _, exported := exportedOnly(key); exported {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("%s in .env is ignored: sensitive path and send-gate settings must be exported", key))
	}
	return warnings
}

func defaultTokenCachePath() string {
	if dir, err := os.UserCacheDir(); err == nil {
		return filepath.Join(dir, appDirName, userTokenName)
	}
	return ""
}

// DefaultUserConfigPath returns the per-user OS config file path, or "" if unavailable.
func DefaultUserConfigPath() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, appDirName, defaultConfigName)
	}
	return ""
}

// LegacyTokenCachePath is a working-directory token filename that is never read.
func LegacyTokenCachePath() string { return legacyTokenName }

func discoverConfigPath(flagPath string) (string, configSource, []string) {
	var searched []string
	if flagPath != "" {
		searched = append(searched, flagPath)
		return flagPath, sourceExplicit, searched
	}
	if v, ok := exportedOnly(EnvConfig); ok && v != "" {
		searched = append(searched, v)
		return v, sourceExplicit, searched
	}
	searched = append(searched, defaultConfigName)
	if _, err := os.Stat(defaultConfigName); err == nil {
		return defaultConfigName, sourceWorkingDir, searched
	}
	if dir, err := os.UserConfigDir(); err == nil {
		alt := filepath.Join(dir, appDirName, defaultConfigName)
		searched = append(searched, alt)
		if _, err := os.Stat(alt); err == nil {
			return alt, sourceUserDir, searched
		}
	}
	return defaultConfigName, sourceWorkingDir, searched
}

func readFileConfig(path string) (fileConfig, bool, error) {
	var fc fileConfig
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fc, false, nil
		}
		return fc, false, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := json.Unmarshal(data, &fc); err != nil {
		return fc, true, fmt.Errorf("parse config %s: %w", path, err)
	}
	return fc, true, nil
}

func applyFile(cfg *Config, fc fileConfig, source configSource) {
	if fc.Email != nil {
		cfg.Email = *fc.Email
	}
	if fc.Password != nil {
		cfg.Password = *fc.Password
	}
	if fc.DefaultKid != nil {
		cfg.DefaultKid = *fc.DefaultKid
	}
	if fc.AllowSend != nil && *fc.AllowSend {
		if source.isTrusted() {
			cfg.AllowSend = true
		} else {
			cfg.Warnings = append(cfg.Warnings, fmt.Sprintf(
				"allow_send in %s is ignored: a working-directory config.json can't enable outbound messaging; "+
					"export %s=true, pass --config, or move the file to <user-config-dir>/%s/%s",
				cfg.ConfigPath, EnvAllowSend, appDirName, defaultConfigName))
		}
	}
}

func applyEnv(cfg *Config, dotenv map[string]string) {
	if v, ok := envLayer(dotenv, EnvEmail); ok {
		cfg.Email = v
	}
	if v, ok := envLayer(dotenv, EnvPassword); ok {
		cfg.Password = v
	}
	if v, ok := envLayer(dotenv, EnvDefaultKid); ok {
		cfg.DefaultKid = v
	}
	if v, ok := exportedOnly(EnvAllowSend); ok && strings.TrimSpace(v) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			cfg.Warnings = append(cfg.Warnings, fmt.Sprintf(
				"invalid %s=%q (must be true or false); keeping allow_send=%v",
				EnvAllowSend, v, cfg.AllowSend))
		} else {
			cfg.AllowSend = b
		}
	}
}

func envLayer(dotenv map[string]string, key string) (string, bool) {
	if v, ok := os.LookupEnv(key); ok {
		return v, true
	}
	if v, ok := dotenv[key]; ok {
		return v, true
	}
	return "", false
}

func exportedOnly(key string) (string, bool) {
	return os.LookupEnv(key)
}

// readDotEnv parses a local .env file into a map literally without variable
// expansion ($foo stays literal for passwords) and without mutating os.Environ.
func readDotEnv(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		val := strings.TrimSpace(v)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		out[key] = val
	}
	return out
}

// RequireCredentials returns ErrMissingCredentials naming every source checked.
func (c *Config) RequireCredentials() error {
	if c.Email != "" && c.Password != "" {
		return nil
	}
	return fmt.Errorf(
		"%w: set %s and %s (exported env vars, or a .env in the working directory), "+
			"or add \"email\"/\"password\" to config.json. Searched: %s",
		ErrMissingCredentials, EnvEmail, EnvPassword, strings.Join(c.SearchedPaths, ", "),
	)
}

// RequireSendAllowed returns ErrSendDisabled when outbound messaging is gated off.
func (c *Config) RequireSendAllowed() error {
	if c.AllowSend {
		return nil
	}
	return fmt.Errorf(
		"%w: outbound messaging is blocked by default for safety. "+
			"Preview safely with --dry-run first, then enable sending via exported %s=true "+
			"or \"allow_send\": true in <user-config-dir>/%s/%s (or an explicit --config file)",
		ErrSendDisabled, EnvAllowSend, appDirName, defaultConfigName,
	)
}

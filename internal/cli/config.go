package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/auth"
	"github.com/stozo04/procare-cli/internal/config"
	"github.com/stozo04/procare-cli/internal/procare"
)

func newConfigCmd(rt *runtimeEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect or update procare-cli configuration",
	}
	cmd.AddCommand(
		newConfigShowCmd(rt),
		newConfigPathCmd(rt),
		newConfigSetCmd(rt),
	)
	return cmd
}

func newConfigShowCmd(rt *runtimeEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show resolved configuration (password is never printed)",
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := rt.loadConfig(); err != nil {
				return err
			}
			if rt.dryRun {
				return rt.emitDryRun(procare.DryRunPlan{
					Command:  "config show",
					Requests: []procare.PlannedRequest{},
					Notes:    []string{fmt.Sprintf("reads config from %s", rt.cfg.ConfigPath)},
				})
			}

			tok, tokenLoaded, _ := auth.Load(rt.cfg.TokenCachePath)
			view := map[string]interface{}{
				"email":           rt.cfg.Email,
				"password_set":    rt.cfg.Password != "",
				"default_kid":     rt.cfg.DefaultKid,
				"allow_send":      rt.cfg.AllowSend,
				"config_path":     rt.cfg.ConfigPath,
				"config_exists":   rt.cfg.ConfigExists,
				"token_cache":     rt.cfg.TokenCachePath,
				"token_cached":    tokenLoaded,
				"cached_base_url": tok.BaseURL,
				"searched_paths":  rt.cfg.SearchedPaths,
			}
			if rt.jsonOut {
				return rt.writeJSON(view)
			}
			pw := "(unset)"
			if rt.cfg.Password != "" {
				pw = "****"
			}
			_, _ = fmt.Fprintf(rt.stdout, "email:           %s\n", rt.cfg.Email)
			_, _ = fmt.Fprintf(rt.stdout, "password:        %s\n", pw)
			_, _ = fmt.Fprintf(rt.stdout, "default_kid:     %s\n", rt.cfg.DefaultKid)
			_, _ = fmt.Fprintf(rt.stdout, "allow_send:      %v\n", rt.cfg.AllowSend)
			_, _ = fmt.Fprintf(rt.stdout, "config_path:     %s (exists=%v)\n", rt.cfg.ConfigPath, rt.cfg.ConfigExists)
			_, _ = fmt.Fprintf(rt.stdout, "token_cache:     %s (cached=%v)\n", rt.cfg.TokenCachePath, tokenLoaded)
			if tok.BaseURL != "" {
				_, _ = fmt.Fprintf(rt.stdout, "cached_base_url: %s\n", tok.BaseURL)
			}
			return nil
		},
	}
}

func newConfigPathCmd(rt *runtimeEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Print resolved config.json and token cache file paths",
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := rt.loadConfig(); err != nil {
				return err
			}
			if rt.dryRun {
				return rt.emitDryRun(procare.DryRunPlan{
					Command:  "config path",
					Requests: []procare.PlannedRequest{},
				})
			}
			if rt.jsonOut {
				return rt.writeJSON(map[string]interface{}{
					"config_path":         rt.cfg.ConfigPath,
					"config_exists":       rt.cfg.ConfigExists,
					"user_config_default": config.DefaultUserConfigPath(),
					"token_cache":         rt.cfg.TokenCachePath,
				})
			}
			_, _ = fmt.Fprintf(rt.stdout, "config:      %s\n", rt.cfg.ConfigPath)
			_, _ = fmt.Fprintf(rt.stdout, "token_cache: %s\n", rt.cfg.TokenCachePath)
			return nil
		},
	}
}

func newConfigSetCmd(rt *runtimeEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a key in config.json (written mode 0600)",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			if err := rt.loadConfig(); err != nil {
				return err
			}
			key, val := args[0], args[1]
			var parsed interface{} = val
			switch key {
			case "email", "password", "default_kid":
			case "token_cache_path":
				if !rt.cfg.ConfigMayChoosePaths {
					return &ConfigError{Err: errors.New("refusing to write token_cache_path to working-directory config.json (pass --config or move config to your user config dir)")}
				}
			case "allow_send":
				if !rt.cfg.ConfigMayEnableSend {
					return &ConfigError{Err: errors.New("refusing to write allow_send to working-directory config.json (pass --config or use your user config dir)")}
				}
				b, err := strconv.ParseBool(val)
				if err != nil {
					return usageErrorf("allow_send must be true or false (got %q)", val)
				}
				parsed = b
			default:
				return usageErrorf("unknown config key %q (allowed: email, password, default_kid, token_cache_path, allow_send)", key)
			}

			if rt.dryRun {
				shownVal := parsed
				if key == "password" {
					shownVal = "****"
				}
				return rt.emitDryRun(procare.DryRunPlan{
					Command:  "config set",
					Requests: []procare.PlannedRequest{},
					Notes:    []string{fmt.Sprintf("would set %s=%v in %s (mode 0600)", key, shownVal, rt.cfg.ConfigPath)},
				})
			}

			if err := setConfigKey(rt.cfg.ConfigPath, key, parsed); err != nil {
				return &ConfigError{Err: err}
			}
			if rt.jsonOut {
				return rt.writeJSON(map[string]interface{}{
					"updated":     true,
					"key":         key,
					"config_path": rt.cfg.ConfigPath,
				})
			}
			_, _ = fmt.Fprintf(rt.stdout, "Updated %s in %s\n", key, rt.cfg.ConfigPath)
			return nil
		},
	}
}

func setConfigKey(path, key string, val interface{}) error {
	m := map[string]interface{}{}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
	}
	m[key] = val

	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create config dir %s: %w", dir, err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	_ = f.Chmod(0o600)

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(m)
}

// Package auth reads and writes the on-disk session token cache.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const ownerTag = "procare-cli"

// Token is the cached ProCare Connect parent session and tenant routing info.
type Token struct {
	Owner    string    `json:"owner"`
	Token    string    `json:"token"`
	UserID   string    `json:"user_id"`
	Role     string    `json:"role"`
	BaseURL  string    `json:"base_url"`
	WebURL   string    `json:"web_url,omitempty"`
	Tenancy  string    `json:"tenancy,omitempty"`
	SiteID   string    `json:"site_id,omitempty"`
	CachedAt time.Time `json:"cached_at,omitempty"`
}

// Empty reports whether the token holds no usable session.
func (t Token) Empty() bool { return t.Token == "" || t.BaseURL == "" }

// Load reads the token cache; a missing or corrupt file yields an empty Token.
func Load(path string) (Token, bool, error) {
	if path == "" {
		return Token{}, false, nil
	}
	var tok Token
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return tok, false, nil
		}
		return tok, false, fmt.Errorf("read token cache %s: %w", path, err)
	}
	if err := json.Unmarshal(data, &tok); err != nil {
		return Token{}, false, nil
	}
	if tok.Owner != "" && tok.Owner != ownerTag {
		return Token{}, false, fmt.Errorf("refusing to read token cache %s owned by %q", path, tok.Owner)
	}
	return tok, !tok.Empty(), nil
}

// Save writes the token cache with owner-only permissions (0600 inside a 0700 dir).
func Save(path string, tok Token) error {
	if path == "" {
		return nil
	}
	if err := verifyOwnedOrAbsent(path); err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create token cache dir %s: %w", dir, err)
		}
	}

	tok.Owner = ownerTag
	if tok.CachedAt.IsZero() {
		tok.CachedAt = time.Now().UTC()
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open token cache %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	_ = f.Chmod(0o600)

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(tok); err != nil {
		return fmt.Errorf("write token cache %s: %w", path, err)
	}
	return nil
}

// Clear removes a token cache file written by procare-cli.
func Clear(path string) error {
	if path == "" {
		return nil
	}
	if err := verifyOwnedOrAbsent(path); err != nil {
		return err
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func verifyOwnedOrAbsent(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect token cache %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
		return fmt.Errorf("refusing to modify non-regular token cache path %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read existing token cache %s: %w", path, err)
	}
	if len(data) == 0 {
		return nil
	}
	var probe struct {
		Owner string `json:"owner"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return fmt.Errorf("refusing to overwrite unrecognized file at token cache path %s", path)
	}
	if probe.Owner != ownerTag {
		return fmt.Errorf("refusing to overwrite token cache %s owned by %q", path, probe.Owner)
	}
	return nil
}

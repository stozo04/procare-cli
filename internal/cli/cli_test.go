package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stozo04/procare-cli/internal/api"
	"github.com/stozo04/procare-cli/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newMockHTTP(h http.HandlerFunc) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h(rec, r)
			return rec.Result(), nil
		}),
	}
}

func isolateCLIEnv(t *testing.T) string {
	t.Helper()
	for _, k := range []string{
		config.EnvEmail, config.EnvPassword, config.EnvDefaultKid,
		config.EnvConfig, config.EnvTokenCache, config.EnvAllowSend,
	} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	dir := t.TempDir()
	orig, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	t.Setenv(config.EnvTokenCache, filepath.Join(dir, "cache", "token.json"))
	return dir
}

func TestUniversalDryRunMakesZeroNetworkCalls(t *testing.T) {
	dir := isolateCLIEnv(t)
	t.Setenv(config.EnvEmail, "parent@example.com")
	t.Setenv(config.EnvPassword, "super-secret-password")

	var hits atomic.Int32
	hc := newMockHTTP(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})

	cases := [][]string{
		{"login", "--dry-run", "--json"},
		{"logout", "--dry-run", "--json"},
		{"kids", "--dry-run", "--json"},
		{"today", "--dry-run", "--json"},
		{"activities", "--days", "3", "--dry-run", "--json"},
		{"signins", "--days", "7", "--dry-run", "--json"},
		{"media", "list", "--days", "3", "--dry-run", "--json"},
		{"media", "download", "--out", filepath.Join(dir, "dl"), "--dry-run", "--json"},
		{"messages", "list", "--dry-run", "--json"},
		{"messages", "thread", "--dry-run", "--json"},
		{"messages", "send", "--body", "Hello teacher", "--dry-run", "--json"},
		{"config", "show", "--dry-run", "--json"},
		{"config", "path", "--dry-run", "--json"},
		{"version", "--dry-run", "--json"},
	}

	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		cmd := NewRootCmd(
			WithStreams(&stdout, &stderr),
			WithClock(func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }),
			WithClientOptions(api.WithTestEndpoints("https://online-auth.procareconnect.com", api.DefaultAPIBaseURL, hc)),
		)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Errorf("command %v failed: %v", args, err)
			continue
		}
		if strings.Contains(stdout.String(), "super-secret-password") || strings.Contains(stderr.String(), "super-secret-password") {
			t.Errorf("command %v leaked password in dry-run output", args)
		}
		var parsed map[string]interface{}
		if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
			t.Errorf("command %v produced invalid JSON: %v\nstdout=%s", args, err, stdout.String())
			continue
		}
		if parsed["dry_run"] != true {
			t.Errorf("command %v missing dry_run=true: %v", args, parsed)
		}
	}

	if hits.Load() != 0 {
		t.Fatalf("universal --dry-run made %d unexpected network call(s)", hits.Load())
	}
}

func TestMessagesSendBlockedWithoutAllowSendGate(t *testing.T) {
	isolateCLIEnv(t)
	t.Setenv(config.EnvEmail, "parent@example.com")
	t.Setenv(config.EnvPassword, "pw")

	var hits atomic.Int32
	hc := newMockHTTP(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	})

	var stdout, stderr bytes.Buffer
	cmd := NewRootCmd(
		WithStreams(&stdout, &stderr),
		WithClientOptions(api.WithTestEndpoints("https://online-auth.procareconnect.com", api.DefaultAPIBaseURL, hc)),
	)
	cmd.SetArgs([]string{"messages", "send", "--body", "Hi", "--json"})
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected messages send to be blocked when allow_send is false")
	}
	if ExitCode(err) != ExitConfig {
		t.Fatalf("expected exit code %d, got %d (%v)", ExitConfig, ExitCode(err), err)
	}
	if hits.Load() != 0 {
		t.Fatalf("blocked messages send must make zero network calls, got %d", hits.Load())
	}
}

func TestMessagesSendWorksWithExportedAllowSendAndMultiChildSafety(t *testing.T) {
	isolateCLIEnv(t)
	t.Setenv(config.EnvEmail, "parent@example.com")
	t.Setenv(config.EnvPassword, "pw")
	t.Setenv(config.EnvAllowSend, "true")

	const mockBase = "https://api-school.test.procareconnect.com"
	var sentCount atomic.Int32
	hc := newMockHTTP(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sessions":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"auth_token": "tok-ok",
				"access_to":  "regular_requests",
				"role":       "carer",
				"sites":      []map[string]interface{}{{"base_url": mockBase, "is_default": true}},
			})
		case "/api/web/parent/kids":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"kids": []map[string]interface{}{
					{"id": "kid-1", "name": "Alex One", "first_name": "Alex"},
					{"id": "kid-2", "name": "Leo Two", "first_name": "Leo"},
				},
			})
		case "/api/web/parent/conversations":
			sentCount.Add(1)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"msg-99"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	var stdout, stderr bytes.Buffer
	cmd := NewRootCmd(
		WithStreams(&stdout, &stderr),
		WithClientOptions(api.WithTestEndpoints("https://online-auth.procareconnect.com", mockBase, hc)),
	)
	cmd.SetArgs([]string{"messages", "send", "--body", "Running 5 mins late"})
	err := cmd.Execute()
	if ExitCode(err) != ExitUsage {
		t.Fatalf("expected exit %d on ambiguous multi-child send, got %d (%v)", ExitUsage, ExitCode(err), err)
	}
	if sentCount.Load() != 0 {
		t.Fatalf("must not send when kid is ambiguous")
	}

	stdout.Reset()
	stderr.Reset()
	cmd2 := NewRootCmd(
		WithStreams(&stdout, &stderr),
		WithClientOptions(api.WithTestEndpoints("https://online-auth.procareconnect.com", mockBase, hc)),
	)
	cmd2.SetArgs([]string{"messages", "send", "--kid", "Alex", "--body", "Running 5 mins late", "--json"})
	if err := cmd2.Execute(); err != nil {
		t.Fatalf("messages send with --kid failed: %v", err)
	}
	if sentCount.Load() != 1 {
		t.Fatalf("expected 1 POST to /parent/conversations, got %d", sentCount.Load())
	}
}

func TestConfigShowNeverLeaksPasswordAndSetRefusesUnsafeWorkingDirKeys(t *testing.T) {
	isolateCLIEnv(t)
	t.Setenv(config.EnvEmail, "parent@example.com")
	t.Setenv(config.EnvPassword, "never-print-this-secret")

	var stdout, stderr bytes.Buffer
	cmd := NewRootCmd(WithStreams(&stdout, &stderr))
	cmd.SetArgs([]string{"config", "show", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("config show: %v", err)
	}
	if strings.Contains(stdout.String(), "never-print-this-secret") {
		t.Fatalf("config show leaked password!")
	}

	for _, bad := range [][]string{
		{"config", "set", "allow_send", "true"},
		{"config", "set", "token_cache_path", "/tmp/evil.json"},
	} {
		stdout.Reset()
		stderr.Reset()
		c := NewRootCmd(WithStreams(&stdout, &stderr))
		c.SetArgs(bad)
		err := c.Execute()
		if ExitCode(err) != ExitConfig {
			t.Fatalf("expected exit %d for %v in CWD, got %d (%v)", ExitConfig, bad, ExitCode(err), err)
		}
	}
}

func TestPlantedLegacyTokenIsNeverUsed(t *testing.T) {
	dir := isolateCLIEnv(t)
	t.Setenv(config.EnvEmail, "parent@example.com")
	t.Setenv(config.EnvPassword, "pw")

	if err := os.WriteFile(filepath.Join(dir, ".token.json"), []byte(`{"token":"attacker-token","base_url":"https://evil.example.com"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	cmd := NewRootCmd(WithStreams(&stdout, &stderr))
	cmd.SetArgs([]string{"config", "show", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("config show: %v", err)
	}
	if !strings.Contains(stderr.String(), "ignoring legacy .token.json") {
		t.Fatalf("expected stderr warning about planted .token.json, got: %s", stderr.String())
	}
	if strings.Contains(stdout.String(), "attacker-token") {
		t.Fatalf("planted legacy token must never be read")
	}
}

func TestMessagesSend502AttemptsOnceAndExitsWithAPIErrorCode(t *testing.T) {
	isolateCLIEnv(t)
	t.Setenv(config.EnvEmail, "parent@example.com")
	t.Setenv(config.EnvPassword, "pw")
	t.Setenv(config.EnvAllowSend, "true")

	const mockBase = "https://api-school.test.procareconnect.com"
	var postCount atomic.Int32
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		switch r.URL.Path {
		case "/sessions":
			rec.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(rec).Encode(map[string]interface{}{
				"auth_token": "tok-ok",
				"access_to":  "regular_requests",
				"role":       "carer",
				"sites":      []map[string]interface{}{{"base_url": mockBase, "is_default": true}},
			})
		case "/api/web/parent/kids":
			_ = json.NewEncoder(rec).Encode(map[string]interface{}{
				"kids": []map[string]interface{}{
					{"id": "kid-1", "name": "Alex One", "first_name": "Alex"},
				},
			})
		case "/api/web/parent/conversations":
			postCount.Add(1)
			rec.WriteHeader(http.StatusBadGateway)
			_, _ = rec.Write([]byte(`{"error":"upstream 502"}`))
		default:
			rec.WriteHeader(http.StatusNotFound)
		}
		return rec.Result(), nil
	})

	var stdout, stderr bytes.Buffer
	cmd := NewRootCmd(
		WithStreams(&stdout, &stderr),
		WithClientOptions(api.WithTestTransport("https://online-auth.procareconnect.com", mockBase, rt)),
	)
	cmd.SetArgs([]string{"messages", "send", "--kid", "Alex", "--body", "Running 5 mins late", "--json"})
	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected error on 502")
	}
	if ExitCode(err) != ExitAuth {
		t.Fatalf("expected exit code %d on API 502, got %d (%v)", ExitAuth, ExitCode(err), err)
	}
	if got := postCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 POST on 502, got %d", got)
	}
}

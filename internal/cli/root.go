// Package cli wires Cobra subcommands, flags, exit codes, and output formatting.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/api"
	"github.com/stozo04/procare-cli/internal/config"
	"github.com/stozo04/procare-cli/internal/media"
	"github.com/stozo04/procare-cli/internal/procare"
	"github.com/stozo04/procare-cli/internal/version"
)

// Exit codes — frozen machine contract.
const (
	ExitOK     = 0
	ExitAuth   = 2
	ExitUsage  = 64
	ExitConfig = 78
)

// UsageError indicates invalid CLI arguments, flags, or ambiguous target selection (exit 64).
type UsageError struct {
	Msg string
}

func (e *UsageError) Error() string { return e.Msg }

func usageErrorf(format string, args ...interface{}) error {
	return &UsageError{Msg: fmt.Sprintf(format, args...)}
}

// ConfigError indicates a configuration or safety-gate error (exit 78).
type ConfigError struct {
	Err error
}

func (e *ConfigError) Error() string { return e.Err.Error() }
func (e *ConfigError) Unwrap() error { return e.Err }

// ExitCode maps any returned command error to the documented exit code.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	var ue *UsageError
	if errors.As(err, &ue) {
		return ExitUsage
	}
	var ce *ConfigError
	if errors.As(err, &ce) {
		return ExitConfig
	}
	if errors.Is(err, config.ErrMissingCredentials) || errors.Is(err, config.ErrSendDisabled) {
		return ExitConfig
	}
	if errors.Is(err, api.ErrAuth) {
		return ExitAuth
	}
	var apiErr *api.StatusError
	if errors.As(err, &apiErr) {
		return ExitAuth
	}
	return 1
}

type runtimeEnv struct {
	configPath string
	jsonOut    bool
	dryRun     bool

	cfg        *config.Config
	client     *api.Client
	downloader *media.Downloader

	stdout io.Writer
	stderr io.Writer
	now    func() time.Time

	clientOpts     []api.ClientOption
	downloaderOpts []media.DownloaderOption
}

// Option customizes the root Cobra command (used in tests).
type Option func(*runtimeEnv)

// WithStreams overrides stdout and stderr writers.
func WithStreams(stdout, stderr io.Writer) Option {
	return func(r *runtimeEnv) {
		r.stdout = stdout
		r.stderr = stderr
	}
}

// WithClock overrides the current clock for deterministic date tests.
func WithClock(fn func() time.Time) Option {
	return func(r *runtimeEnv) {
		r.now = fn
	}
}

// WithClientOptions injects api.ClientOption values (e.g. httptest endpoints).
func WithClientOptions(opts ...api.ClientOption) Option {
	return func(r *runtimeEnv) {
		r.clientOpts = append(r.clientOpts, opts...)
	}
}

// WithDownloaderOptions injects media.DownloaderOption values.
func WithDownloaderOptions(opts ...media.DownloaderOption) Option {
	return func(r *runtimeEnv) {
		r.downloaderOpts = append(r.downloaderOpts, opts...)
	}
}

// NewRootCmd constructs the root `procare-cli` command tree.
func NewRootCmd(opts ...Option) *cobra.Command {
	rt := &runtimeEnv{
		stdout: os.Stdout,
		stderr: os.Stderr,
		now:    time.Now,
	}
	for _, opt := range opts {
		opt(rt)
	}

	root := &cobra.Command{
		Use:           "procare-cli",
		Short:         "Agent-friendly CLI for ProCare Connect parent accounts",
		Long:          "Read daily preschool activities, schedules, photos, videos, sign-ins, and messages from ProCare Connect, download media locally, and send gated messages.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.Version,
	}

	root.SetOut(rt.stdout)
	root.SetErr(rt.stderr)

	root.PersistentFlags().StringVar(&rt.configPath, "config", "", "Path to config.json")
	root.PersistentFlags().BoolVar(&rt.jsonOut, "json", false, "Emit machine-readable JSON on stdout")
	root.PersistentFlags().BoolVar(&rt.dryRun, "dry-run", false, "Preview planned requests and paths with zero network or disk side effects")

	root.AddCommand(
		newLoginCmd(rt),
		newLogoutCmd(rt),
		newKidsCmd(rt),
		newTodayCmd(rt),
		newActivitiesCmd(rt),
		newSigninsCmd(rt),
		newMediaCmd(rt),
		newMessagesCmd(rt),
		newConfigCmd(rt),
		newVersionCmd(rt),
	)

	return root
}

func (rt *runtimeEnv) loadConfig() error {
	if rt.cfg != nil {
		return nil
	}
	cfg, err := config.Load(config.Options{ConfigPath: rt.configPath})
	if err != nil {
		return &ConfigError{Err: err}
	}
	rt.cfg = cfg
	for _, w := range cfg.Warnings {
		rt.warnf("warning: %s", w)
	}
	if _, err := os.Stat(config.LegacyTokenCachePath()); err == nil {
		rt.warnf("warning: ignoring legacy %s in working directory (delete it; tokens are cached in your OS user-cache dir)", config.LegacyTokenCachePath())
	}
	return nil
}

func (rt *runtimeEnv) ensureClient() (*api.Client, error) {
	if err := rt.loadConfig(); err != nil {
		return nil, err
	}
	if rt.client == nil {
		opts := append([]api.ClientOption{
			api.WithWarnFunc(rt.warnf),
		}, rt.clientOpts...)
		rt.client = api.NewClient(rt.cfg, opts...)
	}
	return rt.client, nil
}

func (rt *runtimeEnv) ensureDownloader() *media.Downloader {
	if rt.downloader == nil {
		rt.downloader = media.NewDownloader(rt.downloaderOpts...)
	}
	return rt.downloader
}

func (rt *runtimeEnv) warnf(format string, args ...interface{}) {
	_, _ = fmt.Fprintf(rt.stderr, format+"\n", args...)
}

func (rt *runtimeEnv) writeJSON(v interface{}) error {
	enc := json.NewEncoder(rt.stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func (rt *runtimeEnv) emitDryRun(plan procare.DryRunPlan) error {
	plan.DryRun = true
	if rt.jsonOut {
		return rt.writeJSON(plan)
	}
	_, _ = fmt.Fprintf(rt.stdout, "[DRY-RUN] %s\n", plan.Command)
	if plan.Gated && plan.AllowSendEnabled != nil {
		_, _ = fmt.Fprintf(rt.stdout, "  allow_send_enabled: %v\n", *plan.AllowSendEnabled)
	}
	if plan.OutputDir != "" {
		_, _ = fmt.Fprintf(rt.stdout, "  output_dir: %s\n", plan.OutputDir)
	}
	for _, r := range plan.Requests {
		_, _ = fmt.Fprintf(rt.stdout, "  %s %s\n", r.Method, r.URL)
		if len(r.Query) > 0 {
			b, _ := json.Marshal(r.Query)
			_, _ = fmt.Fprintf(rt.stdout, "    query: %s\n", string(b))
		}
		if len(r.Payload) > 0 {
			b, _ := json.Marshal(r.Payload)
			_, _ = fmt.Fprintf(rt.stdout, "    payload: %s\n", string(b))
		}
	}
	for _, n := range plan.Notes {
		_, _ = fmt.Fprintf(rt.stdout, "  note: %s\n", n)
	}
	return nil
}

func (rt *runtimeEnv) parseSingleDate(spec string) (string, error) {
	today := rt.now().Format("2006-01-02")
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case "", "today":
		return today, nil
	case "yesterday":
		return rt.now().AddDate(0, 0, -1).Format("2006-01-02"), nil
	default:
		t, err := time.Parse("2006-01-02", strings.TrimSpace(spec))
		if err != nil {
			return "", usageErrorf("invalid --date %q (expected today, yesterday, or YYYY-MM-DD)", spec)
		}
		return t.Format("2006-01-02"), nil
	}
}

func (rt *runtimeEnv) parseDateWindow(dateSpec, fromSpec, toSpec string, days int, defaultDays int) (string, string, error) {
	if fromSpec != "" || toSpec != "" {
		if fromSpec == "" || toSpec == "" {
			return "", "", usageErrorf("--from and --to must be provided together (YYYY-MM-DD)")
		}
		fromT, err := time.Parse("2006-01-02", strings.TrimSpace(fromSpec))
		if err != nil {
			return "", "", usageErrorf("invalid --from %q (expected YYYY-MM-DD)", fromSpec)
		}
		toT, err := time.Parse("2006-01-02", strings.TrimSpace(toSpec))
		if err != nil {
			return "", "", usageErrorf("invalid --to %q (expected YYYY-MM-DD)", toSpec)
		}
		if fromT.After(toT) {
			return "", "", usageErrorf("--from (%s) cannot be after --to (%s)", fromSpec, toSpec)
		}
		return fromT.Format("2006-01-02"), toT.Format("2006-01-02"), nil
	}
	if dateSpec != "" {
		d, err := rt.parseSingleDate(dateSpec)
		if err != nil {
			return "", "", err
		}
		return d, d, nil
	}
	if days <= 0 {
		days = defaultDays
	}
	end := rt.now()
	start := end.AddDate(0, 0, -(days - 1))
	return start.Format("2006-01-02"), end.Format("2006-01-02"), nil
}

func (rt *runtimeEnv) resolveKids(ctx context.Context, kidFlag string, requireSingle bool) ([]procare.Kid, error) {
	c, err := rt.ensureClient()
	if err != nil {
		return nil, err
	}
	kids, err := c.Kids(ctx)
	if err != nil {
		return nil, err
	}
	if len(kids) == 0 {
		return nil, usageErrorf("no children found on this ProCare parent account")
	}

	selector := strings.TrimSpace(kidFlag)
	if selector == "" && rt.cfg != nil {
		selector = strings.TrimSpace(rt.cfg.DefaultKid)
	}

	if selector == "" || strings.EqualFold(selector, "all") {
		if requireSingle && len(kids) > 1 {
			names := make([]string, 0, len(kids))
			for _, k := range kids {
				names = append(names, fmt.Sprintf("%s (%s)", k.Name, k.ID))
			}
			return nil, usageErrorf("multiple children on account (%s); specify --kid <id|name>", strings.Join(names, ", "))
		}
		return kids, nil
	}

	var matched []procare.Kid
	lower := strings.ToLower(selector)
	for _, k := range kids {
		if strings.EqualFold(k.ID, selector) ||
			strings.EqualFold(k.Name, selector) ||
			strings.EqualFold(k.FirstName, selector) ||
			strings.Contains(strings.ToLower(k.Name), lower) {
			matched = append(matched, k)
		}
	}
	if len(matched) == 0 {
		return nil, usageErrorf("no child matched --kid %q (run `procare-cli kids` to list children)", selector)
	}
	if requireSingle && len(matched) > 1 {
		return nil, usageErrorf("multiple children matched --kid %q; use an exact child ID", selector)
	}
	return matched, nil
}

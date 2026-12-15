// Package api implements the host-locked, self-healing HTTP client for ProCare Connect.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-retryablehttp"

	"github.com/stozo04/procare-cli/internal/auth"
	"github.com/stozo04/procare-cli/internal/config"
	"github.com/stozo04/procare-cli/internal/procare"
)

// Compiled-in ProCare Connect endpoints — never configurable to arbitrary hosts.
const (
	DefaultAuthBaseURL   = "https://online-auth.procareconnect.com"
	DefaultAPIBaseURL    = "https://api-school.procareconnect.com"
	DefaultOriginURL     = "https://schools.procareconnect.com"
	AllowedHostSuffix    = ".procareconnect.com"
	AllowedExactHost     = "procareconnect.com"
	defaultPageSize      = 30
	defaultMaxPages      = 25
	defaultHTTPTimeout   = 30 * time.Second
	maxResponseBodyBytes = 32 << 20 // 32 MiB safety cap
)

// ErrAuth indicates authentication failed (wrong credentials, MFA required, or rejected token).
var ErrAuth = errors.New("authentication failed")

// ErrHostPolicy indicates a URL violated the ProCare host allowlist.
var ErrHostPolicy = errors.New("host policy violation")

// StatusError captures a non-2xx API response without leaking credentials.
type StatusError struct {
	StatusCode int
	Endpoint   string
	Message    string
}

func (e *StatusError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("procare API %s returned HTTP %d: %s", e.Endpoint, e.StatusCode, e.Message)
	}
	return fmt.Sprintf("procare API %s returned HTTP %d", e.Endpoint, e.StatusCode)
}

// ValidateProCareURL ensures u is HTTPS and targets procareconnect.com or a subdomain.
func ValidateProCareURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid URL %q: %w", ErrHostPolicy, raw, err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("%w: non-HTTPS scheme %q rejected", ErrHostPolicy, u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: userinfo in URL is not permitted", ErrHostPolicy)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, fmt.Errorf("%w: empty hostname", ErrHostPolicy)
	}
	if u.Port() != "" && u.Port() != "443" {
		return nil, fmt.Errorf("%w: non-standard port %q rejected", ErrHostPolicy, u.Port())
	}
	if host != AllowedExactHost && !strings.HasSuffix(host, AllowedHostSuffix) {
		return nil, fmt.Errorf("%w: host %q is outside %s", ErrHostPolicy, host, AllowedExactHost)
	}
	return u, nil
}

// Client talks to ProCare Connect with automatic token caching, 401 re-auth, and retries
// on idempotent reads and login. Non-idempotent writes never retry automatically.
type Client struct {
	cfg            *config.Config
	httpClient     *http.Client
	noRetryClient  *http.Client
	retryClient    *retryablehttp.Client
	authBaseURL    string
	fallbackAPIURL string
	skipHostCheck  bool
	tok            auth.Token
	warnf          func(format string, args ...interface{})
}

// ClientOption customizes a Client (used in tests to inject httptest servers).
type ClientOption func(*Client)

// WithTestEndpoints overrides base URLs and disables the procareconnect.com host check.
// Intended for unit/integration tests against httptest.Server only.
func WithTestEndpoints(authURL, apiURL string, hc *http.Client) ClientOption {
	return func(c *Client) {
		c.authBaseURL = strings.TrimRight(authURL, "/")
		c.fallbackAPIURL = strings.TrimRight(apiURL, "/")
		c.skipHostCheck = true
		if hc != nil {
			c.httpClient = hc
			c.noRetryClient = hc
		}
	}
}

// WithTestTransport wires an in-memory RoundTripper into both the real retryable
// read/login client (with minimal retry backoff) and the non-retrying write client.
func WithTestTransport(authURL, apiURL string, rt http.RoundTripper) ClientOption {
	return func(c *Client) {
		c.authBaseURL = strings.TrimRight(authURL, "/")
		c.fallbackAPIURL = strings.TrimRight(apiURL, "/")
		c.skipHostCheck = true
		c.retryClient.RetryWaitMin = 1 * time.Millisecond
		c.retryClient.RetryWaitMax = 5 * time.Millisecond
		c.retryClient.HTTPClient.Transport = rt
		c.noRetryClient.Transport = rt
	}
}

// WithWarnFunc sets a stderr warning sink for non-fatal self-healing notices.
func WithWarnFunc(fn func(format string, args ...interface{})) ClientOption {
	return func(c *Client) {
		c.warnf = fn
	}
}

// NewClient constructs a retryable, self-healing ProCare Connect API client.
func NewClient(cfg *config.Config, opts ...ClientOption) *Client {
	checkRedirect := func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("stopped after 5 redirects")
		}
		if _, err := ValidateProCareURL(req.URL.String()); err != nil {
			req.Header.Del("Authorization")
			return err
		}
		return nil
	}

	rc := retryablehttp.NewClient()
	rc.RetryMax = 3
	rc.RetryWaitMin = 400 * time.Millisecond
	rc.RetryWaitMax = 5 * time.Second
	rc.Logger = nil
	rc.HTTPClient.Timeout = defaultHTTPTimeout
	rc.HTTPClient.CheckRedirect = checkRedirect
	rc.CheckRetry = func(ctx context.Context, resp *http.Response, err error) (bool, error) {
		if resp != nil && resp.Request != nil && !isRetrySafeRequest(resp.Request) {
			return false, nil
		}
		return retryablehttp.DefaultRetryPolicy(ctx, resp, err)
	}

	noRetry := &http.Client{
		Timeout:       defaultHTTPTimeout,
		CheckRedirect: checkRedirect,
	}

	c := &Client{
		cfg:            cfg,
		httpClient:     rc.StandardClient(),
		noRetryClient:  noRetry,
		retryClient:    rc,
		authBaseURL:    DefaultAuthBaseURL,
		fallbackAPIURL: DefaultAPIBaseURL,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func isRetrySafeRequest(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead:
		return true
	case http.MethodPost:
		return req.URL != nil && strings.TrimRight(req.URL.Path, "/") == "/sessions"
	default:
		return false
	}
}

func (c *Client) warn(format string, args ...interface{}) {
	if c.warnf != nil {
		c.warnf(format, args...)
	}
}

// ResolvedBaseURL returns the active tenant API base URL (from cached token or default).
func (c *Client) ResolvedBaseURL() string {
	if c.tok.BaseURL != "" {
		return strings.TrimRight(c.tok.BaseURL, "/")
	}
	if c.cfg != nil && c.cfg.TokenCachePath != "" {
		if tok, ok, err := auth.Load(c.cfg.TokenCachePath); err == nil && ok {
			if c.skipHostCheck {
				return strings.TrimRight(tok.BaseURL, "/")
			}
			if _, verr := ValidateProCareURL(tok.BaseURL); verr == nil {
				return strings.TrimRight(tok.BaseURL, "/")
			}
		}
	}
	return strings.TrimRight(c.fallbackAPIURL, "/")
}

type authSessionRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Platform string `json:"platform"`
}

type authSite struct {
	ID        string `json:"id"`
	BaseURL   string `json:"base_url"`
	WebURL    string `json:"web_url"`
	Tenancy   string `json:"tenancy"`
	IsDefault bool   `json:"is_default"`
	Name      string `json:"name"`
}

type authSessionResponse struct {
	AuthToken string     `json:"auth_token"`
	AccessTo  string     `json:"access_to"`
	Role      string     `json:"role"`
	Sites     []authSite `json:"sites"`
	User      struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
	Errors []string `json:"errors"`
}

// Login forces a fresh parent authentication against online-auth.procareconnect.com
// and saves the resulting session token + tenant base_url to the token cache.
func (c *Client) Login(ctx context.Context) (auth.Token, error) {
	if err := c.cfg.RequireCredentials(); err != nil {
		return auth.Token{}, err
	}
	endpoint := c.authBaseURL + "/sessions"
	if !c.skipHostCheck {
		if _, err := ValidateProCareURL(endpoint); err != nil {
			return auth.Token{}, err
		}
	}

	payload := authSessionRequest{
		Email:    c.cfg.Email,
		Password: c.cfg.Password,
		Role:     "carer",
		Platform: "web",
	}
	bodyBytes, err := json.Marshal(payload) //nolint:gosec // G117: intentional auth payload sent over HTTPS to online-auth.procareconnect.com
	if err != nil {
		return auth.Token{}, fmt.Errorf("encode login payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return auth.Token{}, fmt.Errorf("build login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", DefaultOriginURL)
	req.Header.Set("Referer", DefaultOriginURL+"/")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return auth.Token{}, fmt.Errorf("login request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return auth.Token{}, fmt.Errorf("read login response: %w", err)
	}

	var ar authSessionResponse
	_ = json.Unmarshal(raw, &ar)

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusUnprocessableEntity || resp.StatusCode == http.StatusForbidden {
		msg := strings.Join(ar.Errors, "; ")
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return auth.Token{}, fmt.Errorf("%w: %s", ErrAuth, msg)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return auth.Token{}, &StatusError{StatusCode: resp.StatusCode, Endpoint: "/sessions", Message: strings.Join(ar.Errors, "; ")}
	}
	if ar.AccessTo != "" && ar.AccessTo != "regular_requests" {
		return auth.Token{}, fmt.Errorf("%w: account requires additional verification (%s); disable MFA or verify device first", ErrAuth, ar.AccessTo)
	}
	if ar.AuthToken == "" {
		return auth.Token{}, fmt.Errorf("%w: login succeeded but returned empty auth_token", ErrAuth)
	}

	selected := selectDefaultSite(ar.Sites)
	baseURL := selected.BaseURL
	if baseURL == "" {
		baseURL = c.fallbackAPIURL
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if !c.skipHostCheck {
		if _, err := ValidateProCareURL(baseURL); err != nil {
			return auth.Token{}, fmt.Errorf("login returned untrusted site base_url: %w", err)
		}
	}

	webURL := strings.TrimRight(selected.WebURL, "/")
	if webURL == "" {
		webURL = DefaultOriginURL
	}

	tok := auth.Token{
		Token:    ar.AuthToken,
		UserID:   ar.User.ID,
		Role:     ar.Role,
		BaseURL:  baseURL,
		WebURL:   webURL,
		Tenancy:  selected.Tenancy,
		SiteID:   selected.ID,
		CachedAt: time.Now().UTC(),
	}
	c.tok = tok

	if c.cfg.TokenCachePath != "" {
		if err := auth.Save(c.cfg.TokenCachePath, tok); err != nil {
			c.warn("warning: could not save token cache: %v", err)
		}
	}
	return tok, nil
}

func selectDefaultSite(sites []authSite) authSite {
	for _, s := range sites {
		if s.IsDefault && s.BaseURL != "" {
			return s
		}
	}
	for _, s := range sites {
		if s.BaseURL != "" {
			return s
		}
	}
	return authSite{}
}

// EnsureAuth loads a valid cached token or logs in fresh when missing/invalid.
func (c *Client) EnsureAuth(ctx context.Context) error {
	if !c.tok.Empty() {
		return nil
	}
	if c.cfg.TokenCachePath != "" {
		tok, ok, err := auth.Load(c.cfg.TokenCachePath)
		if err != nil {
			c.warn("warning: token cache unreadable (%v); logging in fresh", err)
		} else if ok {
			if c.skipHostCheck {
				c.tok = tok
				return nil
			}
			if _, verr := ValidateProCareURL(tok.BaseURL); verr == nil {
				c.tok = tok
				return nil
			}
			c.warn("warning: cached token had invalid base_url; logging in fresh")
		}
	}
	_, err := c.Login(ctx)
	return err
}

func (c *Client) doAuthedJSON(ctx context.Context, method, path string, query url.Values, body interface{}, out interface{}) error {
	if err := c.EnsureAuth(ctx); err != nil {
		return err
	}

	for attempt := 0; attempt < 2; attempt++ {
		status, raw, err := c.doOnce(ctx, method, path, query, body)
		if err != nil {
			return err
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			c.warn("session expired (HTTP 401); re-authenticating automatically")
			c.tok = auth.Token{}
			if _, lerr := c.Login(ctx); lerr != nil {
				return lerr
			}
			continue
		}
		if status == http.StatusUnauthorized {
			return fmt.Errorf("%w: API rejected refreshed token on %s", ErrAuth, path)
		}
		if status < 200 || status >= 300 {
			return &StatusError{StatusCode: status, Endpoint: path, Message: extractAPIErrorMessage(raw)}
		}
		if out != nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				return fmt.Errorf("decode %s response: %w", path, err)
			}
		}
		return nil
	}
	return fmt.Errorf("%w: failed after re-authentication on %s", ErrAuth, path)
}

func (c *Client) doOnce(ctx context.Context, method, path string, query url.Values, body interface{}) (int, []byte, error) {
	base := strings.TrimRight(c.tok.BaseURL, "/")
	fullURL := base + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}
	if !c.skipHostCheck {
		if _, err := ValidateProCareURL(fullURL); err != nil {
			return 0, nil, err
		}
	}

	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("encode request body: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return 0, nil, fmt.Errorf("build request %s %s: %w", method, path, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.tok.Token)
	origin := c.tok.WebURL
	if origin == "" {
		origin = DefaultOriginURL
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", origin+"/")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	hc := c.httpClient
	if method != http.MethodGet && method != http.MethodHead {
		hc = c.noRetryClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("request %s %s failed: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read response %s: %w", path, err)
	}
	return resp.StatusCode, raw, nil
}

func extractAPIErrorMessage(raw []byte) string {
	var parsed struct {
		Error   string   `json:"error"`
		Message string   `json:"message"`
		Errors  []string `json:"errors"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil {
		if len(parsed.Errors) > 0 {
			return strings.Join(parsed.Errors, "; ")
		}
		if parsed.Error != "" {
			return parsed.Error
		}
		if parsed.Message != "" {
			return parsed.Message
		}
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 160 {
		s = s[:160] + "..."
	}
	return s
}

// Kids returns all children on the authenticated parent account.
func (c *Client) Kids(ctx context.Context) ([]procare.Kid, error) {
	var resp struct {
		Kids []procare.Kid `json:"kids"`
	}
	if err := c.doAuthedJSON(ctx, http.MethodGet, "/api/web/parent/kids", nil, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Kids == nil {
		return []procare.Kid{}, nil
	}
	return resp.Kids, nil
}

// KidDetail returns the detailed profile for one child.
func (c *Client) KidDetail(ctx context.Context, kidID string) (procare.Kid, error) {
	var resp struct {
		Kid procare.Kid `json:"kid"`
	}
	path := "/api/web/parent/kids/" + url.PathEscape(kidID)
	if err := c.doAuthedJSON(ctx, http.MethodGet, path, nil, nil, &resp); err != nil {
		return procare.Kid{}, err
	}
	return resp.Kid, nil
}

// DailyActivities fetches all pages of daily activities for a child in [dateFrom, dateTo].
func (c *Client) DailyActivities(ctx context.Context, kid procare.Kid, dateFrom, dateTo string, includeRaw bool) ([]procare.DailyActivity, error) {
	var all []procare.DailyActivity
	for page := 1; page <= defaultMaxPages; page++ {
		q := url.Values{}
		q.Set("kid_id", kid.ID)
		q.Set("filters[daily_activity][date_from]", dateFrom)
		q.Set("filters[daily_activity][date_to]", dateTo)
		q.Set("page", strconv.Itoa(page))

		var resp struct {
			Page            int               `json:"page"`
			PerPage         int               `json:"per_page"`
			DailyActivities []json.RawMessage `json:"daily_activities"`
		}
		if err := c.doAuthedJSON(ctx, http.MethodGet, "/api/web/parent/daily_activities", q, nil, &resp); err != nil {
			return nil, err
		}
		for _, raw := range resp.DailyActivities {
			var a procare.DailyActivity
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, fmt.Errorf("parse daily activity: %w", err)
			}
			a.KidID = kid.ID
			a.KidName = kid.Name
			if includeRaw {
				a.Raw = raw
			}
			all = append(all, a)
		}
		perPage := resp.PerPage
		if perPage <= 0 {
			perPage = defaultPageSize
		}
		if len(resp.DailyActivities) < perPage {
			break
		}
	}
	if all == nil {
		return []procare.DailyActivity{}, nil
	}
	return all, nil
}

// Photos fetches all photos for a child over [dateFrom, dateTo].
func (c *Client) Photos(ctx context.Context, kid procare.Kid, dateFrom, dateTo string) ([]procare.MediaItem, error) {
	return c.fetchMedia(ctx, kid, "photo", "/api/web/parent/photos", dateFrom, dateTo)
}

// Videos fetches all videos for a child over [dateFrom, dateTo].
func (c *Client) Videos(ctx context.Context, kid procare.Kid, dateFrom, dateTo string) ([]procare.MediaItem, error) {
	return c.fetchMedia(ctx, kid, "video", "/api/web/parent/videos", dateFrom, dateTo)
}

func (c *Client) fetchMedia(ctx context.Context, kid procare.Kid, kind, path, dateFrom, dateTo string) ([]procare.MediaItem, error) {
	var all []procare.MediaItem
	for page := 1; page <= defaultMaxPages; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Add(fmt.Sprintf("filters[%s][kid_ids][]", kind), kid.ID)
		q.Set(fmt.Sprintf("filters[%s][datetime_from]", kind), dateFrom+" 00:00")
		q.Set(fmt.Sprintf("filters[%s][datetime_to]", kind), dateTo+" 23:59")

		var rawResp struct {
			Page    int                 `json:"page"`
			PerPage int                 `json:"per_page"`
			Total   int                 `json:"total"`
			Photos  []procare.MediaItem `json:"photos"`
			Videos  []procare.MediaItem `json:"videos"`
		}
		if err := c.doAuthedJSON(ctx, http.MethodGet, path, q, nil, &rawResp); err != nil {
			return nil, err
		}
		batch := rawResp.Photos
		if kind == "video" {
			batch = rawResp.Videos
		}
		for _, item := range batch {
			item.KidID = kid.ID
			item.KidName = kid.Name
			item.Kind = kind
			if kind == "video" {
				item.IsVideo = true
				if item.VideoFileURL != "" {
					item.DownloadURL = item.VideoFileURL
				} else {
					item.DownloadURL = item.MainURL
				}
			} else {
				if item.MainURL != "" {
					item.DownloadURL = item.MainURL
				} else {
					item.DownloadURL = item.MediumURL
				}
			}
			all = append(all, item)
		}
		perPage := rawResp.PerPage
		if perPage <= 0 {
			perPage = defaultPageSize
		}
		if len(batch) < perPage || (rawResp.Total > 0 && len(all) >= rawResp.Total) {
			break
		}
	}
	if all == nil {
		return []procare.MediaItem{}, nil
	}
	return all, nil
}

// Signins fetches check-in/out records and stats for a child over [dateFrom, dateTo].
func (c *Client) Signins(ctx context.Context, kid procare.Kid, dateFrom, dateTo string) (procare.SigninsResult, error) {
	q := url.Values{}
	q.Set("kid_id", kid.ID)
	q.Set("from", dateFrom)
	q.Set("to", dateTo)

	var resp struct {
		Signins []procare.SigninRecord `json:"signins"`
		Stats   procare.SigninStats    `json:"stats"`
	}
	if err := c.doAuthedJSON(ctx, http.MethodGet, "/api/web/parent/kids/signins", q, nil, &resp); err != nil {
		return procare.SigninsResult{}, err
	}
	for i := range resp.Signins {
		resp.Signins[i].KidID = kid.ID
		resp.Signins[i].KidName = kid.Name
	}
	if resp.Signins == nil {
		resp.Signins = []procare.SigninRecord{}
	}
	return procare.SigninsResult{
		KidID:   kid.ID,
		KidName: kid.Name,
		Signins: resp.Signins,
		Stats:   resp.Stats,
	}, nil
}

// SchoolMessages fetches paginated school announcements and front-office messages.
func (c *Client) SchoolMessages(ctx context.Context, kidID string, page int) ([]procare.SchoolMessage, int, error) {
	if page <= 0 {
		page = 1
	}
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	if kidID != "" {
		q.Set("kid_id", kidID)
	}
	var resp struct {
		Total    int                     `json:"total"`
		Messages []procare.SchoolMessage `json:"messages"`
	}
	if err := c.doAuthedJSON(ctx, http.MethodGet, "/api/web/parent/messages", q, nil, &resp); err != nil {
		return nil, 0, err
	}
	if resp.Messages == nil {
		return []procare.SchoolMessage{}, resp.Total, nil
	}
	return resp.Messages, resp.Total, nil
}

// Conversations fetches the 2-way classroom conversation inbox summary.
func (c *Client) Conversations(ctx context.Context, kidID string) ([]procare.ConversationMessage, error) {
	q := url.Values{}
	if kidID != "" {
		q.Set("kid_id", kidID)
	}
	var resp struct {
		Messages []procare.ConversationMessage `json:"messages"`
	}
	if err := c.doAuthedJSON(ctx, http.MethodGet, "/api/web/parent/conversations", q, nil, &resp); err != nil {
		return nil, err
	}
	for i := range resp.Messages {
		if resp.Messages[i].Kid != nil {
			resp.Messages[i].KidID = resp.Messages[i].Kid.ID
			resp.Messages[i].KidName = resp.Messages[i].Kid.Name
		}
	}
	if resp.Messages == nil {
		return []procare.ConversationMessage{}, nil
	}
	return resp.Messages, nil
}

// ConversationThread fetches the full 2-way parent <-> teacher chat history for one child.
func (c *Client) ConversationThread(ctx context.Context, kid procare.Kid, page int, allPages bool) ([]procare.ConversationMessage, error) {
	if page <= 0 {
		page = 1
	}
	maxPage := page
	if allPages {
		maxPage = defaultMaxPages
	}
	var all []procare.ConversationMessage
	for p := page; p <= maxPage; p++ {
		q := url.Values{}
		q.Set("kid_id", kid.ID)
		q.Set("page", strconv.Itoa(p))

		var resp struct {
			Page     int                           `json:"page"`
			PerPage  int                           `json:"per_page"`
			Total    int                           `json:"total"`
			Messages []procare.ConversationMessage `json:"messages"`
		}
		if err := c.doAuthedJSON(ctx, http.MethodGet, "/api/web/parent/conversation", q, nil, &resp); err != nil {
			return nil, err
		}
		for _, m := range resp.Messages {
			m.KidID = kid.ID
			m.KidName = kid.Name
			all = append(all, m)
		}
		perPage := resp.PerPage
		if perPage <= 0 {
			perPage = defaultPageSize
		}
		if !allPages || len(resp.Messages) < perPage || (resp.Total > 0 && len(all) >= resp.Total) {
			break
		}
	}
	if all == nil {
		return []procare.ConversationMessage{}, nil
	}
	return all, nil
}

// SendMessagePayload builds the JSON payload for sending a classroom or admin message.
func SendMessagePayload(channel, kidID, subject, text string) (string, map[string]interface{}, error) {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "", "conversation", "classroom", "teacher":
		return "/api/web/parent/conversations", map[string]interface{}{
			"message": map[string]interface{}{
				"kid_id": kidID,
				"text":   text,
			},
		}, nil
	case "admin", "office", "front-office", "school":
		msg := map[string]interface{}{
			"kid_ids":      []string{kidID},
			"text":         text,
			"message_type": "parent_admin_com",
		}
		if subject != "" {
			msg["subject"] = subject
		}
		return "/api/web/parent/messages", map[string]interface{}{
			"message": msg,
		}, nil
	default:
		return "", nil, fmt.Errorf("unsupported channel %q (use \"conversation\" or \"admin\")", channel)
	}
}

// SendMessage sends an outbound message to classroom teachers or front-office admin.
// Callers must enforce config.RequireSendAllowed() before invoking this method.
func (c *Client) SendMessage(ctx context.Context, channel, kidID, subject, text string) (json.RawMessage, error) {
	path, payload, err := SendMessagePayload(channel, kidID, subject, text)
	if err != nil {
		return nil, err
	}
	var out json.RawMessage
	if err := c.doAuthedJSON(ctx, http.MethodPost, path, nil, payload, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		out = json.RawMessage(`{"status":"sent"}`)
	}
	return out, nil
}

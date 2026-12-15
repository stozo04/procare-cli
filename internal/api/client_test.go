package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stozo04/procare-cli/internal/auth"
	"github.com/stozo04/procare-cli/internal/config"
	"github.com/stozo04/procare-cli/internal/procare"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newMockClient(h http.HandlerFunc) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h(rec, r)
			return rec.Result(), nil
		}),
	}
}

func TestValidateProCareURLHostLock(t *testing.T) {
	valid := []string{
		"https://online-auth.procareconnect.com/sessions",
		"https://api-school.procareconnect.com/api/web/parent/kids",
		"https://api-school.primrose.procareconnect.com/api/web/parent/kids",
		"https://mobile.cdn.procareconnect.com/photo.jpg?sig=abc",
		"https://private.cdn.procareconnect.com/video.mp4?sig=xyz",
	}
	for _, u := range valid {
		if _, err := ValidateProCareURL(u); err != nil {
			t.Errorf("expected valid URL %q, got err: %v", u, err)
		}
	}

	invalid := []string{
		"http://api-school.procareconnect.com/api/web/parent/kids",
		"https://evil.example.com/sessions",
		"https://procareconnect.com.evil.com/sessions",
		"https://user:pass@api-school.procareconnect.com/",
		"https://api-school.procareconnect.com:8443/api/web/parent/kids",
		"file:///etc/passwd",
	}
	for _, u := range invalid {
		if _, err := ValidateProCareURL(u); !errors.Is(err, ErrHostPolicy) {
			t.Errorf("expected ErrHostPolicy for %q, got %v", u, err)
		}
	}
}

func TestSelfHealingReAuthOn401(t *testing.T) {
	var loginCalls atomic.Int32
	var kidsCalls atomic.Int32
	const mockBase = "https://api-school.test.procareconnect.com"

	hc := newMockClient(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sessions":
			n := loginCalls.Add(1)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"auth_token": "fresh-token-" + string(rune('0'+n)),
				"access_to":  "regular_requests",
				"role":       "carer",
				"user":       map[string]string{"id": "u-1"},
				"sites": []map[string]interface{}{
					{"id": "s-1", "base_url": mockBase, "web_url": "https://schools.procareconnect.com", "is_default": true, "tenancy": "test"},
				},
			})
		case "/api/web/parent/kids":
			kidsCalls.Add(1)
			if r.Header.Get("Authorization") == "Bearer expired-token" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"expired"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"kids": []map[string]interface{}{
					{"id": "kid-1", "name": "Mila Test", "first_name": "Mila", "last_name": "Test"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	tokPath := filepath.Join(t.TempDir(), "token.json")
	if err := auth.Save(tokPath, auth.Token{
		Token:   "expired-token",
		UserID:  "u-1",
		Role:    "carer",
		BaseURL: mockBase,
	}); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Email:          "parent@example.com",
		Password:       "pw",
		TokenCachePath: tokPath,
	}
	client := NewClient(cfg, WithTestEndpoints("https://online-auth.procareconnect.com", mockBase, hc))

	kids, err := client.Kids(context.Background())
	if err != nil {
		t.Fatalf("Kids after 401 self-heal failed: %v", err)
	}
	if len(kids) != 1 || kids[0].ID != "kid-1" {
		t.Fatalf("unexpected kids: %+v", kids)
	}
	if loginCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 re-login call, got %d", loginCalls.Load())
	}
	if kidsCalls.Load() != 2 {
		t.Fatalf("expected 2 kids calls (401 + healed retry), got %d", kidsCalls.Load())
	}

	reloaded, ok, err := auth.Load(tokPath)
	if err != nil || !ok || reloaded.Token == "expired-token" {
		t.Fatalf("expected refreshed token persisted to cache, got %+v", reloaded)
	}
}

func TestMFAChallengeFailsFastWithErrAuth(t *testing.T) {
	hc := newMockClient(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"auth_token": "challenge-tok",
			"access_to":  "mfa_verification",
			"role":       "carer",
		})
	})

	cfg := &config.Config{Email: "p@example.com", Password: "pw"}
	client := NewClient(cfg, WithTestEndpoints("https://online-auth.procareconnect.com", DefaultAPIBaseURL, hc))
	if _, err := client.Login(context.Background()); !errors.Is(err, ErrAuth) {
		t.Fatalf("expected ErrAuth on MFA challenge, got %v", err)
	}
}

func TestPaginationAndMediaMapping(t *testing.T) {
	const mockBase = "https://api-school.test.procareconnect.com"
	hc := newMockClient(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sessions":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"auth_token": "tok-1",
				"access_to":  "regular_requests",
				"role":       "carer",
				"sites":      []map[string]interface{}{{"base_url": mockBase, "is_default": true}},
			})
		case "/api/web/parent/daily_activities":
			page := r.URL.Query().Get("page")
			if page == "1" {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"page": 1, "per_page": 1,
					"daily_activities": []map[string]interface{}{{"id": "a1", "activity_type": "meal_activity"}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"page": 2, "per_page": 1,
				"daily_activities": []map[string]interface{}{},
			})
		case "/api/web/parent/videos":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"page": 1, "per_page": 30, "total": 1,
				"videos": []map[string]interface{}{
					{"id": "v1", "video_file_url": "https://private.cdn.procareconnect.com/v1.mp4", "main_url": "https://mobile.cdn.procareconnect.com/thumb.jpg"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cfg := &config.Config{Email: "p@example.com", Password: "pw"}
	client := NewClient(cfg, WithTestEndpoints("https://online-auth.procareconnect.com", mockBase, hc))

	kid := procare.Kid{ID: "k1", Name: "Mila"}
	acts, err := client.DailyActivities(context.Background(), kid, "2026-12-01", "2026-12-15", true)
	if err != nil {
		t.Fatalf("DailyActivities: %v", err)
	}
	if len(acts) != 1 || acts[0].KidName != "Mila" || len(acts[0].Raw) == 0 {
		t.Fatalf("unexpected activities: %+v", acts)
	}

	vids, err := client.Videos(context.Background(), kid, "2026-12-01", "2026-12-15")
	if err != nil {
		t.Fatalf("Videos: %v", err)
	}
	if len(vids) != 1 || vids[0].Kind != "video" || vids[0].DownloadURL != "https://private.cdn.procareconnect.com/v1.mp4" {
		t.Fatalf("unexpected videos: %+v", vids)
	}
}

func TestSendMessageNeverRetriesOn5xxOrTransportError(t *testing.T) {
	const mockBase = "https://api-school.test.procareconnect.com"

	t.Run("502 on conversation channel attempts once", func(t *testing.T) {
		var postCount atomic.Int32
		rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			switch r.URL.Path {
			case "/sessions":
				rec.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(rec).Encode(map[string]interface{}{
					"auth_token": "tok-1",
					"access_to":  "regular_requests",
					"role":       "carer",
					"sites":      []map[string]interface{}{{"base_url": mockBase, "is_default": true}},
				})
			case "/api/web/parent/conversations":
				postCount.Add(1)
				rec.WriteHeader(http.StatusBadGateway)
				_, _ = rec.Write([]byte(`{"error":"bad gateway"}`))
			default:
				rec.WriteHeader(http.StatusNotFound)
			}
			return rec.Result(), nil
		})

		cfg := &config.Config{Email: "p@example.com", Password: "pw"}
		client := NewClient(cfg, WithTestTransport("https://online-auth.procareconnect.com", mockBase, rt))

		_, err := client.SendMessage(context.Background(), "conversation", "kid-1", "", "Running late")
		if err == nil {
			t.Fatalf("expected error on 502, got nil")
		}
		var statusErr *StatusError
		if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusBadGateway {
			t.Fatalf("expected *StatusError(502), got %v", err)
		}
		if got := postCount.Load(); got != 1 {
			t.Fatalf("SendMessage must attempt exactly 1 POST on 502, got %d", got)
		}
	})

	t.Run("503 on admin channel attempts once", func(t *testing.T) {
		var postCount atomic.Int32
		rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			switch r.URL.Path {
			case "/sessions":
				rec.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(rec).Encode(map[string]interface{}{
					"auth_token": "tok-1",
					"access_to":  "regular_requests",
					"role":       "carer",
					"sites":      []map[string]interface{}{{"base_url": mockBase, "is_default": true}},
				})
			case "/api/web/parent/messages":
				postCount.Add(1)
				rec.WriteHeader(http.StatusServiceUnavailable)
			default:
				rec.WriteHeader(http.StatusNotFound)
			}
			return rec.Result(), nil
		})

		cfg := &config.Config{Email: "p@example.com", Password: "pw"}
		client := NewClient(cfg, WithTestTransport("https://online-auth.procareconnect.com", mockBase, rt))

		_, err := client.SendMessage(context.Background(), "admin", "kid-1", "Pickup", "Grandma picking up")
		if err == nil {
			t.Fatalf("expected error on 503, got nil")
		}
		if got := postCount.Load(); got != 1 {
			t.Fatalf("SendMessage (admin) must attempt exactly 1 POST on 503, got %d", got)
		}
	})

	t.Run("transport error on send attempts once", func(t *testing.T) {
		var postCount atomic.Int32
		rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/web/parent/conversations" {
				postCount.Add(1)
				return nil, errors.New("connection reset by peer")
			}
			rec := httptest.NewRecorder()
			rec.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(rec).Encode(map[string]interface{}{
				"auth_token": "tok-1",
				"access_to":  "regular_requests",
				"role":       "carer",
				"sites":      []map[string]interface{}{{"base_url": mockBase, "is_default": true}},
			})
			return rec.Result(), nil
		})

		cfg := &config.Config{Email: "p@example.com", Password: "pw"}
		client := NewClient(cfg, WithTestTransport("https://online-auth.procareconnect.com", mockBase, rt))

		if _, err := client.SendMessage(context.Background(), "conversation", "kid-1", "", "Hi"); err == nil {
			t.Fatalf("expected transport error, got nil")
		}
		if got := postCount.Load(); got != 1 {
			t.Fatalf("SendMessage must attempt exactly 1 POST on transport error, got %d", got)
		}
	})
}

func TestSendMessageStillReAuthsOn401(t *testing.T) {
	const mockBase = "https://api-school.test.procareconnect.com"
	var loginCalls atomic.Int32
	var postCalls atomic.Int32

	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		switch r.URL.Path {
		case "/sessions":
			loginCalls.Add(1)
			rec.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(rec).Encode(map[string]interface{}{
				"auth_token": "fresh-tok",
				"access_to":  "regular_requests",
				"role":       "carer",
				"sites":      []map[string]interface{}{{"base_url": mockBase, "is_default": true}},
			})
		case "/api/web/parent/conversations":
			postCalls.Add(1)
			if r.Header.Get("Authorization") == "Bearer stale-tok" {
				rec.WriteHeader(http.StatusUnauthorized)
				return rec.Result(), nil
			}
			rec.WriteHeader(http.StatusCreated)
			_, _ = rec.Write([]byte(`{"id":"msg-1"}`))
		default:
			rec.WriteHeader(http.StatusNotFound)
		}
		return rec.Result(), nil
	})

	tokPath := filepath.Join(t.TempDir(), "token.json")
	if err := auth.Save(tokPath, auth.Token{
		Token:   "stale-tok",
		UserID:  "u-1",
		Role:    "carer",
		BaseURL: mockBase,
	}); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{Email: "p@example.com", Password: "pw", TokenCachePath: tokPath}
	client := NewClient(cfg, WithTestTransport("https://online-auth.procareconnect.com", mockBase, rt))

	if _, err := client.SendMessage(context.Background(), "conversation", "kid-1", "", "On our way"); err != nil {
		t.Fatalf("SendMessage after 401 re-auth failed: %v", err)
	}
	if loginCalls.Load() != 1 || postCalls.Load() != 2 {
		t.Fatalf("expected 1 re-login and 2 POSTs (401 + accepted), got logins=%d posts=%d", loginCalls.Load(), postCalls.Load())
	}
}

func TestReadsAndLoginStillRetryOn429And5xx(t *testing.T) {
	const mockBase = "https://api-school.test.procareconnect.com"
	var loginCalls atomic.Int32
	var kidsCalls atomic.Int32

	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		switch r.URL.Path {
		case "/sessions":
			if loginCalls.Add(1) == 1 {
				rec.WriteHeader(http.StatusServiceUnavailable)
				return rec.Result(), nil
			}
			rec.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(rec).Encode(map[string]interface{}{
				"auth_token": "tok-retry-ok",
				"access_to":  "regular_requests",
				"role":       "carer",
				"sites":      []map[string]interface{}{{"base_url": mockBase, "is_default": true}},
			})
		case "/api/web/parent/kids":
			switch kidsCalls.Add(1) {
			case 1:
				rec.WriteHeader(http.StatusTooManyRequests)
			case 2:
				rec.WriteHeader(http.StatusBadGateway)
			default:
				_ = json.NewEncoder(rec).Encode(map[string]interface{}{
					"kids": []map[string]interface{}{{"id": "kid-1", "name": "Mila"}},
				})
			}
		default:
			rec.WriteHeader(http.StatusNotFound)
		}
		return rec.Result(), nil
	})

	cfg := &config.Config{Email: "p@example.com", Password: "pw"}
	client := NewClient(cfg, WithTestTransport("https://online-auth.procareconnect.com", mockBase, rt))

	kids, err := client.Kids(context.Background())
	if err != nil {
		t.Fatalf("Kids failed after transient 429/502: %v", err)
	}
	if len(kids) != 1 || kids[0].ID != "kid-1" {
		t.Fatalf("unexpected kids: %+v", kids)
	}
	if loginCalls.Load() != 2 {
		t.Fatalf("expected Login to retry on 503 (2 attempts), got %d", loginCalls.Load())
	}
	if kidsCalls.Load() != 3 {
		t.Fatalf("expected GET /parent/kids to retry on 429 and 502 (3 attempts), got %d", kidsCalls.Load())
	}
}

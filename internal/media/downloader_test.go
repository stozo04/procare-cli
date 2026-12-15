package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stozo04/procare-cli/internal/procare"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMediaDownloadSniffsMagicBytesAndSkipExisting(t *testing.T) {
	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00}
	mp4Bytes := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0x00, 0x00, 0x00, 0x00}

	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "" {
				t.Errorf("CDN media request must never carry Authorization header")
			}
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/octet-stream")
			if strings.HasSuffix(r.URL.Path, "/photo") {
				_, _ = rec.Write(jpegBytes)
			} else {
				_, _ = rec.Write(mp4Bytes)
			}
			return rec.Result(), nil
		}),
	}

	outDir := t.TempDir()
	dl := NewDownloader(WithTestHTTPClient(hc))

	items := []procare.MediaItem{
		{
			ID:          "abc1234567890",
			KidID:       "kid-1",
			KidName:     "Mila Test",
			Kind:        "photo",
			Date:        "2026-12-15",
			CreatedAt:   "2026-12-15T10:30:00Z",
			DownloadURL: "https://mobile.cdn.procareconnect.com/photo",
		},
		{
			ID:          "vid9876543210",
			KidID:       "kid-1",
			KidName:     "Mila Test",
			Kind:        "video",
			Date:        "2026-12-15",
			CreatedAt:   "2026-12-15T11:15:00Z",
			DownloadURL: "https://private.cdn.procareconnect.com/video",
		},
	}

	res1, err := dl.DownloadBatch(context.Background(), items, Options{OutDir: outDir, SkipExisting: true})
	if err != nil {
		t.Fatalf("DownloadBatch 1: %v", err)
	}
	if len(res1) != 2 {
		t.Fatalf("expected 2 results, got %d", len(res1))
	}
	if filepath.Ext(res1[0].LocalPath) != ".jpg" || res1[0].Status != "downloaded" || res1[0].SHA256 == "" {
		t.Fatalf("unexpected photo result: %+v", res1[0])
	}
	if filepath.Ext(res1[1].LocalPath) != ".mp4" || res1[1].Status != "downloaded" || res1[1].SHA256 == "" {
		t.Fatalf("unexpected video result: %+v", res1[1])
	}

	res2, err := dl.DownloadBatch(context.Background(), items, Options{OutDir: outDir, SkipExisting: true})
	if err != nil {
		t.Fatalf("DownloadBatch 2: %v", err)
	}
	for i := range res2 {
		if res2[i].Status != "skipped_existing" {
			t.Fatalf("expected skipped_existing on re-run, got %+v", res2[i])
		}
		if res2[i].SHA256 != res1[i].SHA256 {
			t.Fatalf("checksum mismatch on skip: %s != %s", res2[i].SHA256, res1[i].SHA256)
		}
	}
}

func TestMediaDownloadRejectsPathTraversalAndHostPolicy(t *testing.T) {
	outDir := t.TempDir()
	evilItem := procare.MediaItem{
		ID:          "../../../../etc/passwd",
		KidName:     "../../evil",
		Kind:        "photo",
		Date:        "../../../tmp",
		DownloadURL: "https://evil.example.com/pwn.jpg",
	}

	planned, err := Plan([]procare.MediaItem{evilItem}, outDir)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	absOut, _ := filepath.Abs(outDir)
	if !strings.HasPrefix(planned[0].LocalPath, absOut+string(os.PathSeparator)) {
		t.Fatalf("path traversal escaped outDir: %s", planned[0].LocalPath)
	}

	dl := NewDownloader()
	if _, err := dl.DownloadBatch(context.Background(), []procare.MediaItem{evilItem}, Options{OutDir: outDir}); err == nil {
		t.Fatalf("expected host policy error for evil.example.com")
	}
}

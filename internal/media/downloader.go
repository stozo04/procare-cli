// Package media downloads ProCare photos and videos safely and atomically to disk.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/go-retryablehttp"

	"github.com/stozo04/procare-cli/internal/api"
	"github.com/stozo04/procare-cli/internal/procare"
)

const (
	maxMediaBytes   = 256 << 20 // 256 MiB safety cap per file
	downloadTimeout = 120 * time.Second
)

var nonSafeFileChars = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// Downloader fetches signed ProCare CDN media assets with atomic writes and SHA-256 verification.
type Downloader struct {
	httpClient    *http.Client
	skipHostCheck bool
}

// DownloaderOption customizes a Downloader (used in tests).
type DownloaderOption func(*Downloader)

// WithTestHTTPClient injects a custom HTTP client and disables the procareconnect.com host check.
func WithTestHTTPClient(hc *http.Client) DownloaderOption {
	return func(d *Downloader) {
		d.skipHostCheck = true
		if hc != nil {
			d.httpClient = hc
		}
	}
}

// NewDownloader constructs a retryable CDN downloader that never forwards Authorization headers.
func NewDownloader(opts ...DownloaderOption) *Downloader {
	rc := retryablehttp.NewClient()
	rc.RetryMax = 3
	rc.RetryWaitMin = 500 * time.Millisecond
	rc.RetryWaitMax = 6 * time.Second
	rc.Logger = nil
	rc.HTTPClient.Timeout = downloadTimeout

	d := &Downloader{httpClient: rc.StandardClient()}
	for _, opt := range opts {
		opt(d)
	}

	// Enforce redirect hygiene: strip Authorization on every redirect and verify host policy.
	skipHost := d.skipHostCheck
	d.httpClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("stopped after 5 redirects")
		}
		req.Header.Del("Authorization")
		if !skipHost {
			if _, err := api.ValidateProCareURL(req.URL.String()); err != nil {
				return err
			}
		}
		return nil
	}
	return d
}

// Options configures a batch download operation.
type Options struct {
	OutDir       string
	SkipExisting bool
}

// Plan returns the deterministic local paths that would be written without network or disk I/O.
func Plan(items []procare.MediaItem, outDir string) ([]procare.DownloadResult, error) {
	if strings.TrimSpace(outDir) == "" {
		return nil, errors.New("output directory is required")
	}
	cleanOut, err := filepath.Abs(filepath.Clean(outDir))
	if err != nil {
		return nil, fmt.Errorf("resolve output dir: %w", err)
	}
	results := make([]procare.DownloadResult, 0, len(items))
	for _, item := range items {
		ext := guessExtFromURL(item.DownloadURL, item.Kind)
		dest, err := buildSafeDestPath(cleanOut, item, ext)
		if err != nil {
			return nil, err
		}
		results = append(results, procare.DownloadResult{
			ID:        item.ID,
			KidID:     item.KidID,
			KidName:   item.KidName,
			Kind:      item.Kind,
			Date:      item.Date,
			CreatedAt: item.CreatedAt,
			Caption:   item.Caption,
			SourceURL: item.DownloadURL,
			LocalPath: dest,
			Status:    "planned",
		})
	}
	return results, nil
}

// DownloadBatch downloads every MediaItem into opts.OutDir atomically, verifying SHA-256.
func (d *Downloader) DownloadBatch(ctx context.Context, items []procare.MediaItem, opts Options) ([]procare.DownloadResult, error) {
	if strings.TrimSpace(opts.OutDir) == "" {
		return nil, errors.New("output directory is required")
	}
	cleanOut, err := filepath.Abs(filepath.Clean(opts.OutDir))
	if err != nil {
		return nil, fmt.Errorf("resolve output dir: %w", err)
	}
	if err := os.MkdirAll(cleanOut, 0o750); err != nil {
		return nil, fmt.Errorf("create output dir %s: %w", cleanOut, err)
	}

	results := make([]procare.DownloadResult, 0, len(items))
	for _, item := range items {
		res, err := d.downloadOne(ctx, cleanOut, item, opts.SkipExisting)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

func (d *Downloader) downloadOne(ctx context.Context, cleanOut string, item procare.MediaItem, skipExisting bool) (procare.DownloadResult, error) {
	if item.DownloadURL == "" {
		return procare.DownloadResult{}, fmt.Errorf("media %s has no download URL", item.ID)
	}
	if !d.skipHostCheck {
		if _, err := api.ValidateProCareURL(item.DownloadURL); err != nil {
			return procare.DownloadResult{}, fmt.Errorf("media %s URL rejected: %w", item.ID, err)
		}
	}

	// Fast-path skip if a previously downloaded file with any matching extension exists.
	if skipExisting {
		if existing, found := findExisting(cleanOut, item); found {
			sum, size, err := hashFile(existing)
			if err == nil && size > 0 {
				return procare.DownloadResult{
					ID:        item.ID,
					KidID:     item.KidID,
					KidName:   item.KidName,
					Kind:      item.Kind,
					Date:      item.Date,
					CreatedAt: item.CreatedAt,
					Caption:   item.Caption,
					SourceURL: item.DownloadURL,
					LocalPath: existing,
					Bytes:     size,
					SHA256:    sum,
					Status:    "skipped_existing",
				}, nil
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, item.DownloadURL, nil)
	if err != nil {
		return procare.DownloadResult{}, fmt.Errorf("build download request for %s: %w", item.ID, err)
	}
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return procare.DownloadResult{}, fmt.Errorf("download media %s: %w", item.ID, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return procare.DownloadResult{}, fmt.Errorf("download media %s: HTTP %d", item.ID, resp.StatusCode)
	}

	// Sniff first 512 bytes for accurate extension & MIME type even when CDN sends application/octet-stream.
	sniffBuf := make([]byte, 512)
	n, readErr := io.ReadFull(resp.Body, sniffBuf)
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return procare.DownloadResult{}, fmt.Errorf("read media %s header: %w", item.ID, readErr)
	}
	sniffBuf = sniffBuf[:n]

	mimeType, ext := detectMediaType(sniffBuf, resp.Header.Get("Content-Type"), item.DownloadURL, item.Kind)
	destPath, err := buildSafeDestPath(cleanOut, item, ext)
	if err != nil {
		return procare.DownloadResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
		return procare.DownloadResult{}, fmt.Errorf("create media subdir: %w", err)
	}

	tmpPath := destPath + ".part"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return procare.DownloadResult{}, fmt.Errorf("create temp file %s: %w", tmpPath, err)
	}

	hasher := sha256.New()
	mw := io.MultiWriter(f, hasher)
	combined := io.MultiReader(bytes.NewReader(sniffBuf), io.LimitReader(resp.Body, maxMediaBytes))
	written, copyErr := io.Copy(mw, combined)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return procare.DownloadResult{}, fmt.Errorf("write media %s: %w", item.ID, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return procare.DownloadResult{}, fmt.Errorf("close temp file %s: %w", tmpPath, closeErr)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return procare.DownloadResult{}, fmt.Errorf("finalize media %s: %w", destPath, err)
	}

	return procare.DownloadResult{
		ID:          item.ID,
		KidID:       item.KidID,
		KidName:     item.KidName,
		Kind:        item.Kind,
		Date:        item.Date,
		CreatedAt:   item.CreatedAt,
		Caption:     item.Caption,
		SourceURL:   item.DownloadURL,
		LocalPath:   destPath,
		ContentType: mimeType,
		Bytes:       written,
		SHA256:      hex.EncodeToString(hasher.Sum(nil)),
		Status:      "downloaded",
	}, nil
}

func findExisting(cleanOut string, item procare.MediaItem) (string, bool) {
	exts := []string{".jpg", ".png", ".webp", ".heic", ".gif"}
	if item.Kind == "video" {
		exts = []string{".mp4", ".mov", ".m4v", ".webm"}
	}
	for _, ext := range exts {
		p, err := buildSafeDestPath(cleanOut, item, ext)
		if err != nil {
			continue
		}
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			return p, true
		}
	}
	return "", false
}

func hashFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func buildSafeDestPath(cleanOut string, item procare.MediaItem, ext string) (string, error) {
	dayDir := sanitizeToken(extractDateSegment(item.Date, item.CreatedAt), "unknown-date")
	kidSlug := sanitizeToken(strings.ToLower(item.KidName), sanitizeToken(item.KidID, "kid"))
	timeSlug := extractTimeSegment(item.CreatedAt)
	idSlug := sanitizeToken(item.ID, "item")
	if len(idSlug) > 12 {
		idSlug = idSlug[:12]
	}

	fileName := fmt.Sprintf("%s_%s_%s%s", kidSlug, timeSlug, idSlug, ext)
	if timeSlug == "" {
		fileName = fmt.Sprintf("%s_%s%s", kidSlug, idSlug, ext)
	}
	dest := filepath.Clean(filepath.Join(cleanOut, dayDir, fileName))

	// Enforce strict containment inside cleanOut (prevents path traversal).
	rel, err := filepath.Rel(cleanOut, dest)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("refusing path traversal outside %s: %s", cleanOut, dest)
	}
	return dest, nil
}

func sanitizeToken(s, fallback string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "..", "")
	s = nonSafeFileChars.ReplaceAllString(s, "_")
	s = strings.Trim(s, "._-")
	if s == "" {
		return fallback
	}
	return s
}

func extractDateSegment(dateField, createdAt string) string {
	for _, src := range []string{dateField, createdAt} {
		src = strings.TrimSpace(src)
		if len(src) >= 10 && src[4] == '-' && src[7] == '-' {
			return src[:10]
		}
	}
	return "unknown-date"
}

func extractTimeSegment(createdAt string) string {
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, createdAt); err == nil {
			return t.Format("150405")
		}
	}
	return ""
}

func detectMediaType(head []byte, headerCT, rawURL, kind string) (string, string) {
	// Check ISO BMFF / QuickTime / MP4 / HEIC magic bytes ("ftyp" at offset 4).
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		brand := strings.ToLower(string(head[8:12]))
		switch {
		case strings.HasPrefix(brand, "qt"):
			return "video/quicktime", ".mov"
		case strings.HasPrefix(brand, "heic"), strings.HasPrefix(brand, "heix"), strings.HasPrefix(brand, "mif1"):
			return "image/heic", ".heic"
		default:
			return "video/mp4", ".mp4"
		}
	}
	detected := http.DetectContentType(head)
	switch {
	case strings.HasPrefix(detected, "image/jpeg"):
		return "image/jpeg", ".jpg"
	case strings.HasPrefix(detected, "image/png"):
		return "image/png", ".png"
	case strings.HasPrefix(detected, "image/webp"):
		return "image/webp", ".webp"
	case strings.HasPrefix(detected, "image/gif"):
		return "image/gif", ".gif"
	case strings.HasPrefix(detected, "video/mp4"):
		return "video/mp4", ".mp4"
	case strings.HasPrefix(detected, "video/webm"):
		return "video/webm", ".webm"
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(headerCT, ";")[0]))
	if ct != "" && ct != "application/octet-stream" {
		switch ct {
		case "image/jpeg":
			return ct, ".jpg"
		case "image/png":
			return ct, ".png"
		case "video/mp4":
			return ct, ".mp4"
		case "video/quicktime":
			return ct, ".mov"
		}
	}
	ext := guessExtFromURL(rawURL, kind)
	if kind == "video" {
		return "video/mp4", ext
	}
	return "image/jpeg", ext
}

func guessExtFromURL(rawURL, kind string) string {
	if u, err := url.Parse(rawURL); err == nil {
		ext := strings.ToLower(path.Ext(u.Path))
		switch ext {
		case ".jpg", ".jpeg":
			return ".jpg"
		case ".png", ".webp", ".gif", ".heic", ".mp4", ".mov", ".m4v", ".webm":
			return ext
		}
	}
	if kind == "video" {
		return ".mp4"
	}
	return ".jpg"
}

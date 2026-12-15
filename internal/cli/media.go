package cli

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/api"
	"github.com/stozo04/procare-cli/internal/media"
	"github.com/stozo04/procare-cli/internal/procare"
)

func newMediaCmd(rt *runtimeEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "media",
		Short: "List and locally download ProCare photos and videos",
	}
	cmd.AddCommand(
		newMediaListCmd(rt),
		newMediaDownloadCmd(rt),
	)
	return cmd
}

func newMediaListCmd(rt *runtimeEnv) *cobra.Command {
	var (
		dateSpec string
		fromSpec string
		toSpec   string
		days     int
		kidFlag  string
		kind     string
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List photos and videos with metadata and signed download URLs",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateMediaKind(kind); err != nil {
				return err
			}
			dateFrom, dateTo, err := rt.parseDateWindow(dateSpec, fromSpec, toSpec, days, 7)
			if err != nil {
				return err
			}
			c, err := rt.ensureClient()
			if err != nil {
				return err
			}
			if rt.dryRun {
				return rt.emitDryRun(buildMediaDryRunPlan("media list", c.ResolvedBaseURL(), kidFlag, dateFrom, dateTo, kind, "", false))
			}

			kids, err := rt.resolveKids(cmd.Context(), kidFlag, false)
			if err != nil {
				return err
			}
			items, err := fetchMediaItems(cmd.Context(), c, kids, dateFrom, dateTo, kind)
			if err != nil {
				return err
			}
			if rt.jsonOut {
				return rt.writeJSON(items)
			}
			for _, m := range items {
				_, _ = fmt.Fprintf(rt.stdout, "%s\t%s\t%s\t%s\t%s\n", m.Date, m.Kind, m.KidName, m.ID, m.Caption)
			}
			rt.warnf("%d media item(s) from %s to %s", len(items), dateFrom, dateTo)
			return nil
		},
	}

	cmd.Flags().StringVar(&dateSpec, "date", "", "Specific day (today, yesterday, or YYYY-MM-DD)")
	cmd.Flags().StringVar(&fromSpec, "from", "", "Start date (YYYY-MM-DD, requires --to)")
	cmd.Flags().StringVar(&toSpec, "to", "", "End date (YYYY-MM-DD, requires --from)")
	cmd.Flags().IntVar(&days, "days", 7, "Number of days ending today")
	cmd.Flags().StringVar(&kidFlag, "kid", "", "Filter by child ID, name, or \"all\"")
	cmd.Flags().StringVar(&kind, "kind", "all", "Media type: photo, video, or all")
	return cmd
}

func newMediaDownloadCmd(rt *runtimeEnv) *cobra.Command {
	var (
		dateSpec     string
		fromSpec     string
		toSpec       string
		days         int
		kidFlag      string
		kind         string
		outDir       string
		skipExisting bool
	)

	cmd := &cobra.Command{
		Use:   "download",
		Short: "Download photos and videos locally with SHA-256 manifest JSON for DB handoff",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateMediaKind(kind); err != nil {
				return err
			}
			if strings.TrimSpace(outDir) == "" {
				return usageErrorf("--out <dir> is required for `media download`")
			}
			dateFrom, dateTo, err := rt.parseDateWindow(dateSpec, fromSpec, toSpec, days, 7)
			if err != nil {
				return err
			}
			c, err := rt.ensureClient()
			if err != nil {
				return err
			}
			if rt.dryRun {
				return rt.emitDryRun(buildMediaDryRunPlan("media download", c.ResolvedBaseURL(), kidFlag, dateFrom, dateTo, kind, outDir, skipExisting))
			}

			kids, err := rt.resolveKids(cmd.Context(), kidFlag, false)
			if err != nil {
				return err
			}
			items, err := fetchMediaItems(cmd.Context(), c, kids, dateFrom, dateTo, kind)
			if err != nil {
				return err
			}
			dl := rt.ensureDownloader()
			results, err := dl.DownloadBatch(cmd.Context(), items, media.Options{
				OutDir:       outDir,
				SkipExisting: skipExisting,
			})
			if err != nil {
				return err
			}
			if rt.jsonOut {
				return rt.writeJSON(results)
			}
			downloaded, skipped := 0, 0
			for _, r := range results {
				if r.Status == "downloaded" {
					downloaded++
				} else {
					skipped++
				}
				_, _ = fmt.Fprintf(rt.stdout, "[%s] %s (%d bytes) -> %s\n", r.Status, r.Kind, r.Bytes, r.LocalPath)
			}
			rt.warnf("%d downloaded, %d skipped (total %d)", downloaded, skipped, len(results))
			return nil
		},
	}

	cmd.Flags().StringVar(&dateSpec, "date", "", "Specific day (today, yesterday, or YYYY-MM-DD)")
	cmd.Flags().StringVar(&fromSpec, "from", "", "Start date (YYYY-MM-DD, requires --to)")
	cmd.Flags().StringVar(&toSpec, "to", "", "End date (YYYY-MM-DD, requires --from)")
	cmd.Flags().IntVar(&days, "days", 7, "Number of days ending today")
	cmd.Flags().StringVar(&kidFlag, "kid", "", "Filter by child ID, name, or \"all\"")
	cmd.Flags().StringVar(&kind, "kind", "all", "Media type: photo, video, or all")
	cmd.Flags().StringVar(&outDir, "out", "", "Destination directory for downloaded media files (required)")
	cmd.Flags().BoolVar(&skipExisting, "skip-existing", true, "Skip files that already exist locally (idempotent re-runs)")
	return cmd
}

func validateMediaKind(kind string) error {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "all", "photo", "video":
		return nil
	default:
		return usageErrorf("invalid --kind %q (expected photo, video, or all)", kind)
	}
}

func buildMediaDryRunPlan(command, base, kidFlag, dateFrom, dateTo, kind, outDir string, skipExisting bool) procare.DryRunPlan {
	kidLabel := "<resolved_kid_id>"
	if strings.TrimSpace(kidFlag) != "" {
		kidLabel = kidFlag
	}
	reqs := []procare.PlannedRequest{
		{Method: http.MethodGet, URL: base + "/api/web/parent/kids"},
	}
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "" || k == "all" || k == "photo" {
		reqs = append(reqs, procare.PlannedRequest{
			Method: http.MethodGet,
			URL:    base + "/api/web/parent/photos",
			Query: map[string]string{
				"filters[photo][kid_ids][]":     kidLabel,
				"filters[photo][datetime_from]": dateFrom + " 00:00",
				"filters[photo][datetime_to]":   dateTo + " 23:59",
				"page":                          "1",
			},
		})
	}
	if k == "" || k == "all" || k == "video" {
		reqs = append(reqs, procare.PlannedRequest{
			Method: http.MethodGet,
			URL:    base + "/api/web/parent/videos",
			Query: map[string]string{
				"filters[video][kid_ids][]":     kidLabel,
				"filters[video][datetime_from]": dateFrom + " 00:00",
				"filters[video][datetime_to]":   dateTo + " 23:59",
				"page":                          "1",
			},
		})
	}
	notes := []string{}
	if outDir != "" {
		notes = append(notes, fmt.Sprintf("would download matching media atomically into %s (skip_existing=%v)", outDir, skipExisting))
	}
	return procare.DryRunPlan{
		Command:   command,
		Requests:  reqs,
		OutputDir: outDir,
		Notes:     notes,
	}
}

func fetchMediaItems(ctx context.Context, c *api.Client, kids []procare.Kid, dateFrom, dateTo, kind string) ([]procare.MediaItem, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	items := []procare.MediaItem{}
	for _, kid := range kids {
		if k == "" || k == "all" || k == "photo" {
			photos, err := c.Photos(ctx, kid, dateFrom, dateTo)
			if err != nil {
				return nil, err
			}
			items = append(items, photos...)
		}
		if k == "" || k == "all" || k == "video" {
			videos, err := c.Videos(ctx, kid, dateFrom, dateTo)
			if err != nil {
				return nil, err
			}
			items = append(items, videos...)
		}
	}
	return items, nil
}

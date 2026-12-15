package cli

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/media"
	"github.com/stozo04/procare-cli/internal/procare"
)

func newTodayCmd(rt *runtimeEnv) *cobra.Command {
	var (
		dateSpec      string
		kidFlag       string
		downloadMedia string
		skipExisting  bool
	)

	cmd := &cobra.Command{
		Use:   "today",
		Short: "One-shot daily summary: activities, schedule, sign-ins, photos, videos, and messages",
		RunE: func(cmd *cobra.Command, _ []string) error {
			day, err := rt.parseSingleDate(dateSpec)
			if err != nil {
				return err
			}
			c, err := rt.ensureClient()
			if err != nil {
				return err
			}
			if rt.dryRun {
				base := c.ResolvedBaseURL()
				kidLabel := "<resolved_kid_id>"
				if strings.TrimSpace(kidFlag) != "" {
					kidLabel = kidFlag
				}
				plan := procare.DryRunPlan{
					Command:   "today",
					OutputDir: downloadMedia,
					Requests: []procare.PlannedRequest{
						{Method: http.MethodGet, URL: base + "/api/web/parent/kids"},
						{
							Method: http.MethodGet,
							URL:    base + "/api/web/parent/daily_activities",
							Query: map[string]string{
								"kid_id":                              kidLabel,
								"filters[daily_activity][date_from]": day,
								"filters[daily_activity][date_to]":   day,
							},
						},
						{
							Method: http.MethodGet,
							URL:    base + "/api/web/parent/kids/signins",
							Query:  map[string]string{"kid_id": kidLabel, "from": day, "to": day},
						},
						{
							Method: http.MethodGet,
							URL:    base + "/api/web/parent/photos",
							Query: map[string]string{
								"filters[photo][kid_ids][]":     kidLabel,
								"filters[photo][datetime_from]": day + " 00:00",
								"filters[photo][datetime_to]":   day + " 23:59",
							},
						},
						{
							Method: http.MethodGet,
							URL:    base + "/api/web/parent/videos",
							Query: map[string]string{
								"filters[video][kid_ids][]":     kidLabel,
								"filters[video][datetime_from]": day + " 00:00",
								"filters[video][datetime_to]":   day + " 23:59",
							},
						},
						{Method: http.MethodGet, URL: base + "/api/web/parent/conversations"},
						{Method: http.MethodGet, URL: base + "/api/web/parent/messages"},
					},
				}
				if downloadMedia != "" {
					plan.Notes = append(plan.Notes, fmt.Sprintf("would download photos and videos for %s into %s (skip_existing=%v)", day, downloadMedia, skipExisting))
				}
				return rt.emitDryRun(plan)
			}

			kids, err := rt.resolveKids(cmd.Context(), kidFlag, false)
			if err != nil {
				return err
			}

			bundle := procare.TodayBundle{
				Date:           day,
				Kids:           kids,
				Activities:     []procare.DailyActivity{},
				Signins:        []procare.SigninsResult{},
				Photos:         []procare.MediaItem{},
				Videos:         []procare.MediaItem{},
				Conversations:  []procare.ConversationMessage{},
				SchoolMessages: []procare.SchoolMessage{},
			}

			for _, k := range kids {
				acts, aerr := c.DailyActivities(cmd.Context(), k, day, day, false)
				if aerr != nil {
					return aerr
				}
				bundle.Activities = append(bundle.Activities, acts...)

				si, serr := c.Signins(cmd.Context(), k, day, day)
				if serr != nil {
					return serr
				}
				bundle.Signins = append(bundle.Signins, si)

				photos, perr := c.Photos(cmd.Context(), k, day, day)
				if perr != nil {
					return perr
				}
				bundle.Photos = append(bundle.Photos, photos...)

				videos, verr := c.Videos(cmd.Context(), k, day, day)
				if verr != nil {
					return verr
				}
				bundle.Videos = append(bundle.Videos, videos...)

				thread, terr := c.ConversationThread(cmd.Context(), k, 1, false)
				if terr != nil {
					rt.warnf("warning: could not fetch conversation thread for %s: %v", k.Name, terr)
				} else {
					for _, m := range thread {
						if strings.HasPrefix(m.PostedAt, day) {
							bundle.Conversations = append(bundle.Conversations, m)
						}
					}
				}

				schoolMsgs, _, merr := c.SchoolMessages(cmd.Context(), k.ID, 1)
				if merr != nil {
					rt.warnf("warning: could not fetch school messages for %s: %v", k.Name, merr)
				} else {
					for _, m := range schoolMsgs {
						if strings.HasPrefix(m.PostedAt, day) {
							bundle.SchoolMessages = append(bundle.SchoolMessages, m)
						}
					}
				}
			}

			if downloadMedia != "" {
				allMedia := make([]procare.MediaItem, 0, len(bundle.Photos)+len(bundle.Videos))
				allMedia = append(allMedia, bundle.Photos...)
				allMedia = append(allMedia, bundle.Videos...)
				if len(allMedia) > 0 {
					dl := rt.ensureDownloader()
					res, derr := dl.DownloadBatch(cmd.Context(), allMedia, media.Options{
						OutDir:       downloadMedia,
						SkipExisting: skipExisting,
					})
					if derr != nil {
						return derr
					}
					bundle.Downloads = res
				}
			}

			if rt.jsonOut {
				return rt.writeJSON(bundle)
			}

			_, _ = fmt.Fprintf(rt.stdout, "ProCare Summary for %s\n", bundle.Date)
			_, _ = fmt.Fprintf(rt.stdout, "  Children:        %d\n", len(bundle.Kids))
			_, _ = fmt.Fprintf(rt.stdout, "  Activities:      %d\n", len(bundle.Activities))
			_, _ = fmt.Fprintf(rt.stdout, "  Photos:          %d\n", len(bundle.Photos))
			_, _ = fmt.Fprintf(rt.stdout, "  Videos:          %d\n", len(bundle.Videos))
			_, _ = fmt.Fprintf(rt.stdout, "  Chat messages:   %d\n", len(bundle.Conversations))
			_, _ = fmt.Fprintf(rt.stdout, "  School messages: %d\n", len(bundle.SchoolMessages))
			if len(bundle.Downloads) > 0 {
				_, _ = fmt.Fprintf(rt.stdout, "  Downloads:       %d (in %s)\n", len(bundle.Downloads), downloadMedia)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&dateSpec, "date", "today", "Civil date (today, yesterday, or YYYY-MM-DD)")
	cmd.Flags().StringVar(&kidFlag, "kid", "", "Filter by child ID, name, or \"all\"")
	cmd.Flags().StringVar(&downloadMedia, "download-media", "", "Optionally download day's photos and videos into this directory")
	cmd.Flags().BoolVar(&skipExisting, "skip-existing", true, "Skip media files already present in --download-media")
	return cmd
}

package cli

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/procare"
)

func newActivitiesCmd(rt *runtimeEnv) *cobra.Command {
	var (
		dateSpec   string
		fromSpec   string
		toSpec     string
		days       int
		kidFlag    string
		typeFilter string
		includeRaw bool
	)

	cmd := &cobra.Command{
		Use:   "activities",
		Short: "Fetch daily activity feed (meals, naps, notes, check-in/out, photos, videos)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dateFrom, dateTo, err := rt.parseDateWindow(dateSpec, fromSpec, toSpec, days, 7)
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
				notes := []string{}
				if typeFilter != "" {
					notes = append(notes, fmt.Sprintf("client-side filter: activity_type=%s", typeFilter))
				}
				return rt.emitDryRun(procare.DryRunPlan{
					Command: "activities",
					Requests: []procare.PlannedRequest{
						{Method: http.MethodGet, URL: base + "/api/web/parent/kids"},
						{
							Method: http.MethodGet,
							URL:    base + "/api/web/parent/daily_activities",
							Query: map[string]string{
								"kid_id":                              kidLabel,
								"filters[daily_activity][date_from]": dateFrom,
								"filters[daily_activity][date_to]":   dateTo,
								"page":                                "1",
							},
						},
					},
					Notes: notes,
				})
			}

			kids, err := rt.resolveKids(cmd.Context(), kidFlag, false)
			if err != nil {
				return err
			}

			var results []procare.DailyActivity
			wantedTypes := parseTypeSet(typeFilter)
			for _, k := range kids {
				acts, aerr := c.DailyActivities(cmd.Context(), k, dateFrom, dateTo, includeRaw)
				if aerr != nil {
					return aerr
				}
				for _, a := range acts {
					if len(wantedTypes) > 0 && !matchesActivityType(a.ActivityType, wantedTypes) {
						continue
					}
					results = append(results, a)
				}
			}
			if results == nil {
				results = []procare.DailyActivity{}
			}

			if rt.jsonOut {
				return rt.writeJSON(results)
			}
			for _, a := range results {
				desc := summarizeActivity(a)
				_, _ = fmt.Fprintf(rt.stdout, "%s\t%s\t%s\t%s\n", a.ActivityTime, a.KidName, a.ActivityType, desc)
			}
			rt.warnf("%d activity record(s) from %s to %s", len(results), dateFrom, dateTo)
			return nil
		},
	}

	cmd.Flags().StringVar(&dateSpec, "date", "", "Specific day (today, yesterday, or YYYY-MM-DD)")
	cmd.Flags().StringVar(&fromSpec, "from", "", "Start date (YYYY-MM-DD, requires --to)")
	cmd.Flags().StringVar(&toSpec, "to", "", "End date (YYYY-MM-DD, requires --from)")
	cmd.Flags().IntVar(&days, "days", 7, "Number of days ending today")
	cmd.Flags().StringVar(&kidFlag, "kid", "", "Filter by child ID, name, or \"all\"")
	cmd.Flags().StringVar(&typeFilter, "type", "", "Comma-separated activity types (e.g. meal,note,photo,video,sign_in,nap)")
	cmd.Flags().BoolVar(&includeRaw, "raw", false, "Include verbatim API JSON in each record's raw field")
	return cmd
}

func parseTypeSet(raw string) map[string]bool {
	set := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p != "" {
			set[p] = true
		}
	}
	return set
}

func matchesActivityType(activityType string, wanted map[string]bool) bool {
	at := strings.ToLower(activityType)
	if wanted[at] {
		return true
	}
	trimmed := strings.TrimSuffix(at, "_activity")
	return wanted[trimmed]
}

func summarizeActivity(a procare.DailyActivity) string {
	var parts []string
	if desc, ok := a.Data["desc"].(string); ok && desc != "" {
		parts = append(parts, desc)
	}
	if item, ok := a.Data["item"].(string); ok && item != "" {
		parts = append(parts, item)
	}
	if a.Comment != nil && strings.TrimSpace(*a.Comment) != "" {
		parts = append(parts, strings.TrimSpace(*a.Comment))
	}
	if a.Activiable != nil {
		if capStr, ok := a.Activiable["caption"].(string); ok && capStr != "" {
			parts = append(parts, capStr)
		}
	}
	return strings.Join(parts, " — ")
}

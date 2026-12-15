package cli

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/procare"
)

func newSigninsCmd(rt *runtimeEnv) *cobra.Command {
	var (
		dateSpec string
		fromSpec string
		toSpec   string
		days     int
		kidFlag  string
	)

	cmd := &cobra.Command{
		Use:   "signins",
		Short: "Fetch attendance check-in/out logs and hours-attended stats",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dateFrom, dateTo, err := rt.parseDateWindow(dateSpec, fromSpec, toSpec, days, 14)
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
				return rt.emitDryRun(procare.DryRunPlan{
					Command: "signins",
					Requests: []procare.PlannedRequest{
						{Method: http.MethodGet, URL: base + "/api/web/parent/kids"},
						{
							Method: http.MethodGet,
							URL:    base + "/api/web/parent/kids/signins",
							Query: map[string]string{
								"kid_id": kidLabel,
								"from":   dateFrom,
								"to":     dateTo,
							},
						},
					},
				})
			}

			kids, err := rt.resolveKids(cmd.Context(), kidFlag, false)
			if err != nil {
				return err
			}

			results := make([]procare.SigninsResult, 0, len(kids))
			for _, k := range kids {
				res, serr := c.Signins(cmd.Context(), k, dateFrom, dateTo)
				if serr != nil {
					return serr
				}
				results = append(results, res)
			}

			if rt.jsonOut {
				return rt.writeJSON(results)
			}
			for _, r := range results {
				_, _ = fmt.Fprintf(rt.stdout, "%s — %d day(s), %.2f hr(s)\n", r.KidName, r.Stats.DaysAttended, r.Stats.HoursAttended)
				for _, s := range r.Signins {
					out := "(still signed in)"
					if s.SignOutTime != nil && *s.SignOutTime != "" {
						out = *s.SignOutTime
					}
					_, _ = fmt.Fprintf(rt.stdout, "  IN %s  OUT %s  (in: %s)\n", s.SignInTime, out, s.SignedInBy)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&dateSpec, "date", "", "Specific day (today, yesterday, or YYYY-MM-DD)")
	cmd.Flags().StringVar(&fromSpec, "from", "", "Start date (YYYY-MM-DD, requires --to)")
	cmd.Flags().StringVar(&toSpec, "to", "", "End date (YYYY-MM-DD, requires --from)")
	cmd.Flags().IntVar(&days, "days", 14, "Number of days ending today")
	cmd.Flags().StringVar(&kidFlag, "kid", "", "Filter by child ID, name, or \"all\"")
	return cmd
}

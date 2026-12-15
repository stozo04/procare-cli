package cli

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/procare"
)

func newKidsCmd(rt *runtimeEnv) *cobra.Command {
	var detail bool
	cmd := &cobra.Command{
		Use:   "kids",
		Short: "List children associated with this ProCare parent account",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := rt.ensureClient()
			if err != nil {
				return err
			}
			if rt.dryRun {
				reqs := []procare.PlannedRequest{
					{
						Method: http.MethodGet,
						URL:    c.ResolvedBaseURL() + "/api/web/parent/kids",
					},
				}
				if detail {
					reqs = append(reqs, procare.PlannedRequest{
						Method: http.MethodGet,
						URL:    c.ResolvedBaseURL() + "/api/web/parent/kids/<kid_id>",
					})
				}
				return rt.emitDryRun(procare.DryRunPlan{
					Command:  "kids",
					Requests: reqs,
				})
			}

			kids, err := c.Kids(cmd.Context())
			if err != nil {
				return err
			}
			if detail {
				detailed := make([]procare.Kid, 0, len(kids))
				for _, k := range kids {
					full, derr := c.KidDetail(cmd.Context(), k.ID)
					if derr != nil {
						return derr
					}
					detailed = append(detailed, full)
				}
				kids = detailed
			}
			if rt.jsonOut {
				return rt.writeJSON(kids)
			}
			if len(kids) == 0 {
				_, _ = fmt.Fprintln(rt.stdout, "No children found.")
				return nil
			}
			for _, k := range kids {
				status := "signed out"
				if k.IsSignedIn {
					status = "signed in"
				}
				_, _ = fmt.Fprintf(rt.stdout, "%s\t%s\t(%s)\n", k.ID, k.Name, status)
			}
			rt.warnf("%d child(ren)", len(kids))
			return nil
		},
	}
	cmd.Flags().BoolVar(&detail, "detail", false, "Fetch extended profile detail per child")
	return cmd
}

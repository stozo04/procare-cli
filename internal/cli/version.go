package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/procare"
	"github.com/stozo04/procare-cli/internal/version"
)

func newVersionCmd(rt *runtimeEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print procare-cli build metadata",
		RunE: func(_ *cobra.Command, _ []string) error {
			if rt.dryRun {
				return rt.emitDryRun(procare.DryRunPlan{
					Command:  "version",
					Requests: []procare.PlannedRequest{},
				})
			}
			info := version.Current()
			if rt.jsonOut {
				return rt.writeJSON(info)
			}
			_, _ = fmt.Fprintf(rt.stdout, "procare-cli %s (commit %s, built %s, %s, %s)\n",
				info.Version, info.Commit, info.Date, info.GoVersion, info.Platform)
			return nil
		},
	}
}

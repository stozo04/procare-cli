package cli

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/api"
	"github.com/stozo04/procare-cli/internal/auth"
	"github.com/stozo04/procare-cli/internal/procare"
)

func newLoginCmd(rt *runtimeEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Authenticate as a ProCare parent and cache a session token",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := rt.loadConfig(); err != nil {
				return err
			}
			if rt.dryRun {
				return rt.emitDryRun(procare.DryRunPlan{
					Command: "login",
					Requests: []procare.PlannedRequest{
						{
							Method: http.MethodPost,
							URL:    api.DefaultAuthBaseURL + "/sessions",
							Payload: map[string]interface{}{
								"email":    maskEmail(rt.cfg.Email),
								"password": "****",
								"role":     "carer",
								"platform": "web",
							},
						},
					},
					Notes: []string{
						fmt.Sprintf("credentials_present=%v", rt.cfg.Email != "" && rt.cfg.Password != ""),
						fmt.Sprintf("token_cache_path=%s", rt.cfg.TokenCachePath),
					},
				})
			}

			c, err := rt.ensureClient()
			if err != nil {
				return err
			}
			tok, err := c.Login(cmd.Context())
			if err != nil {
				return err
			}

			if rt.jsonOut {
				return rt.writeJSON(map[string]interface{}{
					"authenticated": true,
					"user_id":       tok.UserID,
					"role":          tok.Role,
					"base_url":      tok.BaseURL,
					"tenancy":       tok.Tenancy,
					"token_cache":   rt.cfg.TokenCachePath,
				})
			}
			_, _ = fmt.Fprintf(rt.stdout, "Authenticated as parent (%s) on %s\n", tok.Role, tok.BaseURL)
			if rt.cfg.TokenCachePath != "" {
				rt.warnf("session token cached at %s (mode 0600)", rt.cfg.TokenCachePath)
			}
			return nil
		},
	}
}

func newLogoutCmd(rt *runtimeEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove the locally cached session token",
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := rt.loadConfig(); err != nil {
				return err
			}
			if rt.dryRun {
				return rt.emitDryRun(procare.DryRunPlan{
					Command:  "logout",
					Requests: []procare.PlannedRequest{},
					Notes:    []string{fmt.Sprintf("would remove cached token at %s", rt.cfg.TokenCachePath)},
				})
			}
			if err := auth.Clear(rt.cfg.TokenCachePath); err != nil {
				return &ConfigError{Err: err}
			}
			if rt.jsonOut {
				return rt.writeJSON(map[string]interface{}{
					"logged_out":  true,
					"token_cache": rt.cfg.TokenCachePath,
				})
			}
			_, _ = fmt.Fprintln(rt.stdout, "Cached session token removed.")
			return nil
		},
	}
}

func maskEmail(email string) string {
	if email == "" {
		return "<unset>"
	}
	return "<configured>"
}

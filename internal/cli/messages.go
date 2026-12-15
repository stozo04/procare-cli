package cli

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stozo04/procare-cli/internal/api"
	"github.com/stozo04/procare-cli/internal/procare"
)

func newMessagesCmd(rt *runtimeEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "messages",
		Short: "Read classroom chats, school/front-office messages, and send gated replies",
	}
	cmd.AddCommand(
		newMessagesListCmd(rt),
		newMessagesThreadCmd(rt),
		newMessagesSendCmd(rt),
	)
	return cmd
}

func newMessagesListCmd(rt *runtimeEnv) *cobra.Command {
	var (
		kidFlag    string
		channel    string
		unreadOnly bool
		page       int
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List 2-way classroom conversations and school/front-office messages",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ch := strings.ToLower(strings.TrimSpace(channel))
			switch ch {
			case "", "all", "conversations", "school", "admin":
			default:
				return usageErrorf("invalid --channel %q (expected all, conversations, school, or admin)", channel)
			}
			c, err := rt.ensureClient()
			if err != nil {
				return err
			}
			if rt.dryRun {
				base := c.ResolvedBaseURL()
				reqs := []procare.PlannedRequest{}
				if ch == "" || ch == "all" || ch == "conversations" {
					reqs = append(reqs, procare.PlannedRequest{
						Method: http.MethodGet,
						URL:    base + "/api/web/parent/conversations",
					})
				}
				if ch == "" || ch == "all" || ch == "school" || ch == "admin" {
					reqs = append(reqs, procare.PlannedRequest{
						Method: http.MethodGet,
						URL:    base + "/api/web/parent/messages",
						Query:  map[string]string{"page": fmt.Sprintf("%d", page)},
					})
				}
				return rt.emitDryRun(procare.DryRunPlan{
					Command:  "messages list",
					Requests: reqs,
				})
			}

			var kidID string
			if strings.TrimSpace(kidFlag) != "" && !strings.EqualFold(kidFlag, "all") {
				kids, kerr := rt.resolveKids(cmd.Context(), kidFlag, true)
				if kerr != nil {
					return kerr
				}
				kidID = kids[0].ID
			}

			summary := procare.MessagesSummary{
				Conversations:  []procare.ConversationMessage{},
				SchoolMessages: []procare.SchoolMessage{},
			}

			if ch == "" || ch == "all" || ch == "conversations" {
				convs, cerr := c.Conversations(cmd.Context(), kidID)
				if cerr != nil {
					return cerr
				}
				for _, m := range convs {
					if unreadOnly && !m.Unread {
						continue
					}
					summary.Conversations = append(summary.Conversations, m)
				}
			}

			if ch == "" || ch == "all" || ch == "school" || ch == "admin" {
				msgs, _, merr := c.SchoolMessages(cmd.Context(), kidID, page)
				if merr != nil {
					return merr
				}
				for _, m := range msgs {
					if ch == "admin" && m.MessageType != "parent_admin_com" {
						continue
					}
					summary.SchoolMessages = append(summary.SchoolMessages, m)
				}
			}

			if rt.jsonOut {
				return rt.writeJSON(summary)
			}
			if len(summary.Conversations) > 0 {
				_, _ = fmt.Fprintln(rt.stdout, "=== Classroom Conversations ===")
				for _, m := range summary.Conversations {
					flag := ""
					if m.Unread {
						flag = " [UNREAD]"
					}
					_, _ = fmt.Fprintf(rt.stdout, "%s  %s (%s)%s: %s\n", m.PostedAt, m.KidName, m.SenderType, flag, truncateOneLine(m.Text, 120))
				}
			}
			if len(summary.SchoolMessages) > 0 {
				_, _ = fmt.Fprintln(rt.stdout, "=== School & Front-Office Messages ===")
				for _, m := range summary.SchoolMessages {
					_, _ = fmt.Fprintf(rt.stdout, "%s  [%s] %s — %s\n", m.PostedAt, m.MessageType, m.Subject, truncateOneLine(m.Message, 100))
				}
			}
			rt.warnf("%d conversation(s), %d school message(s)", len(summary.Conversations), len(summary.SchoolMessages))
			return nil
		},
	}

	cmd.Flags().StringVar(&kidFlag, "kid", "", "Filter by child ID, name, or \"all\"")
	cmd.Flags().StringVar(&channel, "channel", "all", "Channel filter: all, conversations, school, or admin")
	cmd.Flags().BoolVar(&unreadOnly, "unread", false, "Only show unread classroom conversations")
	cmd.Flags().IntVar(&page, "page", 1, "Page number for school messages")
	return cmd
}

func newMessagesThreadCmd(rt *runtimeEnv) *cobra.Command {
	var (
		kidFlag  string
		page     int
		allPages bool
	)

	cmd := &cobra.Command{
		Use:   "thread",
		Short: "Read the 2-way classroom teacher conversation history for a child",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := rt.ensureClient()
			if err != nil {
				return err
			}
			if rt.dryRun {
				kidLabel := "<resolved_kid_id>"
				if strings.TrimSpace(kidFlag) != "" {
					kidLabel = kidFlag
				}
				return rt.emitDryRun(procare.DryRunPlan{
					Command: "messages thread",
					Requests: []procare.PlannedRequest{
						{Method: http.MethodGet, URL: c.ResolvedBaseURL() + "/api/web/parent/kids"},
						{
							Method: http.MethodGet,
							URL:    c.ResolvedBaseURL() + "/api/web/parent/conversation",
							Query: map[string]string{
								"kid_id": kidLabel,
								"page":   fmt.Sprintf("%d", page),
							},
						},
					},
					Notes: []string{fmt.Sprintf("all_pages=%v", allPages)},
				})
			}

			kids, err := rt.resolveKids(cmd.Context(), kidFlag, true)
			if err != nil {
				return err
			}
			msgs, err := c.ConversationThread(cmd.Context(), kids[0], page, allPages)
			if err != nil {
				return err
			}
			if rt.jsonOut {
				return rt.writeJSON(msgs)
			}
			for _, m := range msgs {
				sender := m.SenderType
				if m.Sender != nil && m.Sender.Name != "" {
					sender = fmt.Sprintf("%s (%s)", m.Sender.Name, m.SenderType)
				}
				_, _ = fmt.Fprintf(rt.stdout, "%s  %s: %s\n", m.PostedAt, sender, m.Text)
			}
			rt.warnf("%d message(s) in classroom thread for %s", len(msgs), kids[0].Name)
			return nil
		},
	}

	cmd.Flags().StringVar(&kidFlag, "kid", "", "Child ID or name (auto-selected when account has one child)")
	cmd.Flags().IntVar(&page, "page", 1, "Starting page number")
	cmd.Flags().BoolVar(&allPages, "all-pages", false, "Fetch all pages of conversation history")
	return cmd
}

func newMessagesSendCmd(rt *runtimeEnv) *cobra.Command {
	var (
		kidFlag string
		channel string
		subject string
		body    string
	)

	cmd := &cobra.Command{
		Use:   "send",
		Short: "Send a message to classroom teachers or front-office admin (gated by allow_send)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(body) == "" {
				return usageErrorf("--body <text> is required")
			}
			c, err := rt.ensureClient()
			if err != nil {
				return err
			}

			if rt.dryRun {
				kidLabel := "<resolved_kid_id>"
				if strings.TrimSpace(kidFlag) != "" {
					kidLabel = kidFlag
				}
				path, payload, perr := api.SendMessagePayload(channel, kidLabel, subject, body)
				if perr != nil {
					return usageErrorf("%v", perr)
				}
				allowSend := rt.cfg.AllowSend
				notes := []string{"dry-run preview: zero messages were sent"}
				if !allowSend {
					notes = append(notes, "allow_send is currently false — live send would be blocked with exit 78 until PROCARE_ALLOW_SEND=true or trusted config enables allow_send")
				}
				return rt.emitDryRun(procare.DryRunPlan{
					Command:          "messages send",
					Gated:            true,
					AllowSendEnabled: &allowSend,
					Requests: []procare.PlannedRequest{
						{
							Method:  http.MethodPost,
							URL:     c.ResolvedBaseURL() + path,
							Payload: payload,
						},
					},
					Notes: notes,
				})
			}

			// Enforce outbound messaging gate before ANY network call.
			if err := rt.cfg.RequireSendAllowed(); err != nil {
				return &ConfigError{Err: err}
			}
			if _, _, err := api.SendMessagePayload(channel, "validate", subject, body); err != nil {
				return usageErrorf("%v", err)
			}

			kids, err := rt.resolveKids(cmd.Context(), kidFlag, true)
			if err != nil {
				return err
			}

			resp, err := c.SendMessage(cmd.Context(), channel, kids[0].ID, subject, body)
			if err != nil {
				return err
			}
			if rt.jsonOut {
				return rt.writeJSON(map[string]interface{}{
					"sent":     true,
					"channel":  channel,
					"kid_id":   kids[0].ID,
					"kid_name": kids[0].Name,
					"response": resp,
				})
			}
			_, _ = fmt.Fprintf(rt.stdout, "Message sent via %s for %s.\n", channel, kids[0].Name)
			return nil
		},
	}

	cmd.Flags().StringVar(&kidFlag, "kid", "", "Child ID or name (required when account has multiple children)")
	cmd.Flags().StringVar(&channel, "channel", "conversation", "Target channel: conversation (classroom/teachers) or admin (front office)")
	cmd.Flags().StringVar(&subject, "subject", "", "Optional subject (used for admin channel)")
	cmd.Flags().StringVar(&body, "body", "", "Message text to send (required)")
	return cmd
}

func truncateOneLine(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

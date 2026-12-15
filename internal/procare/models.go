// Package procare defines the JSON domain models emitted by procare-cli.
package procare

import "encoding/json"

// Kid represents a child associated with the authenticated parent account.
type Kid struct {
	ID                 string                 `json:"id"`
	FirstName          string                 `json:"first_name"`
	LastName           string                 `json:"last_name"`
	Name               string                 `json:"name"`
	ProfilePicURL      string                 `json:"profile_pic_url,omitempty"`
	Initials           string                 `json:"initials,omitempty"`
	Color              string                 `json:"color,omitempty"`
	CurrentSectionID   string                 `json:"current_section_id,omitempty"`
	SignedInSectionID  string                 `json:"signed_in_section_id,omitempty"`
	RegistrationStatus string                 `json:"registration_status,omitempty"`
	IsSignedIn         bool                   `json:"is_signed_in"`
	DOB                string                 `json:"dob,omitempty"`
	FamilyID           string                 `json:"family_id,omitempty"`
	MealProgramType    string                 `json:"meal_program_type,omitempty"`
	TimeSchedule       map[string]interface{} `json:"time_schedule,omitempty"`
	Allergy            string                 `json:"allergy,omitempty"`
	DietRestriction    string                 `json:"diet_restriction,omitempty"`
	Medications        string                 `json:"medications,omitempty"`
	Note               string                 `json:"note,omitempty"`
	CreatedAt          string                 `json:"created_at,omitempty"`
}

// DailyActivity is one entry from /api/web/parent/daily_activities.
type DailyActivity struct {
	ID               string                 `json:"id"`
	KidID            string                 `json:"kid_id,omitempty"`
	KidName          string                 `json:"kid_name,omitempty"`
	ActivityTime     string                 `json:"activity_time"`
	ActivityDate     string                 `json:"activity_date"`
	ActivityType     string                 `json:"activity_type"`
	Data             map[string]interface{} `json:"data,omitempty"`
	Comment          *string                `json:"comment,omitempty"`
	Activiable       map[string]interface{} `json:"activiable,omitempty"`
	IsStaffOnly      bool                   `json:"is_staff_only"`
	KidIDs           []string               `json:"kid_ids,omitempty"`
	TeacherID        string                 `json:"teacher_id,omitempty"`
	StaffPresentID   *string                `json:"staff_present_id,omitempty"`
	StaffPresentName *string                `json:"staff_present_name,omitempty"`
	BatchID          string                 `json:"batch_id,omitempty"`
	PhotoURL         *string                `json:"photo_url,omitempty"`
	Raw              json.RawMessage        `json:"raw,omitempty"`
}

// MediaItem represents a photo or video from /parent/photos or /parent/videos.
type MediaItem struct {
	ID           string `json:"id"`
	KidID        string `json:"kid_id,omitempty"`
	KidName      string `json:"kid_name,omitempty"`
	Kind         string `json:"kind"` // "photo" or "video"
	Date         string `json:"date"`
	CreatedAt    string `json:"created_at"`
	Caption      string `json:"caption"`
	IsVideo      bool   `json:"is_video"`
	IsActive     bool   `json:"is_active"`
	IsSent       bool   `json:"is_sent"`
	MainURL      string `json:"main_url,omitempty"`
	MediumURL    string `json:"medium_url,omitempty"`
	ThumbURL     string `json:"thumb_url,omitempty"`
	VideoFileURL string `json:"video_file_url,omitempty"`
	DownloadURL  string `json:"download_url"`
}

// DownloadResult describes a single locally saved media file for DB handoff.
type DownloadResult struct {
	ID          string `json:"id"`
	KidID       string `json:"kid_id,omitempty"`
	KidName     string `json:"kid_name,omitempty"`
	Kind        string `json:"kind"`
	Date        string `json:"date"`
	CreatedAt   string `json:"created_at"`
	Caption     string `json:"caption"`
	SourceURL   string `json:"source_url"`
	LocalPath   string `json:"local_path"`
	ContentType string `json:"content_type,omitempty"`
	Bytes       int64  `json:"bytes"`
	SHA256      string `json:"sha256,omitempty"`
	Status      string `json:"status"` // "downloaded", "skipped_existing", "planned"
}

// SigninRecord is a single check-in/out entry from /parent/kids/signins.
type SigninRecord struct {
	ID              string   `json:"id"`
	KidID           string   `json:"kid_id,omitempty"`
	KidName         string   `json:"kid_name,omitempty"`
	SignInTime      string   `json:"sign_in_time"`
	SignOutTime     *string  `json:"sign_out_time"`
	HoursAttended   *float64 `json:"hours_attended"`
	SectionID       string   `json:"section_id,omitempty"`
	Note            *string  `json:"note,omitempty"`
	SignInSource    string   `json:"sign_in_source,omitempty"`
	SignOutSource   string   `json:"sign_out_source,omitempty"`
	SignedInBy      string   `json:"signed_in_by,omitempty"`
	SignedInByType  string   `json:"signed_in_by_type,omitempty"`
	SignedOutBy     string   `json:"signed_out_by,omitempty"`
	SignedOutByType string   `json:"signed_out_by_type,omitempty"`
}

// SigninStats summarizes attendance over a queried range.
type SigninStats struct {
	DaysAttended    int     `json:"days_attended"`
	HoursAttended   float64 `json:"hours_attended"`
	NoSignoutsCount int     `json:"no_signouts_count"`
}

// SigninsResult bundles signins and stats for one or more children.
type SigninsResult struct {
	KidID   string         `json:"kid_id,omitempty"`
	KidName string         `json:"kid_name,omitempty"`
	Signins []SigninRecord `json:"signins"`
	Stats   SigninStats    `json:"stats"`
}

// Sender identifies a message sender (parent, teacher, or admin).
type Sender struct {
	ID            string `json:"id,omitempty"`
	Name          string `json:"name,omitempty"`
	FirstName     string `json:"first_name,omitempty"`
	LastName      string `json:"last_name,omitempty"`
	ProfilePicURL string `json:"profile_pic_url,omitempty"`
}

// SchoolMessage is a broadcast, announcement, or admin message from /parent/messages.
type SchoolMessage struct {
	ID          string                   `json:"id"`
	Message     string                   `json:"message"`
	MessageType string                   `json:"message_type"` // e.g. "general", "parent_admin_com"
	PostedAt    string                   `json:"posted_at"`
	RemindAt    *string                  `json:"remind_at,omitempty"`
	Draft       bool                     `json:"draft"`
	Thread      string                   `json:"thread,omitempty"`
	SisoMessage bool                     `json:"siso_message"`
	Subject     string                   `json:"subject"`
	Sender      *Sender                  `json:"sender,omitempty"`
	Attachments []map[string]interface{} `json:"attachments,omitempty"`
	Kids        []map[string]interface{} `json:"kids,omitempty"`
}

// ConversationMessage is a 2-way classroom chat message from /parent/conversations or /parent/conversation.
type ConversationMessage struct {
	ID               string  `json:"id"`
	KidID            string  `json:"kid_id,omitempty"`
	KidName          string  `json:"kid_name,omitempty"`
	Text             string  `json:"text"`
	PostedAt         string  `json:"posted_at"`
	Unread           bool    `json:"unread"`
	SenderType       string  `json:"sender_type"` // "Carer" or "Teacher"
	UserID           string  `json:"user_id,omitempty"`
	Sender           *Sender `json:"sender,omitempty"`
	RecipientCarerID *string `json:"recipient_carer_id,omitempty"`
	Archived         bool    `json:"archived"`
	Kid              *Kid    `json:"kid,omitempty"`
}

// MessagesSummary combines school/admin messages and 2-way classroom conversations.
type MessagesSummary struct {
	Conversations  []ConversationMessage `json:"conversations"`
	SchoolMessages []SchoolMessage       `json:"school_messages"`
}

// TodayBundle is the one-shot agent payload returned by `procare-cli today --json`.
type TodayBundle struct {
	Date           string                `json:"date"`
	Kids           []Kid                 `json:"kids"`
	Activities     []DailyActivity       `json:"activities"`
	Signins        []SigninsResult       `json:"signins"`
	Photos         []MediaItem           `json:"photos"`
	Videos         []MediaItem           `json:"videos"`
	Conversations  []ConversationMessage `json:"conversations"`
	SchoolMessages []SchoolMessage       `json:"school_messages"`
	Downloads      []DownloadResult      `json:"downloads,omitempty"`
}

// PlannedRequest represents one HTTP request that a command would issue.
type PlannedRequest struct {
	Method  string                 `json:"method"`
	URL     string                 `json:"url"`
	Query   map[string]string      `json:"query,omitempty"`
	Payload map[string]interface{} `json:"payload,omitempty"`
}

// DryRunPlan is emitted by every command when --dry-run --json is specified.
type DryRunPlan struct {
	DryRun           bool             `json:"dry_run"`
	Command          string           `json:"command"`
	Gated            bool             `json:"gated,omitempty"`
	AllowSendEnabled *bool            `json:"allow_send_enabled,omitempty"`
	Requests         []PlannedRequest `json:"requests"`
	OutputDir        string           `json:"output_dir,omitempty"`
	Notes            []string         `json:"notes,omitempty"`
}

# ProCare Connect API Notes

Unofficial documentation of the ProCare Connect parent REST wire format verified against the live web parent portal (`schools.procareconnect.com`). All API calls live in `internal/api` so any upstream change has a single patch point.

## Multi-Tenant Authentication

- Endpoint: `POST https://online-auth.procareconnect.com/sessions`
- Request body:
  ```json
  {
    "email": "parent@example.com",
    "password": "secret",
    "role": "carer",
    "platform": "web"
  }
  ```
- Response (`201 Created`):
  - `auth_token`: Bearer token for subsequent requests (`Authorization: Bearer <auth_token>`).
  - `access_to`: `"regular_requests"` for active sessions; any other value indicates an MFA or verification challenge.
  - `sites[]`: Each site entry includes `base_url` (e.g. `https://api-school.procareconnect.com` or a branded tenancy such as `https://api-school.<tenant>.procareconnect.com`), `web_url`, `tenancy`, and `is_default`.

## Verified Parent Endpoints (`<site.base_url>/api/web/...`)

- `GET /api/web/parent/kids` — lists children, sign-in state, and weekday `time_schedule` (`M`, `T`, `W`, `Th`, `F`).
- `GET /api/web/parent/kids/{id}` — extended child profile (allergies, diet restrictions, carers).
- `GET /api/web/parent/daily_activities` — paginated (`page`, `per_page=30`) with `kid_id`, `filters[daily_activity][date_from]`, `filters[daily_activity][date_to]`. Known `activity_type` values include `meal_activity`, `photo_activity`, `video_activity`, `sign_in_activity`, `sign_out_activity`, `note_activity`, and other school-configured types.
- `GET /api/web/parent/kids/signins` — query `kid_id`, `from`, `to`; returns `signins[]` and `stats` (`days_attended`, `hours_attended`, `no_signouts_count`).
- `GET /api/web/parent/photos` & `GET /api/web/parent/videos` — query `page`, `filters[photo|video][kid_ids][]`, `filters[photo|video][datetime_from]`, `filters[photo|video][datetime_to]`.
- `GET /api/web/parent/conversations` — 2-way classroom conversation inbox summary.
- `GET /api/web/parent/conversation?kid_id=<id>&page=<N>` — full 2-way `Carer` ↔ `Teacher` message thread.
- `GET /api/web/parent/messages?kid_id=<id>&page=<N>` — school announcements (`general`) and front-office messages (`parent_admin_com`).

## Media CDN Quirks

- Signed media URLs are served from `mobile.cdn.procareconnect.com` and `private.cdn.procareconnect.com`.
- Signed URLs do not require `Authorization` headers and often return `Content-Type: application/octet-stream`, so `internal/media` inspects file magic bytes (JPEG, PNG, WebP, GIF, HEIC, MP4, MOV) to choose accurate extensions.

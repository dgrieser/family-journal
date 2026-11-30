# Plan: CoParently feature set and contact campaigns

Status: proposal, nothing implemented yet. Date: 2026-11-30.

## 1. Scope

The plan covers features that CoParently (coparently.de) has and family-journal does not have yet. It contains only
the features selected during the review. It also adds one new feature: **contact campaigns**, for example finding
a diagnostics appointment by calling a list of practices.

### Selected

| Area | Feature |
| --- | --- |
| Sharing | Shared family space, roles per member, public share links |
| Calendar | Calendar with events, holiday import, ICS export and iCal feed |
| Communication | Discussion threads, tone check with AI rewrite, notifications |
| Finances | Expenses with split, receipt OCR, reports and export |
| Documents | Document vault, in-app scanner, child info vault, school timetable (import from image/PDF and from `web-untis-cli` export) |
| Protocols | Handover protocol, private incident log, journal PDF/CSV export, journal ("Log-Buch") extensions with default tags |
| Organisation | Lists and to-dos, dashboard |
| Extras | LLM integration (pattern from `rootle`), GDPR JSON export, currency and timezone per family |
| New | Contact campaigns with contact book, call queue, attempt protocol, appointments, reminders, PDF/CSV export |

### Not selected

Child accounts, care schedule models (custody plan wizard), chat, settlement workflow, photo gallery, dark mode and
PWA, multiple families per user. The data model must not block them later. For example, membership is a separate
table, so a later change to "many families per user" does not need a schema rewrite.

### Assumptions (change them before implementation if wrong)

1. **No chat.** The tone check runs on discussion threads, comments and journal posts.
2. **Notifications** are an in-app notification list plus email through the existing SMTP sender. Web push is not
   part of this plan.
3. **Settlement is not included.** Finances show who paid what and the computed shares and balance. There is no
   settle, confirm or reject workflow.
4. **Children are persons.** A person gets an `is_child` flag and an optional child profile. In this way, existing
   `@mentions`, filters and post links keep working.
5. **Invited users skip admin approval.** A valid invite token activates the account at registration. Open
   registration without an invite still needs admin approval, as today.
6. **LLM features are off by default.** They stay off until an LLM is configured and a family enables them. Health
   data goes to an external service only after this explicit opt-in per family.
7. **One family per user** in this plan (see "Not selected").

## 2. Current state (relevant parts)

- Backend: Go + Fiber, `handlers -> services -> repositories`, sqlx on MySQL, SQL migrations in `backend/migrations`
  applied in order at startup (`internal/db/migrate.go`).
- Access control: `services.AccessScope{UserID, Role}`. Non-admins see their own rows (`OwnerFilter`). Admins see
  everything. There is no sharing between users.
- Content: posts (journal entries with date and time), comments, attachments (tied to `post_id`), persons, hashtags.
- Email: `internal/email` with a no-op sender when SMTP is not configured.
- Frontend: React 19, Vite, Tailwind 4, Zustand, react-router 7, i18next (de/en), axios. No calendar or PDF library.

## 3. Architecture decisions

| Topic | Decision | Reason |
| --- | --- | --- |
| Tenancy | `families` + `family_members(role)`; every content table gets `family_id` | Sharing and roles need a scope above the user |
| Access check | Replace `OwnerFilter` with `FamilyScope{UserID, FamilyID, MemberRole, SystemRole}` and a permission matrix in one place (`services/permissions.go`) | One place to audit; handlers stay thin |
| Files | New generic `files` table + storage service; attachments, receipts, documents, event files and scans use it | Today attachments only belong to posts |
| PDF | Server side with `github.com/go-pdf/fpdf` and embedded Inter fonts (same as `web-untis-cli`) | Same output everywhere, available through the API |
| CSV | `encoding/csv`, UTF-8 with BOM, `;` separator option for German Excel | Excel opens it directly |
| ICS | `github.com/arran4/golang-ical` (same as `web-untis-cli`) | Known library, already in use in a sibling project |
| Recurrence | RFC 5545 RRULE stored as text, expanded with `github.com/teambition/rrule-go` | Standard; maps directly to ICS export |
| Background jobs | One in-process scheduler goroutine (1-minute tick) with a MySQL `GET_LOCK` so only one instance runs jobs | No new infrastructure |
| LLM | Port `rootle/internal/llm` in reduced form (see section 5.4) | Provider-neutral, structured output, retries, clean "unconfigured" state |
| Calendar UI | `@fullcalendar/react` with the MIT-licensed core, daygrid, timegrid, list and interaction plugins | Month, week, day and list views without custom work |
| Feature flags | `GET /api/v1/features` returns `{llm, smtp, holidays}`; frontend hides features that are off | Optional parts are visible as such |
| Times | Store UTC `DATETIME`; family timezone (IANA) for display, recurrence and reminders | Recurrence and reminders across DST must be correct |

## 4. Data model overview

New tables (columns abbreviated; all have `id`, `created_at`, `updated_at` where useful):

- **families**: `name`, `timezone` (IANA, default `Europe/Berlin`), `currency` (ISO 4217, default `EUR`),
  `country`, `subdivision` (for example `DE-BW`), `llm_enabled` (bool, default false).
- **family_members**: `family_id`, `user_id` (unique), `role` (`owner|parent|caregiver|viewer`),
  `relationship` (free text: mother, father, grandmother, partner, ...), `display_name`.
- **family_invites**: `family_id`, `email`, `role`, `token_hash`, `expires_at`, `accepted_at`, `invited_by`.
- **share_links**: `family_id`, `target_type` (`list` first), `target_id`, `token_hash`, `permission`
  (`read|check`), `expires_at`, `revoked_at`, `created_by`.
- **files**: `family_id`, `owner_type`, `owner_id`, `file_name`, `file_type`, `file_size`, `storage_path`,
  `sha256`, `created_by`.
- **notifications**: `user_id`, `family_id`, `kind`, `title`, `body`, `link`, `read_at`, `emailed_at`.
- **notification_prefs**: `user_id`, `kind`, `in_app` (bool), `email` (bool).
- **child_profiles**: `person_id` (unique, person with `is_child`), birth date, care level and since-date,
  insurance (provider, number), school or kindergarten, class, notes.
- **child_records**: `person_id`, `type` (`diagnosis|medication|allergy|vaccination|size|emergency_contact|doctor`),
  `data` (JSON validated per type), `valid_from`, `valid_to`, `contact_id` (optional link to the contact book).
- **events**, **event_participants**, **event_exceptions**, **event_reminders**, **calendar_feeds**,
  **external_calendars**, **holidays** (section 6).
- **contacts**, **contact_phones**, **contact_emails**, **contact_hours**, **campaigns**, **campaign_entries**,
  **contact_attempts**, **campaign_appointments** (section 7).
- **timetables**, **timetable_lessons** (section 8.3).
- **document_folders**, **documents** (section 8.1).
- **lists**, **list_items**, **list_templates** (section 9.1).
- **handovers**, **handover_items** (section 9.3).
- **incidents** (section 10.2).
- **discussions**, **discussion_messages** (section 10.1).
- **expense_categories**, **expenses**, **expense_shares**, **expense_plans** (section 11).

Changed tables: `posts`, `persons`, `hashtags`, `comments`, `attachments` get `family_id`. `persons` gets
`is_child`. `hashtags` changes its unique key from `name` to `(family_id, name_lower)`. `users` gets `locale`.

### Roles and permissions

| Capability | owner | parent | caregiver | viewer |
| --- | --- | --- | --- | --- |
| Read journal, calendar, lists, timetable | yes | yes | yes | yes |
| Write journal, events, lists, handovers | yes | yes | yes | no |
| Child info vault | read/write | read/write | read (emergency data and medication only) | no |
| Documents, parent-only folders | yes | yes | no | no |
| Documents, other folders | yes | yes | read | read |
| Finances | yes | yes | no | no |
| Contacts and campaigns | yes | yes | yes | read |
| Discussions | yes | yes | if added as participant | no |
| Private incident log | own entries only, for every role; system admins have no access either |
| Members, invites, share links, family settings | yes | invites only | no | no |

The system admin role (`users.role = admin`) keeps user approval and role management. It loses blanket access to
family content. Support access to a family goes through membership. Sensitive health data must not be visible to
every operator.

## 5. Phase 0 and 1: foundation and shared infrastructure

### 5.1 Families, membership, migration (Phase 0)

- Migration `009_families.sql`: create `families` and `family_members`. Create one family per existing user (owner)
  and fill `family_id` on all existing rows from `user_id` / `created_by_user_id`. Then make `family_id NOT NULL`
  and add indexes `(family_id, date)` on posts.
- Replace `OwnerFilter` in all repositories with `family_id = ?`. Keep `user_id` as the author.
- Invite flow: `POST /family/invites` (sends email with link) -> `GET /invites/:token` (shows family name and role)
  -> register or log in -> `POST /invites/:token/accept`. Tokens are random 32 bytes, stored as SHA-256, valid for
  7 days, used only once.
- Endpoints: `GET/PUT /family` (name, timezone, currency, country, subdivision, llm_enabled),
  `GET /family/members`, `PATCH /family/members/:id` (role, relationship), `DELETE /family/members/:id`
  (the last owner cannot leave or be removed).
- Frontend: "Family" settings page (members, invites, settings). Store `family` and `memberRole` in the auth store.
  `can(capability)` helper reads the permission matrix from `GET /auth/profile`.

### 5.2 Journal ("Log-Buch") extensions (Phase 0)

- Default tags: when a family is created, add editable default hashtags, for example `arzt`, `therapie`,
  `medikation`, `schule`, `kita`, `uebergabe`, `krankheit`, `vorfall`, `termin`, `pflegekasse`, `jugendamt`,
  `entwicklung`. Existing families get them through the migration only if they do not exist yet. The tags are
  ordinary hashtags, so users can rename or delete them.
- Hashtag colors stay as they are (`utils/tagColors.ts`).
- Journal export (see 5.3): `GET /posts/export.pdf` and `GET /posts/export.csv` with the same filters as
  `GET /posts` (dates, hashtags, persons, search). Options: include comments, list attachments, add a header block
  (child, period, author) and a signature line.

### 5.3 Exports: PDF and CSV (Phase 1)

- Package `internal/export`: `pdf.go` (fpdf setup, embedded Inter Regular/Bold, page header and footer with page
  "x / y", table helper with line wrap and repeated table head, signature block), `csv.go` (writer with BOM and
  separator option).
- Every export takes the family timezone and the user locale (de/en labels from a small Go message table).
- Each feature has a small builder that maps its rows to the table helper: journal, campaigns, finances,
  incidents, discussions.

### 5.4 LLM integration (Phase 1)

Port from `~/workspace/dgrieser/rootle/internal/llm` into `backend/internal/llm`:

- Copy and adapt: `types.go`, `structured.go`, `jsonx.go`, `retry.go`, `redact.go`, `openai/openai.go`,
  `openai/presets.go`, `anthropic/anthropic.go`, `mock/mock.go`, `factory/factory.go`, and `internal/retryafter`.
- Reduce `router.go` to two roles: `default` (text tasks) and `vision` (OCR and timetable import; it falls back to
  `default` if the model supports images). Keep `Unconfigured(why)` and `Configured()`.
- Replace `diagnostic.Emit` with `log/slog`.
- **Extend `Message` with content parts** (text, image, PDF document). Neither rootle nor nickpit supports this
  yet. OpenAI-compatible: `image_url` with a data URI. Anthropic: image and document blocks.
- Prompt templates: `//go:embed prompts/*.tmpl` with a `RenderPrompt` helper, as in
  `nickpit/internal/llm/prompt.go`.
- Configuration through environment variables, in the style of the existing `config.Load()`:
  `LLM_PROVIDER` (`openai|anthropic|mock`), `LLM_BASE_URL`, `LLM_API_KEY`, `LLM_MODEL`, `LLM_VISION_MODEL`,
  `LLM_TIMEOUT_SECONDS`, `LLM_REASONING_EFFORT`. Auto-detection of `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` as in
  rootle `factory.Detect`.
- Service `services/ai_service.go` with typed methods, each one using `llm.JSON[T]` and a validator:
  - `CheckTone(text, locale) -> {level: ok|tense|hostile, reasons[], suggestion}`
  - `Factualize(incidentText, locale) -> {protocol, facts[], omitted_judgements[]}`
  - `ReadReceipt(file) -> {merchant, date, total, currency, category_guess}`
  - `ReadTimetable(file) -> {lessons[]}` (8.3)
  - `ParseContactList(text) -> {contacts[]}` (7.6, optional helper)
- Guard: every call checks `families.llm_enabled` and the router state. Each call is logged with token usage
  (no content) for later cost review. Per-family rate limit (for example 60 calls per hour).
- Tests use the mock provider.

### 5.5 Files (Phase 1)

- `files` table + `FileService` (save, open, delete, size and MIME checks from existing config). The existing
  `attachments` stay for posts in this plan. A later migration can move them into `files`.
- Downloads check the permission of the owning object (`owner_type`, `owner_id`) through the permission matrix.

### 5.6 Scheduler and notifications (Phase 1)

- `internal/scheduler`: tick every minute, take `GET_LOCK('fj_scheduler', 0)`, run registered jobs. Each job is
  idempotent and records `last_run`.
- Jobs: event reminders, handover reminders, campaign follow-ups, to-do due reminders, external calendar refresh,
  holiday refresh (weekly), recurring expense generation (daily).
- `NotificationService.Notify(userIDs, kind, title, body, link)`: writes `notifications`, sends email if the user's
  preference for that kind allows it and SMTP is configured. Daily digest option per user.
- Endpoints: `GET /notifications`, `POST /notifications/:id/read`, `POST /notifications/read-all`,
  `GET/PUT /notification-prefs`.
- Frontend: bell icon with unread count in `Layout` (polling every 60 s), notification list, preference page in
  Profile.

### 5.7 Public share links (Phase 1)

- Create, list and revoke in the UI of the shared object. The token appears once in the generated URL
  (`/s/:token`). Only the hash is stored.
- Public API `GET /api/v1/public/share/:token` and `POST /api/v1/public/share/:token/items/:id/check` (only if
  `permission = check`). These routes are outside `RequireAuth`, have a stricter rate limit and return only the
  fields of the shared object (no user emails).
- Frontend: a public route `/s/:token` without the app layout.

### 5.8 Family currency, timezone and GDPR export (Phase 1)

- Currency and timezone are in `families` (5.1). The frontend formats with `Intl.NumberFormat` /
  `Intl.DateTimeFormat` using these values.
- `GET /auth/export` streams a ZIP: `data.json` with all rows the user authored or that belong to the user
  (profile, family membership, posts, comments, incidents, attempts, expenses, notifications), plus the files the
  user uploaded. Rate limit: one export per hour.

## 6. Phase 2: calendar

### 6.1 Events

- `events`: `family_id`, `title`, `description`, `location`, `contact_id` (optional), `starts_at`, `ends_at`,
  `all_day`, `rrule`, `category`, `color`, `visibility` (`family|private`), `source`
  (`manual|holiday|campaign|timetable|external`), `source_ref`, `created_by`, `updated_by`.
- `event_participants`: `event_id`, `person_id` (children and others) or `user_id` (members).
- `event_exceptions`: `event_id`, `original_start`, `cancelled` or override fields (single occurrence edits:
  "only this", "this and following", "all").
- Confirmation requests: `event_confirmations(event_id, user_id, status pending|accepted|declined, comment)`.
  The creator can ask other parents to confirm. A pending marker shows until they answer. Decisions create a
  notification.
- Reminders: `event_reminders(event_id, user_id, minutes_before)`. The scheduler expands occurrences in a window
  and sends due reminders once (`event_reminder_log`).
- Attachments through `files` (`owner_type = event`).
- API: `GET /events?from&to&persons&categories` returns expanded occurrences (the server expands RRULE in the
  family timezone), `POST/PUT/DELETE /events/:id` with `scope=this|following|all` for series, `POST
  /events/:id/confirmations`, `PUT /events/:id/confirmations/me`.
- Frontend: `Calendar` page with FullCalendar (month, week, day, list), create by click on a slot, drag to move,
  event dialog with series editor (daily, weekly on days, every N weeks, monthly, yearly, end date or count).

### 6.2 Holidays

- Source: OpenHolidays API (`openholidaysapi.org`): public and school holidays for DE, AT, CH and other countries
  by subdivision. Store results in `holidays(country, subdivision, type public|school, name, start_date,
  end_date, fetched_at)`. A weekly job refreshes the current and the next year.
- Family settings choose country and subdivision. The calendar shows holidays as background events with a toggle.
- Religious holidays outside the public calendar (Jewish, Muslim) are not in this source. They are out of scope
  unless a source is chosen later.
- If the API cannot be reached, show the cached data and log a warning. `features.holidays` is false when there
  is no data.

### 6.3 ICS export, feed and import

- One-time export: `GET /events/export.ics?from&to&...` (series as RRULE + EXDATE).
- Subscription feed: `calendar_feeds(user_id, token_hash, filter JSON: persons, categories, include_private)`.
  Public route `GET /ical/:token.ics`, no session. The user can rotate or delete the token. Private events
  only appear in the feed of their owner.
- Import external calendars: `external_calendars(family_id, user_id, url, name, color, visibility, last_sync,
  etag)`. The job fetches every 30 minutes and upserts events with `source = external` (read-only in the app).
  Only `https`. Block private IP ranges (SSRF), limit size (5 MB) and timeout (10 s).
- Upload of a single `.ics` file creates normal events.

## 7. Phase 3: contacts and contact campaigns

Goal: research a list of practices, call them one after the other, record each attempt, always know who to call
next, and export a contact protocol (for example as proof for the health insurance appointment service or for
cost reimbursement under § 13 (3) SGB V).

### 7.1 Contact book

- `contacts`: `family_id`, `kind` (`practice|doctor|clinic|therapist|authority|school|other`), `name`,
  `organization`, `specialty`, `website`, `street`, `postal_code`, `city`, `country`, `notes`, `created_by`.
- `contact_phones(contact_id, label, number, is_primary)`, `contact_emails(contact_id, label, email)`.
- `contact_hours(contact_id, kind phone|opening, weekday 1-7, opens, closes, note)`. Example: "phone hours Mo-Fr
  08:00-10:00".
- Contacts are reused in campaigns, child records (doctors, emergency contacts) and events (location).
- API: `GET /contacts?search&kind`, `POST/PUT/DELETE /contacts/:id`, `POST /contacts/import` (CSV, see 7.6).
- Frontend: "Contacts" page with search, kind filter, detail with phones (`tel:`), emails (`mailto:`), website,
  address (link to a map search), hours, and "used in campaigns".

### 7.2 Campaigns

- `campaigns`: `family_id`, `title` (for example "ADHD diagnostics for Lena"), `goal`, `person_id` (child,
  optional), `status` (`active|paused|done|cancelled`), `followup_days_email` (default 5), `started_at`,
  `closed_at`, `result_note`, `created_by`.
- `campaign_entries`: `campaign_id`, `contact_id` (unique per campaign), `status`, `priority` (1-3),
  `next_action_at`, `waitlist_position`, `waitlist_estimate`, `note`, `sort_order`.
- Entry status values:

  | Status | Meaning | In the queue |
  | --- | --- | --- |
  | `open` | Not contacted yet | yes |
  | `no_answer` | Tried, nobody reached | yes |
  | `callback` | Call back on `next_action_at` | from `next_action_at` |
  | `awaiting_reply` | Email, letter or form sent, waiting | after the follow-up date |
  | `waitlist` | On the waiting list | from `next_action_at` (check-in), else no |
  | `appointment` | Appointment received | no |
  | `declined` | No capacity, not taking new patients | no |
  | `not_suitable` | Wrong specialty, age, insurance | no |

- Entries can be added at any time: from the contact book, as a new contact inline, or by import.
- Multiple campaigns run in parallel. The overview shows each campaign with counts per status, the next due
  action and the number of appointments.

### 7.3 Contact attempts (protocol)

- `contact_attempts`: `entry_id`, `occurred_at`, `channel` (`phone|email|letter|fax|web_form|in_person|other`),
  `direction` (`outbound|inbound`), `used_value` (number, address or URL actually used), `outcome`, `spoken_with`,
  `duration_minutes`, `notes`, `new_status`, `next_action_at`, `created_by`.
- Outcome values: `reached`, `no_answer`, `busy`, `voicemail_left`, `line_closed`, `wrong_number`, `sent`,
  `reply_received`, `bounced`.
- Logging an attempt updates the entry status and `next_action_at` in one transaction. Rules for defaults:
  - Phone `no_answer` / `busy` / `line_closed` -> status `no_answer`, next action at the next phone hours window.
  - Email / letter / web form `sent` -> status `awaiting_reply`, next action = now + `followup_days_email`.
  - Inbound `reply_received` -> the user picks the new status.
  The user can override every default in the dialog.
- Attempts can be edited and deleted by their author. Each edit sets `updated_at`, and the PDF shows "edited"
  for changed rows, so the protocol stays honest.

### 7.4 Call queue ("who next")

`GET /campaigns/:id/queue` returns the entries in this order:

1. Due: `next_action_at <= now`, oldest first.
2. Reachable now: status `open` or `no_answer`, and the current time (family timezone) is inside a phone hours
   window. Higher priority first, then fewer attempts, then oldest last attempt.
3. Other `open` entries by priority and `sort_order`.
4. Other `no_answer` entries by fewest attempts and oldest last attempt.
5. Future follow-ups by date (shown, but greyed out).

Entries without hours count as "reachable unknown" and sort after "reachable now". Each item shows "reachable
now", "phone hours today 08:00-10:00" or "next window Tue 08:00".

A cross-campaign view `GET /campaigns/queue` merges groups 1 and 2 of all active campaigns for the dashboard.

### 7.5 Appointments

- Setting an entry to `appointment` opens the appointment form: date, time, duration, location (default: contact
  address), type (first consultation, diagnostics, follow-up), notes.
- The form creates an `events` row (`source = campaign`, participant = campaign child, `contact_id` set) and a
  `campaign_appointments(entry_id, event_id, kind)` link. More appointments per entry are possible.
- If the event is deleted or moved in the calendar, the campaign shows the change (it reads the event through the
  link).
- Option "finish campaign" after an appointment: status `done`, `result_note` filled. Remaining open entries stay
  visible (maybe an earlier slot comes up later).

### 7.6 Fast entry and import

- Mobile-first entry view: large contact card, "Call" button (`tel:` link with the primary number), after the call
  a dialog with outcome buttons, notes, next status and next action date, then "Next contact".
- Email action: `mailto:` link with a template (subject and body from the campaign goal). Opening it logs an
  attempt with `channel = email`, `outcome = sent` after confirmation.
- CSV import (`name;specialty;phone;email;website;street;postal_code;city;hours`) with a preview, duplicate
  detection by phone or website, and "add to campaign".
- Optional with LLM: paste free text (for example a copied search result list); `ParseContactList` returns
  structured contacts for the same preview.

### 7.7 Follow-up reminders

- The scheduler job notifies the campaign members when `next_action_at` is reached (in-app, email per
  preference). One notification per entry and due date.
- Daily summary per user (optional): "3 calls due today, 2 practices reachable from 08:00".

### 7.8 Export (PDF and CSV)

`GET /campaigns/:id/export.pdf` and `GET /campaigns/:id/export.csv` with optional `from`, `to`.

- **Header**: title "Kontaktprotokoll" / "Contact protocol", campaign title and goal, child (name, date of birth if
  set), period of the attempts, author (member display name), date of generation.
- **Chronological log**: one row per attempt: date and time, contact (name, specialty, city), channel, number or
  address used, direction, outcome, person spoken with, notes, resulting status. Appointment rows show the date
  of the appointment.
- **Footer**: totals (contacts, attempts, appointments), place and date line, signature line.
- CSV: the same log columns, one row per attempt.

### 7.9 API summary

```
GET    /campaigns                     list with counts
POST   /campaigns
GET    /campaigns/:id
PUT    /campaigns/:id
DELETE /campaigns/:id
GET    /campaigns/:id/queue
GET    /campaigns/queue               due and reachable across campaigns
POST   /campaigns/:id/entries         {contactId | contact{...}}
PUT    /campaign-entries/:id          status, priority, note, next_action_at
DELETE /campaign-entries/:id
GET    /campaign-entries/:id/attempts
POST   /campaign-entries/:id/attempts
PUT    /contact-attempts/:id
DELETE /contact-attempts/:id
POST   /campaign-entries/:id/appointments
GET    /campaigns/:id/export.pdf
GET    /campaigns/:id/export.csv
```

## 8. Phase 4: child data, documents, timetable

### 8.1 Document vault and scanner

- `document_folders(family_id, parent_id, name, person_id, parents_only)`: on child creation, a root folder per
  child; one family-wide "Parents only" folder (court orders, agreements, contracts). `parents_only` is inherited
  by sub-folders.
- `documents(folder_id, title, category, document_date, file_id, tags, notes, created_by)`. Categories: medical
  report, prescription, school, authority, insurance, court, contract, other.
- "Save to vault" action on post attachments (copies the file reference into a document).
- Search by title, tag, category and date; preview for images and PDFs.
- **Scanner** (frontend): `<input type="file" accept="image/*" capture="environment">` or `getUserMedia`,
  four-corner selection on a canvas with perspective correction (own homography code, no OpenCV), contrast and
  greyscale filter, several pages. The images upload to `POST /documents/scan`; the backend merges them into one
  PDF with fpdf (A4, fit page).

### 8.2 Child info vault

- On the person page, children get tabs: profile, health (diagnoses, medications with dose and schedule,
  allergies, vaccinations), sizes (history with date: height, weight, clothes, shoes), contacts (doctors,
  emergency contacts from the contact book), school and kindergarten, insurance and care level.
- Medication changes and new diagnoses can create a journal post on request (tag `medikation` / `arzt`).
- Emergency sheet PDF per child: emergency contacts, allergies, medications, insurance, doctors.

### 8.3 School timetable

- `timetables(person_id, name, valid_from, valid_to, week_mode none|ab)`;
  `timetable_lessons(timetable_id, weekday, period, starts, ends, subject, subject_long, teacher, room, color,
  week ab_a|ab_b|all)`.
- Manual editor: grid of weekdays and periods, subject colors.
- **Import from `web-untis-cli`**: upload the output of `webuntis tt --regular --days 7 -o json` (or a 2-week range
  for A/B weeks). Parser for the `Timetable` structure (`days[].lessons[]` with `start`, `end`, `subjects`,
  `teachers`, `rooms`, `status`; `timeGrid` for periods). Cancelled lessons (`status` contains `CANCEL` or
  `REMOVED`) are skipped. Lessons are grouped into a weekly pattern by weekday, start time and subject. An ICS file
  from `webuntis tt -o ics` is also accepted (one event per lesson, grouped the same way).
- **Import from image or PDF** (LLM `vision`): `ReadTimetable` returns lessons; the result opens in the editor as a
  preview and is saved only after the user confirms.
- Display: today's lessons on the dashboard and the child page; optional overlay in the calendar (`source =
  timetable`, not stored as events, generated on the fly).

## 9. Phase 5: lists, handovers, dashboard

### 9.1 Lists and to-dos

- `lists(family_id, title, kind packing|shopping|wishlist|todo, visibility family|parents|private, pinned,
  person_id)`; `list_items(list_id, text, quantity, done, done_by, done_at, assignee_user_id, due_at, remind_at,
  sort_order)`; `list_templates` for reusable packing lists.
- URLs in item text become links. Reorder by drag. "Uncheck all" for reuse.
- Assignee gets a notification; due reminders through the scheduler.
- Share link (5.7) for wishlists: guests can see and tick items without an account.
- Sync: refetch on focus and every 15 s on an open list. No websockets.

### 9.2 Dashboard

New start page (the timeline moves to `/journal`). Tiles, each can be hidden per user:

- Next events (7 days) and pending confirmations
- Today's timetable per child
- Campaign queue: due now and reachable now across campaigns
- Open to-dos assigned to me and pinned lists
- Next handover with open checklist items
- Recent journal posts and open discussions
- Unread notifications

### 9.3 Handover protocol

- `handovers(family_id, person_id, from_user_id, to_user_id, scheduled_at, location, event_id, status
  planned|done, sleep, health, medication, homework, mood, notes, done_at)`;
  `handover_items(handover_id, text, direction take|return, checked)`. Items can come from a list template.
- Reminder N hours before (default 3, per user) with time, place and number of open items.
- After "done", the handover is read-only except for notes; it appears in the journal timeline as an entry with tag
  `uebergabe`.

## 10. Phase 6: discussions, tone check, incident log

### 10.1 Discussion threads

- `discussions(family_id, title, topic school|health|holidays|money|other, status open|closed, person_id,
  related_type, related_id, created_by)`; `discussion_participants`; `discussion_messages(discussion_id,
  user_id, text, created_at)`. Messages cannot be edited or deleted (same as CoParently), so the record stays
  complete. Closing needs a short result note.
- Notifications for new messages and status changes.
- PDF/CSV export of a thread.

### 10.2 Tone check and AI rewrite

- Before sending a discussion message, comment or post, the frontend calls `POST /ai/tone` (debounced, only on
  "send"). If the result is `tense` or `hostile`, a dialog shows the reasons and the suggestion with "use
  suggestion", "edit" and "send original".
- Without an LLM, a local keyword and pattern check (de/en word lists: insults, absolute words like "immer" or
  "nie", all caps, many exclamation marks) shows a soft warning without a suggestion.
- The check result is not stored.

### 10.3 Private incident log

- `incidents(user_id, family_id, occurred_at, location, persons (JSON of person ids), category, original_text,
  factual_text, created_at, updated_at)`. Files through `files`. Only the author can read the entries (not other
  members, not system admins).
- "Make factual" calls `Factualize`; the result is saved next to the original; the original always stays.
- Optional voice input through the browser Web Speech API (only where the browser supports it).
- PDF export (selected entries or period) with header, chronological entries (factual text, optional original),
  attachment list and signature line.

## 11. Phase 7: finances

- `expense_categories(family_id, name, color)` with defaults: clothing, school, kindergarten, health, therapy,
  leisure, sports, holidays, mobility, other.
- `expenses(family_id, person_id, category_id, title, amount_cents, currency, spent_on, paid_by_user_id,
  split_mode equal|custom|full_self, notes, receipt_file_id, plan_id, created_by)`;
  `expense_shares(expense_id, user_id, share_basis_points)` (sum = 10000).
- Split keys: default 50/50 between the parents, custom per expense or as default per category (for example
  70/30). `full_self` records a cost for completeness without a share for the other parent.
- `expense_plans` for recurring costs (monthly, every N weeks, yearly); the daily job creates the expenses; no
  bookings in the past at plan creation; deleting a plan asks whether generated expenses stay.
- Receipt OCR: upload or photo -> `ReadReceipt` -> form pre-filled; the user confirms.
- Balance view (read-only, no settlement): per parent, paid vs share for a period.
- Reports: by month, category, child and payer; switch between total and own share. Charts with a small library
  (`recharts`).
- PDF and CSV export of a period with sums by category and child.
- Only `owner` and `parent` have access (permission matrix).

## 12. Order and size

| Phase | Content | Depends on | Rough size |
| --- | --- | --- | --- |
| 0 | Families, roles, invites, data migration, default tags | - | L |
| 1 | Files, PDF/CSV, journal export, scheduler, notifications, LLM, share links, features endpoint, GDPR export | 0 | L |
| 2 | Calendar, holidays, ICS export/feed/import | 1 | L |
| 3 | Contacts and campaigns | 1, 2 (appointments) | L |
| 4 | Child vault, documents, scanner, timetable | 1 (LLM for import) | L |
| 5 | Lists, dashboard, handovers | 2, 3, 4 (dashboard tiles) | M |
| 6 | Discussions, tone check, incident log | 1 | M |
| 7 | Finances | 1 | M |

Phase 3 can start right after phase 1 if appointments create events later: the event link is the last step of the
phase (7.5). This is the fastest way to the campaign feature.

Each phase is one or more pull requests. A phase is done when:

- Migrations run on a copy of the current production schema and on an empty database.
- Backend tests (unit with fake repositories, integration through the Fiber stack as in `backend/tests`) cover
  permissions per role, the main flows and the exports (PDF opens, CSV columns are correct).
- `npm run lint` and `npm run build` pass; all new texts exist in `de.json` and `en.json`.
- The README documents new environment variables and endpoints.
- `codex-review` reports no open findings.

## 13. Risks

- **Migration to families** touches every query. Mitigation: phase 0 alone, with tests per repository for "user A
  cannot see family B".
- **Health data and LLM.** Mitigation: off by default, per-family opt-in with a clear text about which provider
  receives what; no prompt content in logs; local providers (Ollama, vLLM) supported through the OpenAI-compatible
  client.
- **Admins lose content access.** This is intended. It changes current behaviour and needs a note in the release
  text.
- **Public endpoints** (share links, iCal feed): only hashed tokens, revocation, rate limits, minimal fields.
- **External fetches** (holidays, external calendars): SSRF protection, timeouts, size limits, cache on failure.
- **Scope.** The plan is large. The phase order puts the shared base first, so every later feature is smaller.

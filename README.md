# Family Journal

Family Journal is a full-stack application for documenting daily care activities for children with officially recognized care levels. Go/Fiber backend together with React frontend, plus a MySQL database via Docker Compose.

## Features

- **Journal** (Log-Buch): dated entries with #tags, @persons, comments and attachments; editable default tags; PDF/CSV export with filters.
- **Family space**: members with roles (owner, parent, caregiver, viewer), invitations by link or email, family timezone, currency and region.
- **Dashboard**: next events, appointment search queue, today's timetable, tasks, next handover, open discussions.
- **Calendar**: recurring events, exceptions, reminders, confirmation requests, attachments, public and school holidays (OpenHolidays API), ICS export, subscription feeds and external calendar import.
- **Appointment search** (contact campaigns): shared contact book with phone hours, several campaigns in parallel, "call next" queue with reachability, attempt protocol (phone, email, letter, ...), follow-up reminders, appointments into the calendar, CSV/list import, PDF/CSV contact protocol with signature line.
- **Children**: child info vault (health, medication, vaccinations, sizes, doctors, emergency contacts, insurance, care level), emergency sheet PDF.
- **Documents**: folder vault per child and a parents-only area, in-browser scanner with perspective correction, "save attachment to documents".
- **School timetable**: weekly grid with A/B weeks, import from `web-untis-cli` (JSON or ICS) or from a photo/PDF (AI).
- **Lists and tasks**: packing, shopping, wish and to-do lists, templates, assignees, reminders, public share links for wishlists.
- **Handovers**: child status, take/return checklist, reminders, journal entry on completion.
- **Discussions**: structured threads with open/closed status and result, PDF/CSV export, tone check with optional AI rewrite.
- **Private incident log**: only visible to its author, optional AI help for a factual protocol, PDF export.
- **Finances**: expenses with split keys, recurring expenses, receipt recognition (AI), reports, balance, PDF/CSV export.
- **Notifications**: in-app and email per kind; **GDPR export** of your own data.

AI features are optional: they need an LLM configured on the server (see below) and must be enabled per family.

Architecture and conventions for contributors: [`docs/architecture.md`](docs/architecture.md). Feature plan: [`docs/plans/coparently-features-and-contact-campaigns.md`](docs/plans/coparently-features-and-contact-campaigns.md).

## Tech stack

- **Frontend:** React + TypeScript, Vite, TailwindCSS, Zustand, React Router, react-i18next (de/en), served by nginx.
- **Backend:** Go + Fiber with session-based authentication and CSRF protection.
- **Database:** MySQL with migrations.
- **Deployment:** Docker Compose for local development.

## Quick start (Docker)

Create a local env file first:

```bash
cp .env.example .env
```

Then start the stack:

```bash
docker compose up --build
```

If `docker compose` is not available, you can run the containers individually with plain Docker:

The published backend and frontend images do not include MySQL. Run MySQL as a separate container and connect the backend to it over the shared Docker network.

```bash
cp .env.example .env

docker network create familyjournal
docker volume create familyjournal_mysql_data
docker volume create familyjournal_uploads

docker pull ghcr.io/dgrieser/family-journal-backend:latest
docker pull ghcr.io/dgrieser/family-journal-frontend:latest

docker run -d \
  --name familyjournal-mysql \
  --network familyjournal \
  -p 3306:3306 \
  -e MYSQL_ROOT_PASSWORD=change-me \
  -e MYSQL_DATABASE=familyjournal \
  -v familyjournal_mysql_data:/var/lib/mysql \
  mysql:8.3

docker run -d \
  --name familyjournal-backend \
  --network familyjournal \
  -p 8080:8080 \
  -e MYSQL_DSN="root:${MYSQL_ROOT_PASSWORD:-change-me}@tcp(familyjournal-mysql:3306)/familyjournal?parseTime=true" \
  -e SESSION_SECRET='replace-with-long-random-secret' \
  -e COOKIE_SECURE=false \
  -e UPLOAD_DIR=/app/uploads \
  -e MAX_UPLOAD_MB=25 \
  -v familyjournal_uploads:/app/uploads \
  ghcr.io/dgrieser/family-journal-backend:latest

docker run -d \
  --name familyjournal-frontend \
  --network familyjournal \
  -p 3000:80 \
  -e MAX_UPLOAD_MB=25 \
  ghcr.io/dgrieser/family-journal-frontend:latest
```

The startup order matters: start MySQL first, then the backend, then the frontend. The frontend nginx config proxies `/api`, `/uploads`, and `/healthz` to the backend container over the shared Docker network, so the backend container must be reachable there.

Services:

- Frontend: `http://localhost:3000`
- Backend API: `http://localhost:8080/api/v1`
- MySQL: `localhost:3306`

## Environment variables

### Backend

| Variable | Description | Default |
| --- | --- | --- |
| `PORT` | API port | `8080` |
| `MYSQL_DSN` | MySQL connection string | **required** |
| `SESSION_SECRET` | Session secret | **required** |
| `CORS_ALLOW_ORIGINS` | Comma-separated exact origins allowed for cross-origin browser requests | `http://localhost:5173` |
| `COOKIE_SECURE` | Use secure cookies | `false` |
| `UPLOAD_DIR` | Uploads directory | `./uploads` |
| `MAX_UPLOAD_MB` | Maximum upload size | `25` |
| `ALLOWED_UPLOAD_TYPES` | Comma-separated allowed MIME types for all uploads (features such as receipts or documents may narrow it further) | `image/jpeg,image/png,image/webp,image/gif,application/pdf` |
| `DB_MAX_OPEN` | Max open DB connections | `10` |
| `DB_MAX_IDLE` | Max idle DB connections | `5` |
| `DB_MAX_LIFETIME_MINUTES` | Max connection lifetime (minutes) | `5` |
| `RATE_LIMIT_MAX` | Requests allowed per rate-limit window (`<=0` disables limiter) | `200` |
| `RATE_LIMIT_WINDOW_SECONDS` | Rate-limit window in seconds | `60` |
| `TRUSTED_PROXIES` | Comma-separated peer addresses/CIDR ranges (the nginx frontend) whose `X-Real-IP` header identifies the client for rate limits; other peers are keyed by their connection address | loopback and private ranges |
| `ADMIN_EMAIL` | Email of an existing user to promote to admin on startup | *(optional)* |
| `SMTP_HOST` | SMTP server hostname; if unset, no emails are sent | *(optional)* |
| `SMTP_PORT` | SMTP server port | `587` |
| `SMTP_USER` | SMTP authentication username | *(optional)* |
| `SMTP_PASSWORD` | SMTP authentication password | *(optional)* |
| `SMTP_FROM` | Sender address used in outgoing emails | *(optional)* |
| `PUBLIC_BASE_URL` | Browser-facing URL used in invitation, share and calendar feed links | `http://localhost:3000` |
| `SCHEDULER_ENABLED` | Run background jobs (reminders, follow-ups, holidays, recurring expenses, external calendars) | `true` |
| `HOLIDAYS_API_URL` | OpenHolidays API base URL; empty disables holiday import | `https://openholidaysapi.org` |
| `LLM_PROVIDER` | `openai`, `anthropic` or `mock`; empty detects from `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` | *(optional)* |
| `LLM_API_KEY` | API key of the LLM provider | *(optional)* |
| `LLM_BASE_URL` | Base URL for OpenAI-compatible servers (Ollama, vLLM, LiteLLM, ...) | *(optional)* |
| `LLM_MODEL` | Model for text tasks | provider default (Anthropic) |
| `LLM_VISION_MODEL` | Model for images and PDFs (receipts, timetables) | `LLM_MODEL` |
| `LLM_TIMEOUT_SECONDS` | Timeout per LLM request | `120` |
| `LLM_REASONING_EFFORT` | Optional reasoning effort (`low`, `medium`, `high`) | *(optional)* |

### Frontend

The production Docker setup serves the frontend behind nginx and proxies `/api`, `/uploads`, and `/healthz` to the backend container. For local Vite development, the frontend also uses `/api` and `/uploads` proxies (see `frontend/vite.config.ts`).

| Variable | Description | Default |
| --- | --- | --- |
| `BACKEND_UPSTREAM` | Hostname of the backend container/service on the shared network | `familyjournal-backend` |
| `BACKEND_PORT` | Backend port used by nginx upstream proxying | `8080` |
| `MAX_UPLOAD_MB` | nginx upload body-size limit in megabytes; keep this aligned with the backend upload limit | `25` |

The default `BACKEND_UPSTREAM=familyjournal-backend` matches both the documented standalone container name and the Docker Compose service name. Keep `MAX_UPLOAD_MB` aligned between frontend and backend so nginx and the API enforce the same upload limit.

For cross-origin backend access outside Docker, set `CORS_ALLOW_ORIGINS` to the exact browser origins that should be allowed. Because the app uses session cookies, wildcard origins are not appropriate.

## Admin verification and email notifications

New user registrations require admin approval before the account is active. When a user registers:

1. Their account is created in an inactive state.
2. The registering user receives a "pending approval" email (if SMTP is configured).
3. All admin users in the database receive a notification email about the new registration.
4. An admin must activate the account via `PATCH /admin/users/:id/active` with `{ "is_active": true }`.
5. The user receives an "account activated" email once an admin enables their account.

Email sending is entirely optional. Set `SMTP_HOST` to enable it; leave it unset to skip all email delivery silently.

To bootstrap the first admin account, set `ADMIN_EMAIL` to the email of an already-registered user. On startup the backend will promote that user to the `admin` role.

## Database migrations

The backend applies all files in `backend/migrations` in file name order at start-up and records them in `schema_migrations`. Migration `009_families.sql` moves all existing users and content into one shared family (the first admin becomes owner, other admins parents, other users caregivers); owners can change roles on the Family page.

To apply them by hand:

Run migration SQL files against MySQL in order:

```bash
mysql -u root -p familyjournal < backend/migrations/001_init.sql
mysql -u root -p familyjournal < backend/migrations/002_session_store.sql
```

## API overview

The sections below cover the core journal API. Feature endpoints (family, calendar, campaigns, contacts, children, documents, timetables, lists, handovers, finances, discussions, incidents, notifications, share links, exports) are registered in `backend/internal/features/*/register.go`.

All endpoints are namespaced under `/api/v1`.
Error responses are JSON in the form `{ "error": "message" }`.
The API uses session cookies for authentication. For browser or custom clients, send cookies with requests and include the CSRF cookie value from `csrf_` in the `X-CSRF-Token` header for state-changing requests (`POST`, `PUT`, `PATCH`, `DELETE`).
List endpoints for posts and persons support `page` and `pageSize` query params.
`pageSize` defaults to `20` when omitted and is capped at `100`.
`GET /persons` also supports `search` to filter by partial person name matches.
These endpoints return:

```json
{
  "items": [],
  "pagination": {
    "page": 1,
    "pageSize": 20,
    "totalItems": 0,
    "totalPages": 0
  }
}
```

### Auth (`/api/v1/auth`)
- `POST /auth/register`
- `POST /auth/login`
- `POST /auth/logout`
- `GET /auth/profile`
- `PUT /auth/profile` (update email and/or password; password change requires `currentPassword` and `newPassword`)

### Posts
- `GET /posts?date=YYYY-MM-DD&startDate=YYYY-MM-DD&endDate=YYYY-MM-DD&hashtags=tag1,tag2&persons=name1,name2&search=query&page=1&pageSize=20`
- `POST /posts`
- `GET /posts/:id`
- `PUT /posts/:id`
- `DELETE /posts/:id`
- `POST /posts/:id/comments`
- `PUT /comments/:id`
- `DELETE /comments/:id`
- `POST /posts/:id/attachments` (multipart form field `files`, supports multiple files)
- `GET /attachments/:id/download`
- `DELETE /attachments/:id`

Post create/update payload:

```json
{
  "date": "2026-04-13",
  "text": "Daily journal entry text"
}
```

### Persons and hashtags
- `GET /persons?page=1&pageSize=20&search=lena`
- `POST /persons`
- `PUT /persons/:id`
- `DELETE /persons/:id`
- `GET /hashtags`
- `POST /hashtags`
- `PUT /hashtags/:id`
- `DELETE /hashtags/:id`

Person payload:

```json
{
  "name": "Lena",
  "description": "Optional description"
}
```

Hashtag payload:

```json
{
  "name": "therapy"
}
```

### Admin
- `GET /admin/users`
- `PATCH /admin/users/:id/role` with `{ "role": "admin" }` or `{ "role": "user" }`
- `PATCH /admin/users/:id/active` with `{ "is_active": true }` — activating a user triggers an account-activated email to that user

### Other routes
- `GET /healthz`

### Response notes
- Post responses include nested `user`, `hashtags`, `persons`, `comments`, and `attachments` fields.
- Comment responses include a nested `user` object with the author `id` and `email`.
- Person responses include a nested `creator` object.
- Hashtag responses may include a nested `creator` object when creator metadata is available.

## Frontend notes

- The integrated frontend is the Gemini UI implementation, mounted at the root path `/`.
- Browser requests should go through the frontend origin in Docker (`http://localhost:3000`), which forwards API and upload traffic to the backend.

### Access scope
- All content belongs to a family. Members read the family's content according to their role; owners and parents may change items of all members, caregivers only their own, viewers nothing.
- The system admin role only manages user approval and gives no access to family content.
- The full permission matrix is in `backend/internal/services/permissions.go`.

## MySQL schema

See `backend/migrations/001_init.sql` and `backend/migrations/002_session_store.sql` for the full schema, including persistent session storage.

## Tests

Database tests run against MySQL when `FJ_TEST_MYSQL_DSN` is set (each test creates and drops its own database):

```bash
docker run -d --name fj-dev-mysql -p 33306:3306 -e MYSQL_ROOT_PASSWORD=devpass mysql:8.3
cd backend
FJ_TEST_MYSQL_DSN='root:devpass@tcp(127.0.0.1:33306)/?parseTime=true' go test ./...
cd ../frontend && npx tsc -b && npx eslint .
```

Run backend tests:

```bash
cd backend
GOFLAGS=-mod=mod go test ./...
```

The backend test suite now includes both unit-style tests (fake repositories and focused package tests) and app-level integration tests that exercise the production Fiber middleware stack.

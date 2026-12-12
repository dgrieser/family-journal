# Architecture and conventions

This document describes how the backend and frontend are organised and how to add a
feature. The feature plan is in `docs/plans/coparently-features-and-contact-campaigns.md`.

## Backend (Go, Fiber, MySQL)

### Families and access

- Every user belongs to exactly one family (`family_members`, role `owner|parent|caregiver|viewer`).
  A user without a family gets one on first request (`services.ResolveScope`).
- `middleware.RequireAuth` loads the user and the membership and stores a
  `services.AccessScope{UserID, Role, FamilyID, MemberRole, Family, Locale}` in the request.
  Handlers read it with `middleware.Scope(c)`.
- **Every query of family content filters by `family_id = scope.FamilyID`.** IDs from the
  client are never trusted without this filter.
- Permissions: `internal/services/permissions.go` holds the capability matrix per member
  role. Check with `scope.Require(services.CapX)` (returns `services.ErrPermission`) or
  `scope.Can(...)`. Writes on items of other members need `scope.CanEditOthers()`
  (owner/parent); otherwise only the author may change an item.
- The system admin role (`users.role = admin`) only manages user approval. It gives no access
  to family content.

### Packages

| Package | Purpose |
| --- | --- |
| `internal/models`, `repositories`, `services`, `handlers` | Core journal (posts, comments, persons, hashtags), users, families |
| `internal/features/<name>` | One package per feature with its own models, SQL, service and handlers |
| `internal/platform` | `Deps` passed to every feature: DB, config, files, notify, scheduler, share links, LLM, routers |
| `internal/httpx` | Handler helpers: `httpx.Error(err, "context")`, `httpx.ID(c, "id")`, `httpx.Body`, `httpx.QueryDate`, `httpx.Attachment` |
| `internal/files` | Generic file storage (`files` table) with family scoping |
| `internal/export` | PDF (fpdf + Inter) and CSV helpers in the house style |
| `internal/notify` | In-app notifications and email by user preference, idempotent with `DedupeKey` |
| `internal/scheduler` | Background jobs (one-minute tick, MySQL lock, `job_runs`) |
| `internal/sharelinks` | Public token links; features register a `Resolver` per target type |
| `internal/llm` | Provider-neutral LLM client (OpenAI-compatible, Anthropic, mock); see the doc comment in `internal/llm/client.go` |
| `internal/testdb` | Fresh migrated MySQL database per test (`FJ_TEST_MYSQL_DSN`) |

### Adding a feature

1. Migration `backend/migrations/NNN_<name>.sql` (applied in file name order at start-up,
   each file in one transaction). Use `DATETIME` in UTC, `BIGINT` IDs, `family_id` with a
   foreign key to `families(id) ON DELETE CASCADE`, and indexes for the main queries.
2. Package `internal/features/<name>` with `func Register(d *platform.Deps)`:
   - routes on `d.API` (behind authentication) and, for token-based public access only, on
     `d.Public` (`/api/v1/public/...`);
   - jobs with `d.Scheduler.Register(name, interval, fn)`;
   - share link resolvers with `d.Share.RegisterResolver(targetType, resolver)`.
3. Handlers return errors through `httpx.Error` so permission errors become 403, missing
   rows 404, duplicates 409, `httpx.Invalid("...")` 400.
4. AI calls: `client, err := d.AI(scope)` (checks server configuration, family opt-in,
   permission and the hourly budget; map errors with `platform.AIError`), then
   `llm.JSON[T](...)`, then `d.RecordAI(scope, purpose, usage, err)`. Never log prompt content.
5. Exports: `export.NewPDF(...)`, `doc.Meta`, `doc.Table`, `doc.Signature`, `doc.Bytes()`;
   `export.CSV(header, rows, export.Separator(scope.Locale))`; send with `httpx.Attachment`.
6. Tests: unit tests for pure logic; repository and handler tests against MySQL with
   `testdb.New(t)` (skipped without `FJ_TEST_MYSQL_DSN`).

Run the backend tests with a local MySQL:

```bash
docker run -d --name fj-dev-mysql -p 33306:3306 -e MYSQL_ROOT_PASSWORD=devpass mysql:8.3
cd backend
FJ_TEST_MYSQL_DSN='root:devpass@tcp(127.0.0.1:33306)/?parseTime=true' go test ./...
```

## Frontend (React, TypeScript, Tailwind, Zustand, i18next)

- `src/features/<name>/index.tsx` exports a `FeatureModule` (`routes`, `nav`, optional
  `shareViews`). `src/features/registry.ts` collects them; the layout builds the navigation
  from `nav` (filtered by capability) and `App.tsx` mounts `routes` below the app layout.
- Put feature code in `src/features/<name>/` (pages, components, `api.ts`, `types.ts`).
- Translations per feature: `src/locales/{de,en}/<name>.json`, used with
  `useTranslation('<name>')`. Shared words are in the `common` namespace. Every visible
  text exists in German and English.
- UI kit: `src/ui` (`Button`, `Card`, `PageHeader`, `Field`, `Input`, `Select`, `Textarea`,
  `Checkbox`, `Badge`, `Alert`, `Modal`, `Tabs`, `EmptyState`, `Spinner`, `Stat`). Shared
  components: `ConfirmDialog`, `ShareLinksDialog`, `ChildSelect`, `ExportButtons`.
- Helpers: `useAsync` (load data), `downloadFile` (PDF/CSV/ZIP downloads), `format.ts`
  (dates in the family timezone, money in the family currency), `useCan()` (capabilities),
  `useFeatures()` (server feature flags such as `llm_enabled`), `useChildren()`.
- Layout must work at phone width (single column, no horizontal page scroll, touch targets
  of at least 40 px, no hover-only actions).
- Checks: `npx tsc -b` and `npx eslint src` must pass.

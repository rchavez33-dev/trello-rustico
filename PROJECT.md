# Project: Trello Rústico (Go 1.24 + Native ES Modules)

## Architecture
A single-binary, zero-external-dependency Kanban/Trello web application built with **Go 1.24.3 standard library** (`cmd/server`, `internal/*`) and a **zero-bundler Native ES Modules + pure CSS frontend** (`web/`) embedded via `//go:embed`.

### Environment & Hard Constraints
- **Offline sandbox**: Outbound DNS/internet is unavailable (`proxy.golang.org` and npm registry unreachable).
- **Zero third-party Go modules**: `go.mod` (`module trello-rustico`, `go 1.24.3`) MUST contain zero external dependencies. Use Go 1.24 stdlib natively (`net/http` wildcard `ServeMux`, `crypto/pbkdf2`, `os.OpenRoot`, `embed.FS`, `log/slog`, `image/*`).
- **Zero third-party frontend packages / CDNs**: `web/` uses Native ES Modules + pure CSS + offline system fonts + offline Unicode emoji catalog. Frontend tests run natively via installed **Node.js `v22.23.5` `node --test`**.
- **Single-origin serving**: Go serves `/api/*` (JSON/multipart REST API) and `/` (embedded static SPA with explicit MIME types `.js` → `text/javascript; charset=utf-8`, `.css` → `text/css; charset=utf-8`).
- **Atomic crash-safe persistence**: Pure-Go `JSONStore` (`sync.RWMutex` + deep-cloned transactional `Update(fn)` rollback on error + POSIX `os.CreateTemp` → `Sync()` → `Close()` → `os.Rename` → dir `Sync()`) plus `os.OpenRoot` atomic image store under `<data-dir>/uploads/`.
- **Strict UI-vs-Logic separation**:
  - Backend: Acyclic `internal/` modular DAG with unit tests in every package (`go test -race ./...`).
  - Frontend: 3 strict layers — `web/js/core/` (atomic DOM-free pure modules, unit-tested via `node --test`), `web/js/app/` (wiring/actions/viewModels), `web/js/ui/` (**strictly render-only** components taking plain props/handlers, mechanically verified by `web/tests/architecture.test.js`).
- **Header-only navigation**: All global navigation & workspace actions reside inside `<header>` (zero sidebars).
- **Minimalist border-line design**: `1px solid` structural hairlines, flat calm surfaces, muted royal/navy blue accent (`#162A45`, `#243F63`, `#2F507A`, `#476891`), zero native `window.alert`/`confirm`/`prompt`.

### Acyclic Backend Package DAG
```text
cmd/server/main.go
 └── internal/httpapi         (ServeMux router, middleware, error envelope, handlers, static/embed serving)
      ├── internal/config     (CLI flags + env vars + defaults + validation)
      ├── internal/auth       (PBKDF2-SHA256 hasher, sessions, demo seed/alias, rate limiter, auth middleware)
      ├── internal/board      (board + column CRUD, column reorder, atomic cascade delete)
      ├── internal/card       (card CRUD, move/reorder, color, emoji, structured links)
      ├── internal/attachment (magic-byte + image.DecodeConfig check, os.OpenRoot storage, serve/delete)
      ├── internal/tasktree   (recursive task tree CRUD, reparent, depth<=10 & cycle guard, progress stats)
      ├── internal/relation   (typed card relations, self/dup/cycle DFS guard, inverse projection)
      └── internal/filter     (multi-criteria query parser & AND matcher across card/tasks/attachments/links/relations)
           └── internal/store (Store interface, atomic JSONStore, os.Root FileStore, idempotent demo seed)
                └── internal/domain (pure structs, ID generators, enums, validators, typed AppError)
```
Rule: `internal/domain` imports ONLY Go stdlib. Service packages depend on `internal/domain` and `internal/store` interfaces (never on `net/http`).

---

## Feature Inventory
Every Survey feature is assigned an Implementation Track milestone (none unassigned) and covered by the E2E Testing Track (`TEST_INFRA.md`).

| # | ID | Feature | Description | Milestone | Source |
|---|----|---------|-------------|-----------|--------|
| 1 | F-01 | User Registration (Email & Password) | `POST /api/auth/register` validates email (`user@domain.tld`), case-insensitive uniqueness (`409`), password length (`>= 6`), hashes via salted PBKDF2-HMAC-SHA256 (`crypto/pbkdf2`), creates session | M1 | survey (L4) |
| 2 | F-02 | User Login | `POST /api/auth/login` verifies credentials in constant time (`subtle.ConstantTimeCompare`), generates 32-byte random token (stored as SHA-256 hash), sets `HttpOnly; SameSite=Lax` cookie + returns token & session metadata; generic `401` on failure | M1 | survey (L4) |
| 3 | F-03 | User Logout & Token Revocation | `POST /api/auth/logout` immediately revokes server session and clears cookie (`Max-Age=0`); token reuse returns `401` | M1 | survey (L4, L10) |
| 4 | F-04 | Seeded Demo Account (`examine` / `password`) | On empty store startup (`--seed-demo=true`), idempotently seeds `examine@example.com` (login aliases `examine` and `example@example.com` normalized on login only) with PBKDF2-hashed password `password` + starter showcase board | M1 | survey (L4) |
| 5 | F-05 | Auth Enforcement & Unauthorized Rejection | All `/api/*` endpoints except `/api/health`, `/api/auth/login`, `/api/auth/register` require valid non-expired session; unauthenticated requests return `401` JSON; UI shows AuthView | M1, M4 | survey (L4, L6) |
| 6 | F-06 | 5-Minute Inactivity Warning Dialog | After 5 minutes (default `300s`, configurable) of user inactivity in `ACTIVE` state, non-dismissible `<dialog>` warning opens announcing imminent logout; passive mouse/key events do not dismiss it | M1, M4 | survey (L10) |
| 7 | F-07 | 1-Minute Live Countdown & Extend/Logout Controls | Warning dialog displays live ticking `01:00`→`00:00` tabular-numeral countdown + hairline progress bar with `Continuar sesión` (`POST /api/auth/extend`) and `Cerrar sesión ahora` (`POST /api/auth/logout`) | M1, M4 | survey (L10) |
| 8 | F-08 | Automatic Session Expiration (Frontend + Backend) | At `00:00` (6 min idle default), backend hard-rejects with `401 SESSION_EXPIRED` (`GET /api/auth/session` does NOT touch `last_activity_at`), frontend logs out, clears state, shows AuthView + notice | M1, M4 | survey (L10) |
| 9 | F-09 | Board CRUD & Switching | Create, list, read full snapshot, update title/description, and delete owned boards via API & header board switcher; deletion requires custom confirmation dialog and cascades all child data + files | M2, M5 | survey (L4, L6, L8) |
| 10 | F-10 | Column (List) CRUD & Reordering | Create, rename, reorder (`POST /api/columns/{id}/move`), and delete columns within a board; deletion requires confirmation dialog and cascades cards, attachments, tasks, relations | M2, M5 | survey (L4, L6) |
| 11 | F-11 | Card CRUD | Create, read full detail, update (title, markdown description, color, emoji/emojis, cover), and delete cards within columns; deletion requires confirmation dialog and cascades attachments, tasks, relations | M2, M5 | survey (L4, L6) |
| 12 | F-12 | Card Reordering & Cross-Column Movement | Move/reorder cards within or across columns of same board via `POST /api/cards/{id}/move` with clean `0..N-1` position normalization; UI supports HTML5 Drag-and-Drop + accessible keyboard/menu move controls | M2, M5 | survey (L4, L6) |
| 13 | F-13 | Image Attachments Upload & Validation | `POST /api/cards/{id}/attachments` (`multipart/form-data`, `file`, max 5 MiB → `413`); validates magic bytes + `image.DecodeConfig` allowing ONLY PNG/JPEG/GIF/WEBP (rejects SVG/HTML with `415`) | M3, M5 | survey (L12) |
| 14 | F-14 | Safe Image Storage, Serving, Preview & Delete | UUID flat filenames inside `os.OpenRoot(<data-dir>/uploads)`; authenticated `GET /api/attachments/{id}` with ownership check, `nosniff`, and `CSP: default-src 'none'`; UI thumbnail gallery, cover banner, lightbox `<dialog>`, and confirmed delete | M3, M5 | survey (L12) |
| 15 | F-15 | Markdown Authoring & Sanitized Rendering | Card descriptions support CommonMark subset (headings, bold, italic, strikethrough, inline/fenced code, lists, blockquotes, hr, links, autolinks, images) with Edit/Preview tabs; escape-first XSS sanitization + `SafeHtml` brand neutralizes `<script>`, `onerror`, `javascript:`, `data:` | M5 | survey (L12) |
| 16 | F-16 | Hyperlinks (Structured Links + Markdown Links) | Structured card links (`POST/DELETE /api/cards/{id}/links`) + Markdown links & bare URL autolinking; backend & frontend allow only `http://`, `https://`, `mailto:` (blocking `javascript:`/`data:`); external links render with `target="_blank" rel="noopener noreferrer"` | M2, M5 | survey (L12) |
| 17 | F-17 | Emojis Support & Offline Picker | UTF-8 emoji storage in titles, descriptions, tasks, and card `emoji`/`emojis` fields; offline categorized emoji picker (`Estado`, `Prioridad`, `Trabajo`, `Comunicación`, `Símbolos`) with search and `:shortcode:` resolver | M2, M5 | survey (L12) |
| 18 | F-18 | Per-Card Colors | Strict allowlist of 8 sober color presets (`none`, `navy`, `steel`, `slate`, `sage`, `amber`, `burgundy`, `plum`); rendered as crisp 3px left accent strip + subtle tint (never raw CSS injection); filterable | M2, M5 | survey (L12) |
| 19 | F-19 | Hierarchical Task Trees (CRUD & Nesting) | Nested subtasks up to depth 10 (`POST/PATCH/POST move/DELETE /api/cards/{id}/tasks...`), optional `cascade_children`, cycle & max-depth rejection (`422 TASK_CYCLE`), atomic subtree deletion, collapsible indented UI tree with 1px rails | M3, M5 | survey (L12) |
| 20 | F-20 | Task Tree Progress Calculation & Summary | Recursive `task_summary: {total, completed, percent}` returned by API & computed by `core/taskTree.js`; compact badge on card face + progress hairline in card detail modal | M3, M5 | survey (L12) |
| 21 | F-21 | Multi-Criteria Filtering (API + UI) | Combinable AND filters (`q`, `color`, `column_id`, `emoji`, `has_images`, `has_links`, `has_tasks`, `task_status`, `has_relations`, `relation_type`, `related_to`) on `GET /api/boards/{id}/cards` & `GET /api/boards/{id}` + collapsible horizontal `FilterBar` toggled from header | M3, M5 | survey (L12) |
| 22 | F-22 | Typed Card Relations & Bidirectional Display | Create/delete typed card relations (`relates_to`, `blocks`, `depends_on`, `duplicates`, `parent_of`); outgoing & incoming views with inverse labels (`blocked_by`, `required_by`, `child_of`, `duplicated_by`) and clickable jump-to-card navigation | M3, M5 | survey (L12) |
| 23 | F-23 | Relation Integrity (No Self/Dup/Cycle, Cascade, Ownership) | Rejects self-link (`422`), duplicate (`409`), cross-user target (`404`), and directed cycles on `blocks`/`depends_on`/`parent_of` (`422 RELATION_CYCLE`); deleting any card/column/board atomically prunes relations | M3, M5 | survey (L12) |
| 24 | F-24 | Minimalist Border-Line Visual System | Crisp `1px solid` hairline borders on layout, columns, cards, inputs, buttons, toasts, and dialogs; flat surfaces without heavy shadows; tabular numerals & `:focus-visible` accessibility | M4 | survey (L6) |
| 25 | F-25 | Sober Palette with Muted Royal/Navy Blue Accent | Cool off-white canvas (`#F7F8FA`), white surfaces (`#FFFFFF`), slate hairlines (`#D5DCE6`), muted royal/navy accents (`#162A45`, `#243F63`, `#2F507A`, `#476891`), WCAG AA contrast | M4 | survey (L6) |
| 26 | F-26 | Header-Only Navigation Menu | Sticky top `<header>` owns ALL navigation & global controls (brand, board selector/actions, `+ Tablero`, `Filtros` toggle, session dot, user email, `Salir`); zero sidebar nav | M4, M5 | survey (L8) |
| 27 | F-27 | Toast Notification System | Accessible fixed bottom-right border-line toast stack (`success`, `info`, `warning`, `error`, max 4, `aria-live`, auto-dismiss + close) | M4 | survey (L10) |
| 28 | F-28 | Confirmation & Notice Dialog System | Custom native `<dialog>` modals (`role="alertdialog"`) for destructive confirmations (danger focus on Cancel) and notices; zero `window.alert`/`confirm`/`prompt` anywhere | M4 | survey (L10) |
| 29 | F-29 | Backend & Frontend Error Control | Uniform `{error:{code,message,details,request_id}}` JSON envelope + panic recovery middleware + client error parser + global `error`/`unhandledrejection` handlers | M1, M4 | survey (L10) |
| 30 | F-30 | Complete RESTful API Control | 100% of entities and mutations controlled via `/api/*` JSON/multipart endpoints | M1, M2, M3 | survey (L6) |
| 31 | F-31 | Atomic Modular Backend Architecture | Acyclic single-responsibility Go packages (`config`, `domain`, `store`, `auth`, `board`, `card`, `attachment`, `tasktree`, `relation`, `filter`, `httpapi`) | M1, M2, M3 | survey (L8) |
| 32 | F-32 | Atomic Modular Frontend Architecture | Clean ES module layers (`web/js/core/`, `web/js/app/`, `web/js/ui/`) with zero bundler/deps | M4, M5 | survey (L8) |
| 33 | F-33 | Strictly Render-Only UI Components | `web/js/ui/*.js` ONLY renders from `(props, handlers)` — zero `fetch`, zero storage, zero services/timers/business logic, mechanically asserted by `web/tests/architecture.test.js` | M4, M5 | survey (L8) |
| 34 | F-34 | Unit Tests for Every Backend Module | Every `internal/*` package has `*_test.go` passing `go vet ./...` and `go test -race -count=1 ./...` | M1, M2, M3 | survey (L8) |
| 35 | F-35 | Unit Tests for Every Frontend Logic Module | Every `web/js/core/*.js` + `web/js/app/actions.js` + `architecture.test.js` passes `node --test web/tests/*.test.js` | M4, M5 | survey (L8) |
| 36 | F-36 | Single-Binary Embedded UI & Runtime Config | `web/embed.go` embeds frontend into Go binary (`CGO_ENABLED=0 go build ./cmd/server`); CLI flags & env vars configure addr, data-dir, session timeouts, upload cap, PBKDF2 iterations, demo seed, rate limit | M1, M4 | survey (L4, L6) |
| 37 | F-37 | Atomic Crash-Safe Persistence & Concurrency Safety | `sync.RWMutex` + transactional clone rollback + temp-file/`fsync`/`os.Rename`; concurrent `-race` stress tests pass cleanly | M1 | survey (L4, L8) |
| 38 | F-38 | Security Hardening & Headers | Global CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, CSRF header check on cookie mutations, login rate limiter, strict ownership/IDOR checks (`404`) | M1, M2, M3 | survey (L4, L10, L12) |

---

## Milestones

### Implementation Track
| # | Name | Scope | Dependencies | Status | Sub-Orchestrator Conv ID |
|---|------|-------|--------------|--------|--------------------------|
| M1 | Backend Core, Atomic Store & Auth/Session | `go.mod`, `internal/config`, `internal/domain`, `internal/store`, `internal/auth`, base `internal/httpapi` (router, middleware, error envelope, `/api/health`, `/api/auth/*`, static/embed), `cmd/server`, minimal `web/embed.go` & `web/index.html` | none | IN_PROGRESS (gen2 re-verification) | 75201989fdaf24e46058ff12c6f90772 |
| M2 | Core Kanban API (Boards, Columns, Cards & Links) | `internal/board`, `internal/card`, and `/api/boards*`, `/api/columns*`, `/api/cards*`, `/api/cards/{id}/links*` handlers in `internal/httpapi` + tests | M1 | PLANNED | — |
| M3 | Rich Card APIs (Attachments, Task Trees, Relations & Filters) | `internal/attachment`, `internal/tasktree`, `internal/relation`, `internal/filter`, and their handlers/routes in `internal/httpapi` + full backend integration tests | M2 | PLANNED | — |
| M4 | Frontend Core, Border-Line Design System, Header, Auth, Feedback & 5+1m Guard | `web/package.json`, `web/index.html`, `web/embed.go`, `web/css/*`, `web/js/core/{errors,httpClient,authService,sessionGuard,store,toastManager,dialogManager}.js`, `web/js/app/{activityAdapter,main}.js` (auth/shell), `web/js/ui/{dom,Header,AuthView,ToastContainer,ConfirmDialog,SessionCountdownDialog}.js`, `web/tests/*` + `architecture.test.js` | M1 | IN_PROGRESS | de1a65f83ee1d3d0e73ce75eb1889bed |
| M5 | Frontend Kanban Board & Rich Card Modules + Render-Only UI | `web/js/core/{boardStore,boardService,markdown,emoji,taskTree,cardColors,relations,filters,imageValidator}.js`, `web/js/app/{actions,viewModels,main}.js` (complete wiring), `web/js/ui/{FilterBar,BoardView,Column,CardItem,CardDetailModal,MarkdownEditor,ColorPicker,EmojiPicker,ImageGallery,TaskTreeView,RelationsView,LinksView}.js`, `web/tests/*` | M3, M4 | PLANNED | — |
| M6 | Final Milestone: E2E Pass (Tiers 1–4) & Tier-5 Adversarial Hardening | Phase 1: poll `TEST_READY.md`, pass 100% E2E Tiers 1→2→3→4 (fixing any bugs). Phase 2: white-box Tier-5 Challenger-initiated adversarial hardening loop until 0 gaps | M5, E2E Track (`TEST_READY.md`) | PLANNED | — |

### E2E Testing Track (Parallel, Opaque-Box)
| Track | Name | Scope | Dependencies | Status | Sub-Orchestrator Conv ID |
|-------|------|-------|--------------|--------|--------------------------|
| E2E | Opaque-Box E2E Test Suite (Tiers 1–4) | `TEST_INFRA.md`, `e2e/` (runner + Layer 1 HTTP API & Layer 2 Playwright headless Chromium tests across Tiers 1–4 covering all `F-01`–`F-38`), publishes `TEST_READY.md` | none | IN_PROGRESS (gen2) | 569c903c9b30075f22e79683158c5c6e |

---

## Interface Contracts

### 1. Server CLI & Environment Configuration (`internal/config`)
CLI flags override environment variables, which override defaults:

| CLI Flag | Env Var | Default | Notes |
|----------|---------|---------|-------|
| `-addr` | `TRELLO_ADDR` | `127.0.0.1:8080` | Supports `127.0.0.1:0` for ephemeral port; server logs bound address to stdout/stderr (`listening on http://127.0.0.1:<port>`) |
| `-data-dir` | `TRELLO_DATA_DIR` | `./data` | Stores `state.json` and `uploads/` |
| `-idle-warning` | `TRELLO_IDLE_WARNING_SECONDS` | `300` | Seconds of inactivity before warning dialog triggers (5 min default) |
| `-idle-grace` | `TRELLO_IDLE_GRACE_SECONDS` | `60` | Countdown grace seconds after warning before forced expiration (1 min default) |
| `-max-upload-bytes` | `TRELLO_MAX_UPLOAD_BYTES` | `5242880` | Max image upload size in bytes (5 MiB) |
| `-pbkdf2-iterations` | `TRELLO_PBKDF2_ITERATIONS` | `210000` | PBKDF2-HMAC-SHA256 iterations (tests may pass e.g. `1000` or `10000`) |
| `-cookie-secure` | `TRELLO_COOKIE_SECURE` | `false` | Sets `Secure` cookie flag |
| `-seed-demo` | `TRELLO_SEED_DEMO` | `true` | Seeds `examine@example.com` (aliases `examine`, `example@example.com`) / `password` + starter board when store is empty |
| `-login-rate-limit` | `TRELLO_LOGIN_RATE_LIMIT` | `30` | Max login attempts per IP per minute (`0` disables rate limiting) |

Canonical server build command:
```bash
CGO_ENABLED=0 go build -o ./bin/trello-server ./cmd/server
```
Canonical test commands:
- Backend: `go vet ./... && go test -race -count=1 ./...`
- Frontend: `node --test web/tests/*.test.js`

### 2. Authentication, Session & CSRF Contract (`internal/auth` ↔ `internal/httpapi` ↔ `web/js/core/httpClient.js`)
- **Dual Transport**:
  - Cookie: `trello_session=<64-hex-token>; Path=/; HttpOnly; SameSite=Lax` (`; Secure` if `-cookie-secure`).
  - Header: `Authorization: Bearer <64-hex-token>` (for API/CLI clients).
  - Server stores only `SHA-256(token)` on disk (never raw token).
- **CSRF Protection**:
  - Authenticated mutating requests (`POST`, `PUT`, `PATCH`, `DELETE`) using the cookie (when `Authorization: Bearer` is NOT present) MUST include `X-Requested-With: XMLHttpRequest` (or `X-Trello-Client: web`). Missing header returns `403 FORBIDDEN`.
  - Frontend `httpClient.js` sends `X-Requested-With: XMLHttpRequest` on all `/api/*` requests and uses `credentials: 'same-origin'`.
- **Demo Credentials**:
  - Seeded user email: `examine@example.com`, password: `password`.
  - On `POST /api/auth/login` ONLY, `email` values `examine` and `example@example.com` (case-insensitive, trimmed) normalize to `examine@example.com` before PBKDF2 verification.
  - On `POST /api/auth/register`, strict email validation (`user@domain.tld`) and password length `>= 6` apply.
- **Session Timing Payload (`session` object in `/api/auth/register`, `/api/auth/login`, `/api/auth/me`, `/api/auth/session`, `/api/auth/extend`)**:
  ```json
  {
    "server_now": "2026-12-25T00:20:00Z",
    "last_activity_at": "2026-12-25T00:20:00Z",
    "warn_at": "2026-12-25T00:25:00Z",
    "expires_at": "2026-12-25T00:26:00Z",
    "idle_warning_seconds": 300,
    "idle_grace_seconds": 60,
    "remaining_seconds": 360
  }
  ```
- **Sliding vs Passive Peek**:
  - Normal authenticated API requests check `now <= expires_at`, then update `last_activity_at = now`.
  - `GET /api/auth/session` (and `GET /api/auth/me?peek=1`) checks validity **WITHOUT** updating `last_activity_at`.
  - `POST /api/auth/extend` checks validity, updates `last_activity_at = now`, and returns `{ "user": ..., "session": ... }`.
  - Expired sessions return `401` with `error.code = "SESSION_EXPIRED"`, delete the session, and clear the cookie.

### 3. Uniform JSON Error Envelope (`internal/domain` ↔ `internal/httpapi` ↔ `web/js/core/errors.js`)
Every non-2xx `/api/*` response returns `Content-Type: application/json; charset=utf-8`:
```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "El título de la tarjeta no puede estar vacío",
    "details": { "title": "required" },
    "request_id": "req_a1b2c3d4"
  }
}
```
Standard HTTP status & `error.code` mapping:
- `400`: `INVALID_JSON`, `BAD_REQUEST`
- `401`: `UNAUTHORIZED`, `INVALID_CREDENTIALS`, `SESSION_EXPIRED`
- `403`: `FORBIDDEN`
- `404`: `NOT_FOUND` (used for missing resources AND cross-user ownership mismatches to avoid existence leaks)
- `409`: `EMAIL_ALREADY_EXISTS`, `DUPLICATE_RELATION`
- `413`: `PAYLOAD_TOO_LARGE`
- `415`: `UNSUPPORTED_IMAGE_TYPE`
- `422`: `VALIDATION_ERROR`, `INVALID_URL`, `RELATION_CYCLE`, `TASK_CYCLE`
- `429`: `RATE_LIMITED`
- `500`: `INTERNAL_ERROR`

### 4. Complete REST API Endpoints (`/api/*`)

| Group | Method & Path | Auth | Request / Query | Response |
|---|---|---|---|---|
| Health | `GET /api/health` | Public | — | `200 {"status":"ok","time":"..."}` |
| Auth | `POST /api/auth/register` | Public | `{email, password, name?}` | `201 {user, session, token}` + cookie |
| Auth | `POST /api/auth/login` | Public | `{email, password}` | `200 {user, session, token}` + cookie |
| Auth | `POST /api/auth/logout` | Auth | — | `200 {"status":"logged_out"}` + clear cookie |
| Auth | `GET /api/auth/me` | Auth | optional `?peek=1` | `200 {user, session}` |
| Auth | `GET /api/auth/session` | Auth (peek) | — (does NOT touch activity) | `200 {user, session}` |
| Auth | `POST /api/auth/extend` | Auth | — | `200 {user, session}` |
| Boards | `GET /api/boards` | Auth | — | `200 {boards: [...]}` |
| Boards | `POST /api/boards` | Auth | `{title, description?, default_columns?}` | `201 {board, columns}` |
| Boards | `GET /api/boards/{boardID}` | Auth | optional filter query params | `200 {board, columns, cards, relations, total_cards, filtered_cards}` |
| Boards | `PATCH /api/boards/{boardID}` | Auth | `{title?, description?}` | `200 {board}` |
| Boards | `DELETE /api/boards/{boardID}` | Auth | — | `200 {"deleted":true}` (atomic cascade + unlink files) |
| Columns | `POST /api/boards/{boardID}/columns` | Auth | `{title, position?}` | `201 {column}` |
| Columns | `PATCH /api/columns/{columnID}` | Auth | `{title?}` | `200 {column}` |
| Columns | `POST /api/columns/{columnID}/move` | Auth | `{position}` | `200 {column, columns}` |
| Columns | `DELETE /api/columns/{columnID}` | Auth | — | `200 {"deleted":true}` (atomic cascade) |
| Cards | `GET /api/boards/{boardID}/cards` | Auth | `q`, `color` (comma-sep), `column_id`, `emoji`, `has_images`, `has_links`, `has_tasks`, `task_status` (`pending`\|`completed`\|`has_tasks`\|`no_tasks`), `has_relations`, `relation_type`, `related_to` | `200 {cards, total, filtered}` |
| Cards | `POST /api/columns/{columnID}/cards` | Auth | `{title, description?, color?, emoji?, emojis?, links?, position?}` | `201 {card}` |
| Cards | `GET /api/cards/{cardID}` | Auth | — | `200 {card, attachments, tasks, task_summary, relations}` |
| Cards | `PATCH /api/cards/{cardID}` | Auth | `{title?, description?, color?, emoji?, emojis?, cover_attachment_id?}` | `200 {card}` |
| Cards | `POST /api/cards/{cardID}/move` | Auth | `{target_column_id, position}` | `200 {card}` |
| Cards | `DELETE /api/cards/{cardID}` | Auth | — | `200 {"deleted":true}` (atomic cascade + prune relations + unlink files) |
| Links | `POST /api/cards/{cardID}/links` | Auth | `{title, url}` (`http://`/`https://`/`mailto:` only) | `201 {link, card}` |
| Links | `DELETE /api/cards/{cardID}/links/{linkID}` | Auth | — | `200 {"deleted":true, card}` |
| Images | `POST /api/cards/{cardID}/attachments` | Auth | `multipart/form-data` field `file` | `201 {attachment, card}` |
| Images | `GET /api/attachments/{attachmentID}` | Auth | — | `200` binary image + verified `Content-Type` + `X-Content-Type-Options: nosniff` + `CSP: default-src 'none'` |
| Images | `DELETE /api/cards/{cardID}/attachments/{attachmentID}` | Auth | — | `200 {"deleted":true, card}` |
| Task Trees | `GET /api/cards/{cardID}/tasks` | Auth | — | `200 {tasks, task_summary}` |
| Task Trees | `POST /api/cards/{cardID}/tasks` | Auth | `{parent_id?, title, position?}` | `201 {task, tasks, task_summary}` |
| Task Trees | `PATCH /api/cards/{cardID}/tasks/{taskID}` | Auth | `{title?, completed?, cascade_children?}` | `200 {task, tasks, task_summary}` |
| Task Trees | `POST /api/cards/{cardID}/tasks/{taskID}/move` | Auth | `{new_parent_id?, position}` | `200 {task, tasks, task_summary}` |
| Task Trees | `DELETE /api/cards/{cardID}/tasks/{taskID}` | Auth | — | `200 {deleted_ids, tasks, task_summary}` |
| Relations | `GET /api/cards/{cardID}/relations` | Auth | — | `200 {relations}` (projected outgoing & incoming with `direction`, `display_type`, `related_card`) |
| Relations | `POST /api/cards/{cardID}/relations` | Auth | `{target_card_id, type}` | `201 {relation}` |
| Relations | `DELETE /api/cards/{cardID}/relations/{relationID}` | Auth | — | `200 {"deleted":true}` |

### 5. Domain Enums & Limits
- **Card Colors** (strict allowlist): `none`, `navy`, `steel`, `slate`, `sage`, `amber`, `burgundy`, `plum`. Default: `none`.
- **Relation Types** (strict allowlist): `relates_to`, `blocks`, `depends_on`, `duplicates`, `parent_of`.
  - Inverse `display_type` for incoming projection: `blocks`→`blocked_by`, `depends_on`→`required_by`, `parent_of`→`child_of`, `duplicates`→`duplicated_by`, `relates_to`→`relates_to`.
  - Directed cycle-checked types: `blocks`, `depends_on`, `parent_of`.
- **Task Tree Limits**: Max depth `10` (depth 1 = root task, depth 10 = deepest allowed child; depth 11 rejected with `422 TASK_CYCLE`).
- **Field Limits**: Titles `1..200` chars (trimmed, non-empty); descriptions `<= 50000` chars; link URL `<= 2048` chars; `emojis` `<= 10` per card; image upload `<= 5242880` bytes (configurable); JSON body `<= 1048576` bytes.
- **Security Headers** (global on all responses):
  - `X-Content-Type-Options: nosniff`
  - `X-Frame-Options: DENY`
  - `Referrer-Policy: no-referrer`
  - `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' blob: data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'` (overridden to `default-src 'none'` on `/api/attachments/{id}`).

### 6. Frontend Render-Only UI Boundary Contract (`web/tests/architecture.test.js`)
- `web/js/core/*.js`: ZERO references to `document`, `window`, `HTMLElement`, `localStorage`, `sessionStorage`, or imports from `../ui/` or `../app/`.
- `web/js/ui/*.js`: ZERO references to `fetch(`, `XMLHttpRequest`, `localStorage`, `sessionStorage`, `document.cookie`, `setInterval`, `setTimeout`, or imports from `../core/httpClient`, `../core/authService`, `../core/boardService`, `../core/sessionGuard`, `../core/store`, or `../app/`.
- Entire `web/js/`: ZERO calls to native `alert(`, `confirm(`, `prompt(`.

---

## Code Layout
```text
/home/antigravity/
├── PROJECT.md                        # Living project index (Project Orchestrator)
├── TEST_INFRA.md                     # E2E testing index (E2E Testing Orchestrator)
├── TEST_READY.md                     # E2E readiness signal (E2E Testing Orchestrator)
├── go.mod                            # module trello-rustico, go 1.24.3, 0 external deps (M1)
├── cmd/
│   └── server/
│       └── main.go                   # Entrypoint, wiring, graceful shutdown (M1)
├── internal/
│   ├── config/                       # CLI/env config + tests (M1)
│   ├── domain/                       # Pure domain types, IDs, validators, AppError + tests (M1)
│   ├── store/                        # Store interface, atomic JSONStore, FileStore, Seed + tests (M1)
│   ├── auth/                         # PBKDF2, AuthService, rate limiter + tests (M1)
│   ├── board/                        # Board & Column service + tests (M2)
│   ├── card/                         # Card, Move, Link service + tests (M2)
│   ├── attachment/                   # Magic-byte image validation & safe storage service + tests (M3)
│   ├── tasktree/                     # Recursive task tree service + tests (M3)
│   ├── relation/                     # Card relation & cycle/inverse service + tests (M3)
│   ├── filter/                       # Multi-criteria filter service + tests (M3)
│   └── httpapi/                      # Router, middleware, handlers, integration tests (M1→M2→M3)
├── web/
│   ├── embed.go                      # //go:embed index.html css js (M1 stub -> M4 full)
│   ├── package.json                  # {"type":"module","private":true} (M4)
│   ├── index.html                    # Semantic HTML5 shell (M1 stub -> M4 full)
│   ├── css/
│   │   ├── tokens.css                # Muted navy/royal palette + 1px hairline tokens (M4)
│   │   ├── base.css                  # Reset, typography, focus-visible, tabular-nums (M4)
│   │   ├── layout.css                # Sticky header-only nav, filter strip, Kanban scroll (M4)
│   │   └── components.css            # Hairline controls, cards, <dialog>s, toasts, tree (M4, extended M5)
│   ├── js/
│   │   ├── core/                     # 16 atomic DOM-free modules (M4 + M5)
│   │   ├── app/                      # actions.js, viewModels.js, activityAdapter.js, main.js (M4 + M5)
│   │   └── ui/                       # Pure render-only components (M4 + M5)
│   └── tests/                        # node --test unit tests + architecture.test.js (M4 + M5)
└── e2e/                              # Opaque-box E2E test runner & Tiers 1–4 suite (E2E Track)
```

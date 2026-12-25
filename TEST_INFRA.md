# TEST_INFRA.md — Independent Opaque-Box E2E Test Infrastructure

## 1. Test Philosophy
This test suite is an **independent, requirement-driven, opaque-box End-to-End (E2E) test suite** for **Trello Rústico**, derived exclusively from:
- `/home/antigravity/.agents/teamwork/ORIGINAL_REQUEST.md` (verbatim user requirements)
- `/home/antigravity/PROJECT.md` (public CLI flags, REST API contracts, domain enums/limits, security headers, and end-user UI expectations)

### Core Principles
1. **Zero Dependency on Implementation Internals**: Tests NEVER import Go internal packages or frontend internal JS modules. All functional verification interacts strictly through the compiled `./bin/trello-server` executable, its public `/api/*` HTTP endpoints, and its rendered browser DOM in real headless Google Chrome via Playwright. (The only repository-tree read is the requirement-specified static boundary audit for `F-31`–`F-35` verifying modular structure and strictly render-only `web/js/ui/` components.)
2. **Two-Layer End-User Verification**:
   - **Layer 1 (HTTP/REST API)**: Verifies 100% API control (`F-30`), auth/cookie/Bearer/CSRF semantics, error envelope compliance, binary image upload/serving, task-tree/relation graph invariants, filtering, security headers, IDOR isolation, rate limiting, and persistence.
   - **Layer 2 (Real Headless Browser UI)**: Drives the embedded SPA in headless Google Chrome (`/usr/bin/google-chrome` via Python `playwright`) with active `console.error` and `pageerror` listeners asserting **zero uncaught exceptions or unexpected console errors**, checking semantic HTML, header-only navigation, minimalist `1px` border-line aesthetic, muted navy palette, custom `<dialog>` confirmations/notices, toasts, Markdown XSS neutralization, offline emoji picker, drag/move actions, filters, and live accelerated 5+1 minute session warning/countdown/extend/auto-logout.
3. **Hermetic & Deterministic Execution**:
   - Every server fixture launches an isolated `trello-server` process on an ephemeral localhost port (`-addr 127.0.0.1:<free_port>`) with an ephemeral temporary `-data-dir`, fast `-pbkdf2-iterations 1000`, and explicit timeout/rate-limit flags.
   - Clean teardown sends `SIGTERM`, waits for process exit (with `SIGKILL` fallback), and removes all temporary directories.
4. **4-Tier Progressive Coverage Methodology**:
   - **Tier 1 (`@pytest.mark.tier1`) — Feature Coverage**: Isolated happy-path verification of every single feature `F-01`–`F-38`.
   - **Tier 2 (`@pytest.mark.tier2`) — Boundary & Corner Cases**: Input boundaries, error envelopes, security hardening (CSRF, IDOR, XSS, SVG/HTML upload spoofing, path traversal, URL schemes, CSS color injection), rate limiting, max depth/cycles, passive session peek vs sliding extend, and hard session expiration.
   - **Tier 3 (`@pytest.mark.tier3`) — Cross-Feature Combinations (Pairwise)**: Interactions across multiple features simultaneously (moving rich cards with tasks/images/relations, multi-criteria combined AND filters, atomic cascade deletes + file unlink + relation pruning, concurrent multi-user API operations, session extend mid-edit, Markdown referencing uploaded attachment + links + emojis).
   - **Tier 4 (`@pytest.mark.tier4`) — Real-World Application Scenarios**: 6 end-to-end multi-step browser + API user journeys exercising realistic workflows from login through persistence across server restart.

---

## 2. Feature Inventory (`F-01`–`F-38`) & Tier Mapping

| ID | Feature | Layer | Tier 1 (Happy Path) | Tier 2 (Boundary/Security) | Tier 3 (Combinations) | Tier 4 (Real-World Scenarios) |
|---|---|---|---|---|---|---|
| **F-01** | User Registration (Email & Password) | API + UI | Register valid user (`201`, session + cookie + token) | Invalid email `422`, short password (<6) `422`, duplicate case-insensitive email `409` | Multi-user parallel registration & board creation | Scenario 2 (Multi-user gauntlet) |
| **F-02** | User Login | API + UI | Login via email+password (`200`, `HttpOnly; SameSite=Lax` cookie + Bearer token) | Wrong password / unknown email identical generic `401`, login rate limit `429` | Cookie+CSRF vs Bearer concurrent sessions | Scenarios 1, 2, 3, 5 |
| **F-03** | User Logout & Token Revocation | API + UI | `POST /api/auth/logout` revokes token & clears cookie; header logout in UI | Reusing revoked cookie/Bearer token returns `401` | Logout of User A does not affect User B session | Scenario 1, Scenario 3 |
| **F-04** | Seeded Demo Account (`examine` / `password`) | API + UI | Login with `examine` / `password`, `examine@example.com`, and `example@example.com` + starter board present | Alias `examine` rejected on `/api/auth/register` (`422`) | Demo user modifies starter board alongside newly created board | Scenario 1, Scenario 5 |
| **F-05** | Auth Enforcement & Unauthorized Rejection | API + UI | Unauthenticated `/api/boards` returns `401`; UI renders AuthView | Unauthenticated access to all resource endpoints returns `401` JSON envelope | Expired session forces UI back to AuthView | Scenarios 2, 3 |
| **F-06** | 5-Minute Inactivity Warning Dialog | API + UI | Accelerated server (`-idle-warning 3 -idle-grace 3`) opens non-dismissible warning `<dialog>` after idle | Passive mousemove/keypress during warning does NOT dismiss dialog; `GET /api/auth/session` does NOT extend | Warning triggers cleanly even while card detail modal is open | Scenario 3 |
| **F-07** | 1-Minute Live Countdown & Extend/Logout Controls | API + UI | Live countdown ticks down in warning dialog; `Continuar sesión` calls `POST /api/auth/extend` and closes dialog; `Cerrar sesión ahora` logs out | Server `session` payload includes `server_now`, `last_activity_at`, `warn_at`, `expires_at`, `idle_warning_seconds`, `idle_grace_seconds`, `remaining_seconds` | Extending session mid-edit preserves unsaved card state and subsequent API saves succeed | Scenario 3 |
| **F-08** | Automatic Session Expiration (Frontend + Backend) | API + UI | At `00:00`, frontend logs out, shows AuthView + expiration notice; backend rejects with `401 SESSION_EXPIRED` | Stale token after `idle_warning + idle_grace` returns `401 SESSION_EXPIRED` and clears cookie | Passive `/api/auth/session` polling during grace window still lets session expire on time | Scenario 3 |
| **F-09** | Board CRUD & Switching | API + UI | Create, list, read snapshot, update title/desc, switch in header, delete board | Empty/overlong (>200) title `422`; cross-user board IDOR `404` | Board delete atomically cascades columns, cards, attachments (+disk files), tasks, relations | Scenarios 1, 2, 6 |
| **F-10** | Column (List) CRUD & Reordering | API + UI | Create, rename, reorder (`POST /api/columns/{id}/move`), delete column | Empty/overlong title `422`; cross-user column IDOR `404` | Column delete cascades cards, attachments (+disk files), tasks, relations | Scenarios 1, 6 |
| **F-11** | Card CRUD | API + UI | Create, read full detail, update metadata, delete card | Empty/overlong title `422`; overlong description (>50000) `422`; cross-user card IDOR `404` | Card delete cascades attachments (+disk files), task tree, and prunes incoming/outgoing relations | Scenarios 1, 2, 4, 6 |
| **F-12** | Card Reordering & Cross-Column Movement | API + UI | Reorder within column & move across columns (`0..N-1` positions) via API & UI | Move to nonexistent/other-user column `404` / cross-board rejection | Moving card preserves attached images, links, colors, emojis, task tree, and relations | Scenarios 1, 6 |
| **F-13** | Image Attachments Upload & Validation | API + UI | Upload valid PNG/JPEG/GIF/WEBP via `multipart/form-data` (`201`) | SVG/HTML spoofed as `.png` rejected `415`; oversized upload (>limit) `413`; path traversal filename `../../etc/passwd.png` neutralized | Upload image + set as cover + reference in Markdown | Scenarios 1, 2, 6 |
| **F-14** | Safe Image Storage, Serving, Preview & Delete | API + UI | `GET /api/attachments/{id}` returns exact bytes + `nosniff` + `CSP: default-src 'none'`; UI thumbnail/cover/lightbox + delete | Unauthenticated `401`; cross-user attachment `404`; deleted attachment returns `404` and disk file unlinked | Card/column/board cascade delete removes disk files under `<data-dir>/uploads/` | Scenarios 1, 2, 6 |
| **F-15** | Markdown Authoring & Sanitized Rendering | API + UI | Edit/Preview Markdown headings, bold, italic, code, lists, blockquote, links, images | `<script>`, `<img onerror>`, `<svg onload>`, `javascript:`, `data:` neutralized with zero script execution | Markdown referencing uploaded attachment image + external links + emojis | Scenarios 1, 2 |
| **F-16** | Hyperlinks (Structured Links + Markdown Links) | API + UI | Add/delete structured `http://`, `https://`, `mailto:` links; Markdown links render with `target="_blank" rel="noopener noreferrer"` | `javascript:`, `data:`, `vbscript:`, overlong (>2048) URLs rejected `422` | Structured links + Markdown links combined with `has_links=true` filter | Scenarios 1, 2, 6 |
| **F-17** | Emojis Support & Offline Picker | API + UI | UTF-8 emojis in titles, descriptions, tasks, `emoji`/`emojis`; offline categorized emoji picker in UI | `emojis` list > 10 rejected `422` | Filter cards by `emoji` combined with color and text search `q` | Scenarios 1, 6 |
| **F-18** | Per-Card Colors | API + UI | Assign all 8 sober colors (`none`, `navy`, `steel`, `slate`, `sage`, `amber`, `burgundy`, `plum`) via API & UI | Invalid color / CSS injection string (`red; background:url(...)`) rejected `422` | Multi-color filter (`color=navy,sage`) combined with task status & images | Scenarios 1, 6 |
| **F-19** | Hierarchical Task Trees (CRUD & Nesting) | API + UI | Add root & nested subtasks, edit, toggle (including `cascade_children`), reparent (`move`), delete subtree | Depth 10 accepted vs depth 11 rejected `422`; reparent self/descendant cycle rejected `422 TASK_CYCLE` | Move card across columns with 3-level task tree intact; delete card cascades tasks | Scenarios 1, 4, 6 |
| **F-20** | Task Tree Progress Calculation & Summary | API + UI | `task_summary: {total, completed, percent}` matches recursive counts in API & UI card badge/progress hairline | Empty task tree `{total:0, completed:0, percent:0}`; cascade completion updates percent to `100` | Filter by `task_status` (`pending`, `completed`, `has_tasks`, `no_tasks`) matches live task mutations | Scenarios 1, 4, 6 |
| **F-21** | Multi-Criteria Filtering (API + UI) | API + UI | Filter by `q`, `color`, `column_id`, `emoji`, `has_images`, `has_links`, `has_tasks`, `task_status`, `has_relations`, `relation_type`, `related_to` via API & header `FilterBar` | Empty filter match returns `cards: []`, `filtered: 0`; invalid filter value handled cleanly | Combined AND queries across 4+ criteria simultaneously in both API and UI | Scenarios 1, 4 |
| **F-22** | Typed Card Relations & Bidirectional Display | API + UI | Create/list/delete `relates_to`, `blocks`, `depends_on`, `duplicates`, `parent_of`; inverse `display_type` (`blocked_by`, `required_by`, `child_of`, `duplicated_by`); UI jump-to-card | Invalid relation type rejected `422` | Filter by `has_relations=true` + `relation_type` + `related_to` | Scenarios 1, 4, 6 |
| **F-23** | Relation Integrity (No Self/Dup/Cycle, Cascade, Ownership) | API + UI | Deleting card/column/board atomically prunes relations | Self-relation `422`; duplicate relation `409`; cross-user relation `404`; 3-node directed cycle (`blocks`, `depends_on`, `parent_of`) `422 RELATION_CYCLE` | Moving related cards across columns preserves relations; deleting middle card breaks chain cleanly | Scenarios 2, 4 |
| **F-24** | Minimalist Border-Line Visual System | UI | Computed styles show `1px` border widths on layout/columns/cards/controls, flat surfaces | No broken layouts / zero horizontal overflow breakage on standard desktop viewport | Consistent border-line styling across modals, filter bar, toasts, and dialogs | Scenario 5 |
| **F-25** | Sober Palette with Muted Royal/Navy Blue Accent | UI | Computed colors reflect sober light canvas & muted navy accent tones (no bright/neon defaults) | Card color classes apply muted visual accents without raw inline style injection | Sober palette preserved across auth view, board view, and card detail modal | Scenario 5 |
| **F-26** | Header-Only Navigation Menu | UI | `<header>` holds navigation, board switcher, filter toggle, user info, logout; zero `<aside>`/sidebar nav | Header remains visible and functional across view transitions | Header filter toggle + board switching work together cleanly | Scenarios 1, 5 |
| **F-27** | Toast Notification System | UI | User actions (create/save/extend/error) trigger accessible border-line toast (`role="status"` / `role="alert"`) with manual close | Error API responses display error toast without crashing UI | Rapid sequential actions respect toast queue visibility | Scenarios 1, 3, 5 |
| **F-28** | Confirmation & Notice Dialog System | UI | Destructive delete opens custom `<dialog>` / `role="alertdialog"`; cancel aborts, confirm executes; zero `window.alert`/`confirm`/`prompt` | Dismissing confirmation leaves entity intact on backend | Confirmation dialog works for card, column, attachment, and board deletion | Scenarios 1, 5 |
| **F-29** | Backend & Frontend Error Control | API + UI | Non-2xx responses conform to `{error:{code,message,details,request_id}}` JSON envelope | Malformed JSON `400`, oversized JSON (>1 MiB) `413`, unknown API route `404` JSON | UI surfaces structured backend error messages via toast/dialog without console errors | Scenarios 2, 5 |
| **F-30** | Complete RESTful API Control | API | End-to-end board/column/card/link/attachment/task/relation/filter lifecycle executed purely via `/api/*` | Bearer-only automation works without browser cookies | State created purely via API renders accurately in browser UI on load | Scenarios 1, 4, 6 |
| **F-31** | Atomic Modular Backend Architecture | Static | Verified directory presence of acyclic `internal/*` domain/service modules (non-intrusive check) | N/A (unit-level verified by Implementation Track) | Works cohesively in single compiled binary | Scenario 6 |
| **F-32** | Atomic Modular Frontend Architecture | Static | Verified `web/js/core/`, `web/js/app/`, `web/js/ui/` ES module separation with zero bundler/CDN external script tags in served HTML | Zero external `<script src="http...">` or `<link href="http...">` requests in browser | Embedded SPA loads all ES modules cleanly from single origin | Scenario 5 |
| **F-33** | Strictly Render-Only UI Components | Static | Static check on `web/js/ui/*.js` confirming zero `fetch(`, `XMLHttpRequest`, `localStorage`, `sessionStorage`, `document.cookie`, `setInterval`, `setTimeout`, `alert(`, `confirm(`, `prompt(` | Zero forbidden imports (`../core/httpClient`, `../core/authService`, `../core/boardService`, `../core/sessionGuard`, `../core/store`, `../app/`) | Confirmed alongside live UI execution in Chrome | Scenario 5 |
| **F-34** | Unit Tests for Every Backend Module | Static | Verified `*_test.go` presence across `internal/*` packages | N/A | N/A | Scenario 6 |
| **F-35** | Unit Tests for Every Frontend Logic Module | Static | Verified `web/tests/*.test.js` & `web/tests/architecture.test.js` presence | N/A | N/A | Scenario 5 |
| **F-36** | Single-Binary Embedded UI & Runtime Config | API + UI | Compiled binary serves `/` HTML/JS/CSS with proper MIME types and respects CLI flags (`-addr`, `-data-dir`, `-idle-warning`, `-idle-grace`, `-max-upload-bytes`, `-pbkdf2-iterations`, `-seed-demo`, `-login-rate-limit`) | `-seed-demo=false` starts with empty user store (demo login returns `401`) | Restarting binary with same `-data-dir` preserves full state | Scenarios 3, 6 |
| **F-37** | Atomic Crash-Safe Persistence & Concurrency Safety | API | Concurrent parallel requests (card creation, moves, task updates) succeed with zero corruption or 500s | Persisted `state.json` never contains raw session tokens or plaintext passwords | SIGTERM + restart against same `-data-dir` preserves 100% of boards, cards, tasks, relations, and images | Scenario 6 |
| **F-38** | Security Hardening & Headers | API + UI | Global headers (`CSP`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`) on API & static responses | Cookie-authenticated mutations without `X-Requested-With` return `403 FORBIDDEN`; cross-user IDOR returns `404`; rate limit returns `429` | Multi-user security gauntlet passes with zero leaks or XSS execution | Scenario 2 |

---

## 3. Test Architecture

### 3.1 Directory Layout (`/home/antigravity/e2e/`)
```text
/home/antigravity/e2e/
├── pytest.ini                  # Pytest config & marker definitions (tier1..tier4, harness)
├── run_e2e.sh                  # Deterministic CLI test runner (--tier 1|2|3|4|all|harness)
├── helpers.py                  # Opaque-box API client, binary image/payload generators, ServerProcess harness
├── conftest.py                 # Pytest fixtures: binary build/resolve, server instances, Playwright Chrome fixtures
├── test_harness_selfcheck.py   # Offline self-tests for helpers/harness (no Go server required)
├── test_tier1_api.py           # Tier 1: Layer 1 HTTP/REST API happy-path coverage
├── test_tier1_ui.py            # Tier 1: Layer 2 Playwright UI happy-path & static contract checks
├── test_tier2_boundaries.py    # Tier 2: Boundary, validation, security, IDOR, CSRF, XSS, upload, cycle, session tests
├── test_tier3_combinations.py  # Tier 3: Pairwise cross-feature combination tests
└── test_tier4_scenarios.py     # Tier 4: 6 end-to-end real-world browser + API workflows
```

### 3.2 Runner Interface (`e2e/run_e2e.sh`)
```bash
# Run full suite (Tiers 1-4)
./e2e/run_e2e.sh --tier all

# Run individual tiers
./e2e/run_e2e.sh --tier 1
./e2e/run_e2e.sh --tier 2
./e2e/run_e2e.sh --tier 3
./e2e/run_e2e.sh --tier 4

# Run harness self-checks (independent of Go binary)
./e2e/run_e2e.sh --tier harness

# Optional: use a pre-built server binary instead of compiling
TRELLO_E2E_BIN=/home/antigravity/bin/trello-server ./e2e/run_e2e.sh --tier all
```

### 3.3 Server Lifecycle Harness (`e2e/helpers.py` & `e2e/conftest.py`)
1. **Binary Resolution**:
   - If `TRELLO_E2E_BIN` is set and executable, uses it directly.
   - Otherwise compiles once per pytest session into a session-scoped temporary directory via `CGO_ENABLED=0 go build -o <tmp>/trello-server ./cmd/server`.
2. **Server Profiles**:
   - `standard_server`: `-addr 127.0.0.1:<free_port> -data-dir <tmp> -idle-warning 300 -idle-grace 60 -pbkdf2-iterations 1000 -seed-demo=true -login-rate-limit 0`
   - `fast_idle_server`: `-addr 127.0.0.1:<free_port> -data-dir <tmp> -idle-warning 3 -idle-grace 3 -pbkdf2-iterations 1000 -seed-demo=true -login-rate-limit 0`
   - `rate_limit_server`: `-addr 127.0.0.1:<free_port> -data-dir <tmp> -idle-warning 300 -idle-grace 60 -pbkdf2-iterations 1000 -seed-demo=true -login-rate-limit 5`
   - `no_seed_server`: `-addr 127.0.0.1:<free_port> -data-dir <tmp> -pbkdf2-iterations 1000 -seed-demo=false`
   - `small_upload_server`: `-addr 127.0.0.1:<free_port> -data-dir <tmp> -pbkdf2-iterations 1000 -max-upload-bytes 1024 -login-rate-limit 0` (also tested at 5 MiB boundary)
   - `restartable_server_factory`: spawns/stops/restarts server pointing at the SAME persistent temp `-data-dir`.
3. **Readiness & Cleanup**:
   - Polls `GET /api/health` until HTTP `200` with `{"status": "ok"}` (timeout 10s; dumps captured stdout/stderr on startup failure).
   - Teardown sends `SIGTERM`, waits up to 5s, falls back to `SIGKILL`, and deletes temp `-data-dir` (except when explicitly kept for restart test, then cleaned up at fixture end).
4. **Playwright Browser Harness**:
   - Uses Python `playwright.sync_api` launching `/usr/bin/google-chrome` (`headless=True`, `args=["--no-sandbox", "--disable-gpu"]`), with fallback to Playwright's bundled Chromium if `/usr/bin/google-chrome` is absent.
   - Every browser page fixture installs `page.on("pageerror", ...)` and `page.on("console", ...)` collectors plus dialog interception (`page.on("dialog", ...)`) that FAILS the test if any native browser `alert`/`confirm`/`prompt` ever fires!
   - Resilient opaque-box locators: prioritize ARIA roles (`get_by_role`), labels (`get_by_label`), placeholders, visible text, semantic tags (`header`, `dialog`, `form`, `input[type="file"]`, `a[href]`, `img`), and flexible data/class selectors without coupling to private internal implementation names.

---

## 4. Tier 4 — Real-World Application Scenarios

1. **Scenario 1 — Full Product Sprint Lifecycle (Headless Chrome + API)**:
   Demo login (`examine` / `password`) → create new board & custom columns → create rich cards with sober colors, offline-picked emojis, Markdown (headings/bold/lists/links), structured hyperlinks, uploaded PNG image & cover banner → build 3-level nested task tree & toggle subtasks checking progress rollup → create typed relation (`blocks`) & click jump-to-card navigation → apply multi-criteria filter from header `FilterBar` → reload page confirming persistence → delete card via custom confirmation `<dialog>` → verify zero console/page errors and zero native browser dialogs.
2. **Scenario 2 — Multi-User Team Isolation & Security Gauntlet**:
   Register User A and User B concurrently → User A builds private board with columns, cards, attachments, tasks, and relations → User B attempts GET/PATCH/DELETE/move/upload/relate IDOR across every User A resource (all must return `404` with zero data leaks) → User B attempts cookie-only mutation without CSRF header (`403`), SVG-as-PNG upload (`415`), `javascript:`/`data:` links (`422`), and stored XSS payloads in Markdown (verified neutralized in headless Chrome with `window.__xss === undefined`).
3. **Scenario 3 — Live Accelerated Session Inactivity Workflow (Headless Chrome, `-idle-warning 3 -idle-grace 3`)**:
   Login in headless Chrome → remain idle ~3.2s → verify non-dismissible warning `<dialog>` opens with live ticking countdown → move mouse/press non-confirm key and assert warning does NOT close → click `Continuar sesión` → verify dialog closes, toast appears, and authenticated API/UI actions continue working → remain idle again until warning opens and countdown hits `00:00` → verify automatic logout, transition to AuthView with expiration notice, and backend `401 SESSION_EXPIRED`.
4. **Scenario 4 — Complex Task-Tree & Dependency Graph Workflow**:
   Build a 5-card project dependency graph using `blocks`, `depends_on`, `parent_of`, `relates_to`, and `duplicates` → verify bidirectional inverse projections (`blocked_by`, `required_by`, `child_of`, `duplicated_by`) → attempt 3-node directed cycle (`422 RELATION_CYCLE`) → construct deep multi-level task tree (up to depth 10 accepted, depth 11 rejected `422`), reparent subtasks, attempt reparent cycle (`422 TASK_CYCLE`), complete subtrees with `cascade_children`, verify `task_summary` percentages and filter combinations (`task_status` + `relation_type` + `related_to`).
5. **Scenario 5 — Minimalist Border-Line UI, Header-Only Menu & Feedback Audit (Headless Chrome)**:
   Inspect rendered DOM & computed styles in headless Chrome: verify `<header>` owns brand, board switcher, filter toggle, user email, and logout; verify zero `<aside>`/sidebar navigation; verify `1px` border-line styles and sober muted navy palette; verify zero external CDN network requests; verify custom confirmation & notice `<dialog>`s, toast notifications, and zero native `window.alert`/`confirm`/`prompt`; verify static `web/js/ui/` render-only compliance.
6. **Scenario 6 — Crash-Safe Persistence Across Server Restart**:
   Start server against a dedicated `-data-dir` → create user, board, columns, cards (colors, emojis, markdown, links), upload PNG/JPEG images, build task trees and typed relations → verify `state.json` on disk contains neither raw session tokens nor plaintext passwords → send `SIGTERM` to stop server cleanly → start fresh server instance against the exact same `-data-dir` → verify 100% of data, task summaries, relations, and binary image bytes remain intact and viewable in headless Chrome.

---

## 5. Coverage Thresholds & Quality Gates
- **Feature Coverage**: 38 / 38 features (`F-01`–`F-38`) explicitly mapped and tested (100%).
- **Tier Coverage**: All 4 tiers (`tier1`, `tier2`, `tier3`, `tier4`) populated with deterministic, independent tests; Tier 4 contains 6 distinct end-to-end scenarios.
- **Zero-Defect Test Standards**:
  - `pytest --collect-only e2e/` completes with **0 errors**.
  - `pytest -m harness e2e/` passes 100% offline.
  - Zero `pytest.mark.skip`, `xfail`, or weakened assertions to mask missing features.
  - Zero hardcoded mocks of the Go server inside Tier 1–4 tests (only real compiled `./bin/trello-server` process).
  - Zero console errors, zero uncaught `pageerror`, and zero native `alert`/`confirm`/`prompt` permitted in browser tests.
  - Clean workspace hygiene: all temporary files/data-dirs created in `tempfile` / pytest `tmp_path` and removed on teardown.

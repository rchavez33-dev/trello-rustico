import test from 'node:test';
import assert from 'node:assert/strict';

import { parseErrorPayload, ApiError } from '../js/core/errors.js';
import { createHttpClient } from '../js/core/httpClient.js';
import { createSessionGuard, formatCountdown } from '../js/core/sessionGuard.js';
import { createToastManager } from '../js/core/toastManager.js';
import { createDialogManager } from '../js/core/dialogManager.js';
import { renderMarkdown, isSafeHtml, sanitizeUrl } from '../js/core/markdown.js';
import { resolveShortcodes, searchEmojis } from '../js/core/emoji.js';
import { computeTaskSummary, findTaskById } from '../js/core/taskTree.js';
import { normalizeCardColor } from '../js/core/cardColors.js';
import { getRelationDisplayLabel } from '../js/core/relations.js';
import { buildFilterQueryString, countActiveFilters } from '../js/core/filters.js';
import { validateImageFile } from '../js/core/imageValidator.js';

test('parseErrorPayload parses uniform API error envelope', () => {
  const err = parseErrorPayload(422, {
    error: { code: 'VALIDATION_ERROR', message: 'Título requerido', details: { title: 'required' }, request_id: 'req_1' },
  });
  assert.ok(err instanceof ApiError);
  assert.equal(err.status, 422);
  assert.equal(err.code, 'VALIDATION_ERROR');
  assert.equal(err.message, 'Título requerido');
  assert.equal(err.requestId, 'req_1');
});

test('httpClient sends CSRF header and triggers onSessionExpired on 401 SESSION_EXPIRED', async () => {
  let capturedInit = null;
  let expiredCalled = false;
  const http = createHttpClient({
    fetchFn: async (_url, init) => {
      capturedInit = init;
      return {
        ok: false,
        status: 401,
        headers: { get: () => 'application/json' },
        json: async () => ({ error: { code: 'SESSION_EXPIRED', message: 'Expirada' } }),
      };
    },
    onSessionExpired: () => { expiredCalled = true; },
  });

  await assert.rejects(() => http.post('/api/boards', { title: 'Test' }), (e) => e.code === 'SESSION_EXPIRED');
  assert.equal(capturedInit.headers['X-Requested-With'], 'XMLHttpRequest');
  assert.equal(expiredCalled, true);
});

test('sessionGuard transitions ACTIVE -> WARNING (5m) -> EXPIRED (6m) and ignores passive activity in WARNING', () => {
  let now = Date.parse('2026-12-28T12:00:00Z');
  let expired = false;
  const guard = createSessionGuard({
    nowFn: () => now,
    setIntervalFn: () => 1,
    clearIntervalFn: () => {},
    onExpire: () => { expired = true; },
  });

  guard.syncFromServer({
    server_now: '2026-12-28T12:00:00Z',
    warn_at: '2026-12-28T12:05:00Z',
    expires_at: '2026-12-28T12:06:00Z',
    idle_warning_seconds: 300,
    idle_grace_seconds: 60,
  });

  assert.equal(guard.getSnapshot().state, 'ACTIVE');
  assert.equal(formatCountdown(60), '01:00');

  // Advance to 5 minutes -> WARNING with 01:00 countdown
  now = Date.parse('2026-12-28T12:05:00Z');
  guard.tick();
  assert.equal(guard.getSnapshot().state, 'WARNING');
  assert.equal(guard.getSnapshot().countdownText, '01:00');

  // Passive activity MUST NOT dismiss WARNING
  assert.equal(guard.recordActivity(), false);
  assert.equal(guard.getSnapshot().state, 'WARNING');

  // Advance 30s -> 00:30
  now = Date.parse('2026-12-28T12:05:30Z');
  guard.tick();
  assert.equal(guard.getSnapshot().countdownText, '00:30');

  // Advance to 6 minutes -> EXPIRED
  now = Date.parse('2026-12-28T12:06:00Z');
  guard.tick();
  assert.equal(guard.getSnapshot().state, 'EXPIRED');
  assert.equal(expired, true);
});

test('toastManager caps at maxToasts and supports dismiss', () => {
  const tm = createToastManager({ maxToasts: 2, setTimeoutFn: () => 1, clearTimeoutFn: () => {} });
  const id1 = tm.info('A');
  tm.success('B');
  tm.error('C');
  assert.equal(tm.getToasts().length, 2);
  assert.equal(tm.getToasts().some((t) => t.id === id1), false);
});

test('dialogManager resolves confirm and cancel promises', async () => {
  const dm = createDialogManager();
  const p1 = dm.confirm({ title: 'Delete', message: 'Sure?', danger: true });
  assert.equal(dm.getDialog().danger, true);
  dm.accept();
  assert.equal(await p1, true);

  const p2 = dm.confirm({ title: 'Delete', message: 'Sure?' });
  dm.cancel();
  assert.equal(await p2, false);
});

test('markdown neutralizes XSS payloads and renders safe links & shortcodes', () => {
  const rendered = renderMarkdown('# Título :rocket:\n<script>alert(1)</script>\n[XSS](javascript:alert(1))\n[Go](https://go.dev)');
  assert.equal(isSafeHtml(rendered), true);
  assert.equal(rendered.html.includes('<script>'), false);
  assert.equal(rendered.html.includes('javascript:'), false);
  assert.ok(rendered.html.includes('🚀'));
  assert.ok(rendered.html.includes('href="https://go.dev"'));
  assert.ok(rendered.html.includes('rel="noopener noreferrer"'));
  assert.equal(sanitizeUrl('javascript:alert(1)'), null);
  assert.equal(sanitizeUrl('data:text/html,<script>'), null);
});

test('emoji, taskTree, cardColors, relations, filters, and imageValidator work atomically', () => {
  assert.equal(resolveShortcodes('Listo :check:'), 'Listo ✅');
  assert.ok(searchEmojis('bug').length > 0);

  const tree = [{ id: '1', completed: true, children: [{ id: '2', completed: false, children: [] }] }];
  assert.deepEqual(computeTaskSummary(tree), { total: 2, completed: 1, percent: 50 });
  assert.equal(findTaskById(tree, '2').id, '2');

  assert.equal(normalizeCardColor('NAVY'), 'navy');
  assert.equal(normalizeCardColor('neon'), 'none');
  assert.equal(getRelationDisplayLabel('blocked_by'), 'Bloqueada por');

  const f = { q: 'api', color: 'navy', emoji: '' };
  assert.equal(countActiveFilters(f), 2);
  assert.equal(buildFilterQueryString(f), 'q=api&color=navy');

  assert.equal(validateImageFile({ size: 100, type: 'image/png' }).ok, true);
  assert.equal(validateImageFile({ size: 100, type: 'image/svg+xml' }).ok, false);
  assert.equal(validateImageFile({ size: 10 * 1024 * 1024, type: 'image/png' }).ok, false);
});

/**
 * Deterministic 5-minute inactivity + 1-minute countdown session guard (DOM-free).
 *
 * States: 'IDLE' | 'ACTIVE' | 'WARNING' | 'EXPIRED'
 * Once in 'WARNING', passive user activity MUST NOT dismiss the warning dialog.
 */
export function formatCountdown(seconds) {
  const s = Math.max(0, Math.ceil(Number(seconds) || 0));
  const mm = String(Math.floor(s / 60)).padStart(2, '0');
  const ss = String(s % 60).padStart(2, '0');
  return `${mm}:${ss}`;
}

export function createSessionGuard({
  nowFn = () => Date.now(),
  setIntervalFn = (fn, ms) => globalThis.setInterval(fn, ms),
  clearIntervalFn = (id) => globalThis.clearInterval(id),
  tickMs = 250,
  onChange = () => {},
  onExpire = () => {},
} = {}) {
  let state = 'IDLE';
  let idleWarningMs = 300_000;
  let idleGraceMs = 60_000;
  let warnAtMs = 0;
  let expiresAtMs = 0;
  let timerId = null;
  let lastNotifiedKey = '';

  function snapshot() {
    const now = nowFn();
    const totalRemainingSec = state === 'IDLE' || state === 'EXPIRED'
      ? 0
      : Math.max(0, Math.ceil((expiresAtMs - now) / 1000));
    const graceRemainingSec = state === 'WARNING'
      ? Math.max(0, Math.ceil((expiresAtMs - now) / 1000))
      : Math.ceil(idleGraceMs / 1000);
    const graceTotalSec = Math.max(1, Math.ceil(idleGraceMs / 1000));
    const progress = state === 'WARNING'
      ? Math.max(0, Math.min(1, (expiresAtMs - now) / Math.max(1, idleGraceMs)))
      : 1;

    return {
      state,
      remainingSeconds: totalRemainingSec,
      graceRemainingSeconds: graceRemainingSec,
      countdownText: formatCountdown(graceRemainingSec),
      graceTotalSeconds: graceTotalSec,
      progress,
      warnAtMs,
      expiresAtMs,
    };
  }

  function emit(force = false) {
    const snap = snapshot();
    const key = `${snap.state}:${snap.graceRemainingSeconds}:${snap.remainingSeconds}`;
    if (force || key !== lastNotifiedKey) {
      lastNotifiedKey = key;
      onChange(snap);
    }
  }

  function stopTimer() {
    if (timerId !== null) {
      clearIntervalFn(timerId);
      timerId = null;
    }
  }

  function ensureTimer() {
    if (timerId === null) {
      timerId = setIntervalFn(tick, tickMs);
    }
  }

  function syncFromServer(sessionInfo) {
    if (!sessionInfo) return;
    const now = nowFn();
    const serverNow = Date.parse(sessionInfo.server_now);
    const serverWarnAt = Date.parse(sessionInfo.warn_at);
    const serverExpiresAt = Date.parse(sessionInfo.expires_at);
    const offset = Number.isFinite(serverNow) ? (now - serverNow) : 0;

    if (Number.isFinite(sessionInfo.idle_warning_seconds) && sessionInfo.idle_warning_seconds > 0) {
      idleWarningMs = sessionInfo.idle_warning_seconds * 1000;
    }
    if (Number.isFinite(sessionInfo.idle_grace_seconds) && sessionInfo.idle_grace_seconds > 0) {
      idleGraceMs = sessionInfo.idle_grace_seconds * 1000;
    }

    warnAtMs = Number.isFinite(serverWarnAt) ? serverWarnAt + offset : now + idleWarningMs;
    expiresAtMs = Number.isFinite(serverExpiresAt) ? serverExpiresAt + offset : warnAtMs + idleGraceMs;

    if (now >= expiresAtMs) {
      state = 'EXPIRED';
      stopTimer();
      emit(true);
      onExpire();
      return;
    }

    state = now >= warnAtMs ? 'WARNING' : 'ACTIVE';
    ensureTimer();
    emit(true);
  }

  function recordActivity() {
    // Passive user activity ONLY resets timers in ACTIVE state, never in WARNING/EXPIRED.
    if (state !== 'ACTIVE') {
      return false;
    }
    const now = nowFn();
    warnAtMs = now + idleWarningMs;
    expiresAtMs = warnAtMs + idleGraceMs;
    emit(false);
    return true;
  }

  function tick() {
    if (state === 'IDLE' || state === 'EXPIRED') {
      stopTimer();
      return;
    }
    const now = nowFn();
    if (now >= expiresAtMs) {
      state = 'EXPIRED';
      stopTimer();
      emit(true);
      onExpire();
      return;
    }
    if (state === 'ACTIVE' && now >= warnAtMs) {
      state = 'WARNING';
      emit(true);
      return;
    }
    emit(false);
  }

  function stop() {
    stopTimer();
    state = 'IDLE';
    warnAtMs = 0;
    expiresAtMs = 0;
    emit(true);
  }

  return {
    syncFromServer,
    recordActivity,
    tick,
    stop,
    getSnapshot: snapshot,
  };
}

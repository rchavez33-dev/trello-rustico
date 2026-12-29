import { ApiError, parseErrorPayload } from './errors.js';

/**
 * DOM-free HTTP client speaking the Trello Rústico REST contract.
 */
export function createHttpClient({ fetchFn = globalThis.fetch, baseUrl = '', onSessionExpired = null, onActivity = null } = {}) {
  async function request(method, path, { body, isFormData = false, skipActivity = false } = {}) {
    const headers = {
      'X-Requested-With': 'XMLHttpRequest',
      'Accept': 'application/json',
    };
    const init = {
      method,
      headers,
      credentials: 'same-origin',
    };

    if (body !== undefined) {
      if (isFormData) {
        init.body = body;
      } else {
        headers['Content-Type'] = 'application/json';
        init.body = JSON.stringify(body);
      }
    }

    let resp;
    try {
      resp = await fetchFn(`${baseUrl}${path}`, init);
    } catch (networkErr) {
      throw new ApiError({
        status: 0,
        code: 'NETWORK_ERROR',
        message: 'No se pudo conectar con el servidor',
      });
    }

    let payload = null;
    const contentType = resp.headers?.get?.('content-type') || '';
    if (contentType.includes('application/json')) {
      try {
        payload = await resp.json();
      } catch {
        payload = null;
      }
    }

    if (!resp.ok) {
      const apiErr = parseErrorPayload(resp.status, payload);
      if (resp.status === 401 && apiErr.code === 'SESSION_EXPIRED' && typeof onSessionExpired === 'function') {
        onSessionExpired(apiErr);
      }
      throw apiErr;
    }

    if (!skipActivity && typeof onActivity === 'function') {
      onActivity(payload?.session || null);
    }

    return payload;
  }

  return {
    get: (path, opts) => request('GET', path, opts),
    post: (path, body, opts) => request('POST', path, { ...opts, body }),
    patch: (path, body, opts) => request('PATCH', path, { ...opts, body }),
    del: (path, opts) => request('DELETE', path, opts),
    upload: (path, formData, opts) => request('POST', path, { ...opts, body: formData, isFormData: true }),
  };
}

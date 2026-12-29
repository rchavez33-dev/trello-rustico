/**
 * DOM-free authentication API service.
 */
export function createAuthService(http) {
  return {
    register: ({ email, password, name = '' }) =>
      http.post('/api/auth/register', { email, password, name }),

    login: ({ email, password }) =>
      http.post('/api/auth/login', { email, password }),

    logout: () =>
      http.post('/api/auth/logout', undefined, { skipActivity: true }),

    me: ({ peek = false } = {}) =>
      http.get(peek ? '/api/auth/me?peek=1' : '/api/auth/me', { skipActivity: peek }),

    session: () =>
      http.get('/api/auth/session', { skipActivity: true }),

    extend: () =>
      http.post('/api/auth/extend'),
  };
}

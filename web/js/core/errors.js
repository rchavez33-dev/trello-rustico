/**
 * Structured API & application error normalization (DOM-free).
 */
export class ApiError extends Error {
  constructor({ status = 0, code = 'UNKNOWN_ERROR', message = 'Ocurrió un error inesperado', details = null, requestId = '' } = {}) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
    this.requestId = requestId;
  }
}

export function parseErrorPayload(status, payload) {
  if (payload && typeof payload === 'object' && payload.error && typeof payload.error === 'object') {
    const e = payload.error;
    return new ApiError({
      status,
      code: typeof e.code === 'string' && e.code ? e.code : 'API_ERROR',
      message: typeof e.message === 'string' && e.message ? e.message : fallbackMessage(status),
      details: e.details && typeof e.details === 'object' ? e.details : null,
      requestId: typeof e.request_id === 'string' ? e.request_id : '',
    });
  }
  return new ApiError({
    status,
    code: status >= 500 ? 'INTERNAL_ERROR' : 'HTTP_ERROR',
    message: fallbackMessage(status),
  });
}

export function normalizeError(err) {
  if (err instanceof ApiError) {
    return err;
  }
  if (err && typeof err === 'object' && typeof err.message === 'string') {
    return new ApiError({
      status: typeof err.status === 'number' ? err.status : 0,
      code: typeof err.code === 'string' ? err.code : 'CLIENT_ERROR',
      message: err.message,
    });
  }
  return new ApiError({ message: String(err || 'Error desconocido') });
}

function fallbackMessage(status) {
  switch (status) {
    case 400: return 'Solicitud inválida';
    case 401: return 'Sesión no autorizada o expirada';
    case 403: return 'No tienes permiso para realizar esta acción';
    case 404: return 'Recurso no encontrado';
    case 409: return 'El recurso ya existe o entra en conflicto';
    case 413: return 'El archivo excede el tamaño máximo permitido';
    case 415: return 'Tipo de archivo no soportado';
    case 422: return 'Verifica los datos ingresados';
    case 429: return 'Demasiados intentos; espera un momento';
    default: return status >= 500 ? 'Error interno del servidor' : 'Error de conexión con el servidor';
  }
}

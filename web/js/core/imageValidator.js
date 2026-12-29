/**
 * Client-side image attachment validator (DOM-free).
 */
export const ALLOWED_IMAGE_MIMES = new Set([
  'image/png',
  'image/jpeg',
  'image/gif',
  'image/webp',
]);

export const DEFAULT_MAX_UPLOAD_BYTES = 5 * 1024 * 1024;

export function validateImageFile(file, maxBytes = DEFAULT_MAX_UPLOAD_BYTES) {
  if (!file) {
    return { ok: false, message: 'Selecciona una imagen para subir' };
  }
  if (file.size <= 0) {
    return { ok: false, message: 'El archivo seleccionado está vacío' };
  }
  if (file.size > maxBytes) {
    const maxMb = (maxBytes / (1024 * 1024)).toFixed(1);
    return { ok: false, message: `La imagen supera el límite máximo de ${maxMb} MB` };
  }
  if (file.type && !ALLOWED_IMAGE_MIMES.has(file.type.toLowerCase())) {
    return { ok: false, message: 'Solo se permiten imágenes PNG, JPEG, GIF o WEBP' };
  }
  return { ok: true, message: '' };
}

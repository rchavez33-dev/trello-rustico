import { el } from './dom.js';

/**
 * Render-only Login / Registration view.
 */
export function renderAuthView(props, handlers) {
  const { mode = 'login', loading = false, errorMessage = '', noticeMessage = '' } = props;
  const isRegister = mode === 'register';

  let emailInput;
  let passwordInput;
  let nameInput;

  const form = el(
    'form',
    {
      dataset: { testid: isRegister ? 'register-form' : 'login-form' },
      onSubmit: (e) => {
        e.preventDefault();
        if (isRegister) {
          handlers.onRegister?.({
            email: emailInput.value.trim(),
            password: passwordInput.value,
            name: nameInput ? nameInput.value.trim() : '',
          });
        } else {
          handlers.onLogin?.({
            email: emailInput.value.trim(),
            password: passwordInput.value,
          });
        }
      },
    },
    isRegister
      ? el(
          'div',
          { className: 'field' },
          el('label', { className: 'field-label', for: 'auth-name' }, 'Nombre (opcional)'),
          (nameInput = el('input', {
            id: 'auth-name',
            name: 'name',
            type: 'text',
            className: 'input',
            placeholder: 'Tu nombre',
            autocomplete: 'name',
          }))
        )
      : null,
    el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label', for: 'auth-email' }, 'Correo electrónico'),
      (emailInput = el('input', {
        id: 'auth-email',
        name: 'email',
        type: isRegister ? 'email' : 'text',
        className: 'input',
        placeholder: isRegister ? 'usuario@dominio.com' : 'examine',
        required: true,
        autocomplete: 'username',
        dataset: { testid: 'auth-email-input' },
      }))
    ),
    el(
      'div',
      { className: 'field' },
      el('label', { className: 'field-label', for: 'auth-password' }, 'Contraseña'),
      (passwordInput = el('input', {
        id: 'auth-password',
        name: 'password',
        type: 'password',
        className: 'input',
        placeholder: '••••••••',
        required: true,
        minlength: isRegister ? '6' : undefined,
        autocomplete: isRegister ? 'new-password' : 'current-password',
        dataset: { testid: 'auth-password-input' },
      }))
    ),
    errorMessage ? el('p', { className: 'field-error', role: 'alert', dataset: { testid: 'auth-error' } }, errorMessage) : null,
    el(
      'button',
      {
        type: 'submit',
        className: 'btn btn-primary',
        style: { width: '100%', marginTop: '6px' },
        disabled: loading,
        dataset: { testid: 'auth-submit-btn' },
      },
      loading ? 'Procesando…' : isRegister ? 'Crear cuenta' : 'Iniciar sesión'
    )
  );

  return el(
    'section',
    { className: 'auth-container', 'aria-label': 'Autenticación' },
    el(
      'div',
      { className: 'auth-card' },
      el('h1', { style: { fontSize: '18px', color: 'var(--accent-900)' } }, 'Trello Rústico'),
      el('p', { className: 'muted', style: { fontSize: '13px', marginTop: '4px' } }, 'Gestión Kanban minimalista controlada por API'),
      noticeMessage
        ? el('div', { className: 'auth-hint', role: 'status', dataset: { testid: 'auth-notice' } }, noticeMessage)
        : null,
      el(
        'div',
        { className: 'auth-tabs', role: 'tablist' },
        el(
          'button',
          {
            type: 'button',
            role: 'tab',
            className: `auth-tab ${!isRegister ? 'is-active' : ''}`,
            'aria-selected': String(!isRegister),
            dataset: { testid: 'tab-login' },
            onClick: () => handlers.onSwitchMode?.('login'),
          },
          'Iniciar sesión'
        ),
        el(
          'button',
          {
            type: 'button',
            role: 'tab',
            className: `auth-tab ${isRegister ? 'is-active' : ''}`,
            'aria-selected': String(isRegister),
            dataset: { testid: 'tab-register' },
            onClick: () => handlers.onSwitchMode?.('register'),
          },
          'Registrarse'
        )
      ),
      form,
      !isRegister
        ? el(
            'div',
            { className: 'auth-hint' },
            'Cuenta demo: ',
            el('strong', null, 'examine'),
            ' / ',
            el('strong', null, 'password')
          )
        : null
    )
  );
}

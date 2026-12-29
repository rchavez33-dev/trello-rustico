# Trello Rústico (Go + Native ES Modules)

Aplicación Kanban completa tipo Trello construida con **Go 1.24 (biblioteca estándar, cero dependencias externas)** y un frontend modular con **ES Modules nativos + CSS puro** embebido en un solo binario (`//go:embed`).

## Características principales

- **Autenticación y sesión (5 min + 1 min de gracia):**
  - Registro e inicio de sesión con hash PBKDF2-HMAC-SHA256 (`crypto/pbkdf2`) y tokens SHA-256 en cookie `HttpOnly; SameSite=Lax` o `Authorization: Bearer`.
  - Cuenta demo precargada: usuario **`examine`** (o `examine@example.com`) / contraseña **`password`**.
  - Aviso automático a los **5 minutos** de inactividad con diálogo no descartable, **cuenta regresiva de 1 minuto** (`01:00` → `00:00`), barra de progreso y botones para extender o cerrar sesión.
- **Diseño minimalista border-line:**
  - Líneas estructurales de `1px`, superficies limpias, acento azul rey/marino sobrio (`#162A45`, `#243F63`, `#2F507A`, `#476891`) y menú global ubicado únicamente en el `<header>` (sin barras laterales).
- **Arquitectura atómica y modular:**
  - Backend acíclico en `internal/{config,domain,store,auth,board,card,attachment,tasktree,relation,filter,httpapi}` con persistencia atómica JSON (`temp → fsync → rename`) y almacenamiento confinado de imágenes con `os.Root`.
  - Frontend separado en `web/js/core/` (lógica pura sin DOM), `web/js/app/` (acciones y estado) y `web/js/ui/` (componentes estrictamente de renderizado, verificados por `web/tests/architecture.test.js`).
- **Control total por API REST (`/api/*`) + manejo de errores:**
  - Respuestas de error uniformes `{error: {code, message, details, request_id}}`, toasts de notificación accesibles y diálogos nativos `<dialog>` para confirmaciones y avisos.
- **Tarjetas enriquecidas:**
  - **Imágenes adjuntas** (validación por magic bytes + `image.DecodeConfig` para PNG/JPEG/GIF/WEBP, portada y vista ampliada).
  - **Markdown** con pestañas Editar / Vista previa y sanitización escape-first contra XSS.
  - **Hipervínculos** estructurados y en Markdown (`http://`, `https://`, `mailto:`).
  - **Emojis** con selector offline por categorías y `:shortcodes:`.
  - **Colores por tarjeta** (paleta sobria de 8 acentos).
  - **Árboles de tareas** jerárquicos (hasta 10 niveles con cascada y progreso).
  - **Relaciones tipadas** entre tarjetas (`blocks`, `depends_on`, `parent_of`, `duplicates`, `relates_to`) con detección de ciclos y vista bidireccional.
  - **Filtros combinables** por texto, columna, color, emoji, imágenes, enlaces, estado de tareas y relaciones.

## Requisitos

- Go 1.24+
- Node.js 22+ (opcional, solo para correr las pruebas unitarias del frontend)

## Ejecutar localmente

```bash
git clone https://github.com/rchavez33-dev/trello-rustico.git
cd trello-rustico
go run ./cmd/server
```

El servidor inicia por defecto en `http://127.0.0.1:8080`.

### Opciones de configuración (banderas CLI o variables de entorno)

- `-addr` / `TRELLO_ADDR` (default: `127.0.0.1:8080`)
- `-data-dir` / `TRELLO_DATA_DIR` (default: `./data`)
- `-idle-warning` / `TRELLO_IDLE_WARNING_SECONDS` (default: `300` — 5 min)
- `-idle-grace` / `TRELLO_IDLE_GRACE_SECONDS` (default: `60` — 1 min)
- `-max-upload-bytes` / `TRELLO_MAX_UPLOAD_BYTES` (default: `5242880` — 5 MiB)

## Pruebas y compilación

```bash
# Pruebas backend con detector de carreras
go vet ./...
go test -race -count=1 ./...

# Pruebas frontend (lógica pura y verificación de frontera render-only)
node --test web/tests/*.test.js

# Compilar binario único sin dependencias
CGO_ENABLED=0 go build -o ./bin/trello-server ./cmd/server
```

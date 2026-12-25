#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TIER="all"
BIN_PATH="${TRELLO_E2E_BIN:-}"
EXTRA_ARGS=()

usage() {
  cat <<'EOF'
Usage: ./e2e/run_e2e.sh [--tier <1|2|3|4|all|harness>] [--bin <path>] [-- <pytest args...>]

Options:
  --tier <value>   Test tier to run: 1, 2, 3, 4, all (default), or harness
  --bin <path>     Path to pre-built trello-server binary (sets TRELLO_E2E_BIN)
  -h, --help       Show this help message
  Any additional arguments are forwarded directly to pytest (e.g., -v, -k, --collect-only).
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --tier)
      if [[ $# -lt 2 ]]; then
        echo "Error: --tier requires an argument (1|2|3|4|all|harness)" >&2
        exit 2
      fi
      TIER="$2"
      shift 2
      ;;
    --tier=*)
      TIER="${1#*=}"
      shift
      ;;
    --bin)
      if [[ $# -lt 2 ]] || [[ -z "$2" ]]; then
        echo "Error: --bin requires a non-empty binary path" >&2
        exit 2
      fi
      BIN_PATH="$2"
      shift 2
      ;;
    --bin=*)
      BIN_PATH="${1#*=}"
      if [[ -z "$BIN_PATH" ]]; then
        echo "Error: --bin requires a non-empty binary path" >&2
        exit 2
      fi
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    --)
      shift
      EXTRA_ARGS+=("$@")
      break
      ;;
    *)
      EXTRA_ARGS+=("$1")
      shift
      ;;
  esac
done

case "$TIER" in
  1)
    MARKER_EXPR="tier1"
    ;;
  2)
    MARKER_EXPR="tier2"
    ;;
  3)
    MARKER_EXPR="tier3"
    ;;
  4)
    MARKER_EXPR="tier4"
    ;;
  all)
    MARKER_EXPR="tier1 or tier2 or tier3 or tier4"
    ;;
  harness)
    MARKER_EXPR="harness"
    ;;
  *)
    echo "Error: invalid --tier '$TIER'. Expected one of: 1, 2, 3, 4, all, harness" >&2
    exit 2
    ;;
esac

if [[ -n "$BIN_PATH" ]]; then
  export TRELLO_E2E_BIN="$BIN_PATH"
fi

# Prefer pyenv python3 (has compiled playwright/greenlet C extensions) paired with pipx pure-Python pytest.
PYTHON_BIN=""
if [[ -x "/opt/pyenv/shims/python3" ]]; then
  PYTHON_BIN="/opt/pyenv/shims/python3"
elif command -v python3 >/dev/null 2>&1; then
  PYTHON_BIN="$(command -v python3)"
else
  echo "Error: python3 not found in PATH" >&2
  exit 1
fi

PYTEST_SITE="/opt/pipx/venvs/pytest/lib/python3.12/site-packages"
if ! "$PYTHON_BIN" -c "import pytest" 2>/dev/null; then
  if [[ -d "$PYTEST_SITE" ]]; then
    export PYTHONPATH="${PYTEST_SITE}${PYTHONPATH:+:$PYTHONPATH}"
  elif command -v pytest >/dev/null 2>&1; then
    PYTEST_SHEBANG="$(head -n 1 "$(command -v pytest)" | sed 's/^#!//')"
    if [[ -n "$PYTEST_SHEBANG" ]] && [[ -x "$PYTEST_SHEBANG" ]]; then
      DETECTED_SITE="$("$PYTEST_SHEBANG" -c 'import sysconfig; print(sysconfig.get_path("purelib"))' 2>/dev/null || true)"
      if [[ -n "$DETECTED_SITE" ]] && [[ -d "$DETECTED_SITE" ]]; then
        export PYTHONPATH="${DETECTED_SITE}${PYTHONPATH:+:$PYTHONPATH}"
      fi
    fi
  fi
fi

export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-/opt/ms-playwright}"

exec "$PYTHON_BIN" -m pytest \
  -c "$SCRIPT_DIR/pytest.ini" \
  -m "$MARKER_EXPR" \
  "$SCRIPT_DIR" \
  "${EXTRA_ARGS[@]}"

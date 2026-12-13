#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR"

if [ -f .env ]; then
  set -a
  # shellcheck disable=SC1091
  source .env
  set +a
fi

BACKEND_PORT="${BACKEND_PORT:-8000}"
FRONTEND_PORT="${FRONTEND_PORT:-3000}"
OLLAMA_BASE_URL="${OLLAMA_BASE_URL:-http://localhost:11434}"
OCR_MODEL="${OCR_MODEL:-glm-ocr}"
COURSE_DIR="${COURSE_DIR:-$ROOT_DIR/course-dir}"

mkdir -p "$ROOT_DIR/data/uploads/crops" "$ROOT_DIR/data/uploads/submissions" "$ROOT_DIR/data/uploads/slices" "$ROOT_DIR/data/uploads/media" "$ROOT_DIR/skills"

echo "=== Cognity Go + Next.js Native Launcher ==="
echo "COURSE_DIR: $COURSE_DIR"
echo "DATA_DIR:   $ROOT_DIR/data"

# 1. Check local Ollama / glm-ocr availability ($0 OCR worker)
if curl -fsS --max-time 2 "$OLLAMA_BASE_URL/api/tags" >/dev/null 2>&1; then
  if curl -fsS --max-time 2 "$OLLAMA_BASE_URL/api/tags" | grep -q "\"$OCR_MODEL"; then
    echo "[OK] Local Ollama online with $OCR_MODEL ($0 OCR ready)"
  else
    echo "[WARN] Ollama online at $OLLAMA_BASE_URL, but '$OCR_MODEL' not pulled yet (run: ollama pull $OCR_MODEL)"
  fi
else
  echo "[INFO] Local Ollama not detected at $OLLAMA_BASE_URL (PyMuPDF text fallback active)"
fi

# 2. Ensure optional Python worker venv exists (SymPy + PyMuPDF)
cd "$ROOT_DIR/backend"
if [ ! -x ".venv/bin/python" ] && command -v python3 >/dev/null 2>&1; then
  if command -v uv >/dev/null 2>&1; then
    uv venv --python 3.12 .venv
    uv pip install --python .venv/bin/python -r workers/requirements.txt
  fi
fi

# 3. Build Go backend binary & run idempotent course_sync
echo "Building Go backend..."
go build -o "$ROOT_DIR/backend/cognity-server" ./cmd/server

echo "Running idempotent course_sync..."
COURSE_DIR="$COURSE_DIR" "$ROOT_DIR/backend/cognity-server" --sync-only

# 4. Prepare frontend dependencies
cd "$ROOT_DIR/frontend"
if [ ! -d node_modules ]; then
  npm install
fi

# 5. Launch Go backend & Next.js frontend with clean shutdown trap
cleanup() {
  echo "Shutting down Cognity services..."
  kill "${BACK_PID:-}" "${FRONT_PID:-}" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

cd "$ROOT_DIR/backend"
HOST=127.0.0.1 PORT="$BACKEND_PORT" COURSE_DIR="$COURSE_DIR" "$ROOT_DIR/backend/cognity-server" &
BACK_PID=$!

cd "$ROOT_DIR/frontend"
if [ "${COGNITY_DEV:-false}" = "true" ]; then
  BACKEND_INTERNAL_URL="http://127.0.0.1:$BACKEND_PORT" FRONTEND_PORT="$FRONTEND_PORT" npm run dev &
else
  npm run build
  BACKEND_INTERNAL_URL="http://127.0.0.1:$BACKEND_PORT" npx next start -H 127.0.0.1 -p "$FRONTEND_PORT" &
fi
FRONT_PID=$!

echo "Backend (Go): http://127.0.0.1:$BACKEND_PORT"
echo "Frontend:     http://127.0.0.1:$FRONTEND_PORT"
wait

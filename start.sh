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

echo "=== Cognity (Kognity-Clone) Native Launcher ==="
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

# 2. Prepare Python backend virtualenv
cd "$ROOT_DIR/backend"
if [ ! -x ".venv/bin/python" ]; then
  if command -v uv >/dev/null 2>&1; then
    uv venv --python 3.12 .venv
    uv pip install --python .venv/bin/python -e .
  else
    python3 -m venv .venv
    .venv/bin/pip install --upgrade pip
    .venv/bin/pip install -e .
  fi
fi

# 3. Run idempotent course_sync before serving
echo "Running idempotent course_sync..."
COURSE_DIR="$COURSE_DIR" .venv/bin/python -c "
import asyncio
from app.db import init_db, open_db
from app.services.course_sync import sync_courses_from_dir
async def run():
    await init_db()
    db = await open_db()
    try:
        stats = await sync_courses_from_dir(db, auto_crop_pdfs=True)
        print('[course_sync]', stats)
    finally:
        await db.close()
asyncio.run(run())
"

# 4. Prepare frontend dependencies
cd "$ROOT_DIR/frontend"
if [ ! -d node_modules ]; then
  npm install
fi

# 5. Launch backend & frontend with clean shutdown trap
cleanup() {
  echo "Shutting down Cognity services..."
  kill "${BACK_PID:-}" "${FRONT_PID:-}" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

cd "$ROOT_DIR/backend"
COURSE_DIR="$COURSE_DIR" .venv/bin/uvicorn app.main:app --host 127.0.0.1 --port "$BACKEND_PORT" --loop uvloop --http httptools &
BACK_PID=$!

cd "$ROOT_DIR/frontend"
BACKEND_INTERNAL_URL="http://127.0.0.1:$BACKEND_PORT" FRONTEND_PORT="$FRONTEND_PORT" npm run dev &
FRONT_PID=$!

echo "Backend:  http://127.0.0.1:$BACKEND_PORT"
echo "Frontend: http://127.0.0.1:$FRONTEND_PORT"
wait

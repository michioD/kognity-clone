#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEPLOY=false

if [ "${1:-}" = "--deploy" ]; then
  DEPLOY=true
fi

echo "=== 1. Backend Go Test Suite ==="
cd "$ROOT_DIR/backend"
go test -v ./...
go build ./cmd/server

echo "=== 2. Frontend Typecheck & Production Build ==="
cd "$ROOT_DIR/frontend"
npm run typecheck
npm run build

echo "=== 3. Docker Compose Config Validation ==="
cd "$ROOT_DIR"
if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
  docker compose config --quiet
  echo "[OK] docker-compose.yml valid"
else
  echo "[SKIP] docker compose plugin not available locally"
fi

if [ "$DEPLOY" = true ]; then
  echo "=== 4. Deploying to t480 ==="
  rsync -avz --delete \
    --exclude '.git' \
    --exclude '.venv' \
    --exclude 'node_modules' \
    --exclude '.next' \
    --exclude 'data' \
    --exclude '.env' \
    --exclude '__pycache__' \
    --exclude '.pytest_cache' \
    "$ROOT_DIR/" t480:~/homelab/kognity-clone/

  ssh t480 '
    set -e
    cd ~/homelab/kognity-clone
    mkdir -p data/uploads/crops data/uploads/submissions
    docker compose up -d --build
    curl -fsS http://127.0.0.1:8096/api/health
    echo ""
  '
fi

echo "=== CI/CD Pipeline Complete ==="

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

if [ "$DEPLOY" = true ]; then
  echo "=== 4. Deploying to t480 ==="
  rsync -avz \
    --exclude '.git' \
    --exclude '.venv' \
    --exclude 'node_modules' \
    --exclude '.next' \
    --exclude 'data' \
    --exclude '.env' \
    --exclude '__pycache__' \
    --exclude '.pytest_cache' \
    "$ROOT_DIR/" t480:~/homelab/kognity-clone/

  ssh t480 'cd ~/homelab/kognity-clone && bash scripts/deploy-native.sh'

fi

echo "=== CI/CD Pipeline Complete ==="

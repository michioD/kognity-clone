#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export PATH="$HOME/.local/opt/go1.26.1/bin:$HOME/.local/opt/node22/bin:$HOME/.local/bin:$PATH"
BACKEND_PORT="${BACKEND_PORT:-18096}"
FRONTEND_PORT="${FRONTEND_PORT:-8096}"
if [ "${SKIP_BUILD:-0}" != 1 ]; then
  cd "$ROOT_DIR/backend"
  go build -o cognity-server ./cmd/server
  if [ ! -x .venv/bin/python ]; then python3 -m venv .venv; fi
  .venv/bin/pip install -r workers/requirements.txt
  cd "$ROOT_DIR/frontend"
  if [ ! -x node_modules/.bin/next ] || ! sha256sum --check --status .deps.sha256 2>/dev/null; then
    npm ci --no-audit --no-fund
    sha256sum package-lock.json > .deps.sha256
  fi
  BACKEND_INTERNAL_URL="http://127.0.0.1:$BACKEND_PORT" npm run build
fi
if [ "${PREPARE_ONLY:-0}" = 1 ]; then exit 0; fi
mkdir -p "$HOME/.config/systemd/user" "$ROOT_DIR/data/uploads"
cat > "$ROOT_DIR/.env.native" <<ENV
HOST=127.0.0.1
PATH=$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin
PORT=$BACKEND_PORT
DATA_DIR=$ROOT_DIR/data
DATABASE_URL=sqlite:///$ROOT_DIR/data/app.db
SKILLS_DIR=$ROOT_DIR/skills
OLLAMA_BASE_URL=http://127.0.0.1:11434
AUTO_SYNC_ON_STARTUP=false
ENV
cat > "$HOME/.config/systemd/user/kognity-backend.service" <<SERVICE
[Unit]
Description=Kognity backend
[Service]
WorkingDirectory=$ROOT_DIR/backend
EnvironmentFile=-$ROOT_DIR/.env
EnvironmentFile=$ROOT_DIR/.env.native
ExecStart=$ROOT_DIR/backend/cognity-server
Restart=on-failure
[Install]
WantedBy=default.target
SERVICE
cat > "$HOME/.config/systemd/user/kognity-frontend.service" <<SERVICE
[Unit]
Description=Kognity frontend
After=kognity-backend.service
[Service]
WorkingDirectory=$ROOT_DIR/frontend
EnvironmentFile=-$ROOT_DIR/.env
Environment=PATH=$HOME/.local/opt/node22/bin:/usr/local/bin:/usr/bin:/bin PORT=$FRONTEND_PORT BACKEND_INTERNAL_URL=http://127.0.0.1:$BACKEND_PORT
ExecStart=$HOME/.local/opt/node22/bin/node node_modules/next/dist/bin/next start -H 127.0.0.1 -p $FRONTEND_PORT
Restart=on-failure
[Install]
WantedBy=default.target
SERVICE
systemctl --user daemon-reload
systemctl --user enable kognity-backend.service kognity-frontend.service
systemctl --user restart kognity-backend.service kognity-frontend.service
for i in {1..20}; do
  if curl -fsS "http://127.0.0.1:$FRONTEND_PORT/api/health" >/dev/null; then exit 0; fi
  sleep 2
done
systemctl --user --no-pager status kognity-backend.service kognity-frontend.service
exit 1

#!/usr/bin/env bash
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$PROJECT_DIR"
mkdir -p logs server/data
if [[ ! -f .env.local ]]; then
  TASK_JWT_SECRET="$(openssl rand -hex 32)"
  TASK_DB_PASSWORD="$(openssl rand -hex 18)"
  umask 077
  cat > .env.local <<CONFIG
FH_ENV=dev
FH_DEMO_MODE=true
FH_HTTP_ADDR=127.0.0.1:18080
FH_PUBLIC_BASE=http://127.0.0.1:18080
FH_MYSQL_HOST=127.0.0.1
FH_MYSQL_PORT=13306
FH_MYSQL_USER=family
FH_MYSQL_PASSWORD=$TASK_DB_PASSWORD
FH_MYSQL_NAME=family_handover
FH_JWT_SECRET=$TASK_JWT_SECRET
WX_SEC_STRICT=true
CONFIG
fi
set -a
source .env.local
set +a
if ! docker inspect homeapp-mysql >/dev/null 2>&1; then
  docker run -d --name homeapp-mysql -p 127.0.0.1:13306:3306 \
    -e MYSQL_RANDOM_ROOT_PASSWORD=yes -e MYSQL_DATABASE=family_handover \
    -e MYSQL_USER=family -e MYSQL_PASSWORD="$FH_MYSQL_PASSWORD" \
    -v homeapp_mysql_data:/var/lib/mysql mysql:8.0 >/dev/null
else
  docker start homeapp-mysql >/dev/null
fi
for ((attempt=0;attempt<60;attempt++)); do
  if docker exec homeapp-mysql mysqladmin ping --silent >/dev/null 2>&1; then break; fi
  sleep 1
done
if ! docker exec homeapp-mysql mysqladmin ping --silent >/dev/null 2>&1; then
  echo 'MySQL 启动失败，请查看 docker logs homeapp-mysql。' >&2
  exit 1
fi
printf '共育工作台：http://127.0.0.1:18080\n小程序目录：%s/miniprogram\n按 Ctrl+C 停止服务，数据库会保留。\n' "$PROJECT_DIR"
cd server
CGO_ENABLED=0 go run ./cmd/server

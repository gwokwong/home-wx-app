#!/usr/bin/env bash
# 京东云/外部 MySQL 生产部署；不创建或启动数据库容器。
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CONFIG_FILE="$PROJECT_DIR/.env.production"
ACTION="${1:-start}"

init_config() {
  if [[ -f "$CONFIG_FILE" ]]; then
    echo '已存在 .env.production，保留原配置和密钥。'
    return
  fi
  command -v openssl >/dev/null || { echo '请先安装 openssl，用于生成随机 JWT 密钥。' >&2; exit 1; }
  local task_deploy_secret
  task_deploy_secret="$(openssl rand -hex 32)"
  umask 077
  sed "s/CHANGE_ME_GENERATE_WITH_DEPLOY_INIT/$task_deploy_secret/" \
    "$PROJECT_DIR/.env.production.example" > "$CONFIG_FILE"
  chmod 600 "$CONFIG_FILE"
  echo '已生成 .env.production 和随机 JWT 密钥。'
  echo '请填写京东云 MySQL、HTTPS 域名、微信 AppID/Secret 与订阅模板，然后执行 bash deploy.sh。'
}

setup_config() {
  if [[ -f "$CONFIG_FILE" ]]; then
    echo '已存在 .env.production，保留原配置；如需调整，请编辑该文件。'
    return
  fi
  command -v openssl >/dev/null || { echo '请先安装 openssl，用于生成随机 JWT 密钥。' >&2; exit 1; }
  local task_setup_tmp task_setup_key task_setup_value task_setup_default task_setup_line task_setup_escape
  umask 077
  task_setup_tmp="$(mktemp "$PROJECT_DIR/.env.production.setup.XXXXXX")"
  trap 'rm -f "$task_setup_tmp" "$task_setup_tmp.next"' EXIT
  chmod 600 "$task_setup_tmp"
  sed "s/CHANGE_ME_GENERATE_WITH_DEPLOY_INIT/$(openssl rand -hex 32)/" \
    "$PROJECT_DIR/.env.production.example" > "$task_setup_tmp"
  echo '首次部署：填写外部 MySQL 和微信配置。密码输入不回显；订阅模板可稍后填写。'
  for task_setup_key in FH_PUBLIC_BASE FH_MYSQL_HOST FH_MYSQL_PORT FH_MYSQL_NAME FH_MYSQL_USER FH_MYSQL_PASSWORD FH_MYSQL_TLS WX_APPID WX_SECRET; do
    task_setup_default=''
    case "$task_setup_key" in
      FH_PUBLIC_BASE) echo '正式访问地址（https://你的域名）：' ;;
      FH_MYSQL_HOST) echo 'MySQL 连接地址（仅主机名或 IP）：' ;;
      FH_MYSQL_PORT) echo 'MySQL 端口 [3306]：'; task_setup_default=3306 ;;
      FH_MYSQL_NAME) echo 'MySQL 数据库名 [family_handover]：'; task_setup_default=family_handover ;;
      FH_MYSQL_USER) echo 'MySQL 用户名：' ;;
      FH_MYSQL_PASSWORD) echo 'MySQL 密码：' ;;
      FH_MYSQL_TLS) echo 'MySQL 是否开启 SSL [false]（true/false；专用 CA 请部署前按文档配置）：'; task_setup_default=false ;;
      WX_APPID) echo '微信小程序 AppID：' ;;
      WX_SECRET) echo '微信小程序 AppSecret：' ;;
    esac
    while true; do
      if [[ "$task_setup_key" == FH_MYSQL_PASSWORD || "$task_setup_key" == WX_SECRET ]]; then
        IFS= read -r -s task_setup_value || { echo '配置输入中断，未保存。' >&2; exit 1; }
        echo
      else
        IFS= read -r task_setup_value || { echo '配置输入中断，未保存。' >&2; exit 1; }
      fi
      task_setup_value="${task_setup_value:-$task_setup_default}"
      if [[ -z "$task_setup_value" ]]; then echo '此项不能为空，请重新输入：'; continue; fi
      if [[ "$task_setup_key" == FH_MYSQL_TLS && "$task_setup_value" != true && "$task_setup_value" != false ]]; then
        echo '请输入 true 或 false：'; continue
      fi
      break
    done
    # 转义 Compose dotenv 双引号、反斜杠与美元符，不将输入作为 shell 执行。
    task_setup_escape='\\'
    task_setup_value="${task_setup_value//\\/$task_setup_escape}"
    task_setup_escape='\"'
    task_setup_value="${task_setup_value//\"/$task_setup_escape}"
    task_setup_escape='$$'
    task_setup_value="${task_setup_value//\$/$task_setup_escape}"
    while IFS= read -r task_setup_line || [[ -n "$task_setup_line" ]]; do
      if [[ "$task_setup_line" == "$task_setup_key="* ]]; then
        printf '%s="%s"\n' "$task_setup_key" "$task_setup_value"
      else
        printf '%s\n' "$task_setup_line"
      fi
    done < "$task_setup_tmp" > "$task_setup_tmp.next"
    chmod 600 "$task_setup_tmp.next"
    mv "$task_setup_tmp.next" "$task_setup_tmp"
  done
  mv "$task_setup_tmp" "$CONFIG_FILE"
  trap - EXIT
  echo '配置已保存到 .env.production（权限 600）。'
}

case "$ACTION" in
  init) init_config; exit 0 ;;
  setup) setup_config; exit 0 ;;
  start|check|status|logs|stop) ;;
  *) echo '用法：bash deploy.sh [setup|init|start|check|status|logs|stop]' >&2; exit 2 ;;
esac
if [[ ! -f "$CONFIG_FILE" ]]; then
  if [[ "$ACTION" == start && -t 0 ]]; then
    setup_config
  else
    echo '尚无生产配置。请先运行 bash deploy.sh setup，或用 bash deploy.sh init 生成模板。' >&2
    exit 1
  fi
fi
command -v docker >/dev/null || { echo '请先安装 Docker Engine 和 Docker Compose v2.20+。' >&2; exit 1; }
docker compose version >/dev/null || { echo 'Docker Compose 不可用，请安装 Compose v2.20+。' >&2; exit 1; }
docker info >/dev/null || { echo 'Docker 未启动或当前账号无访问权限，请启动 Docker 并检查权限。' >&2; exit 1; }
mkdir -p "$PROJECT_DIR/deploy/mysql-ca"
COMPOSE=(docker compose --project-directory "$PROJECT_DIR" --env-file "$CONFIG_FILE" -f "$PROJECT_DIR/compose.prod.yaml")
"${COMPOSE[@]}" config --quiet
case "$ACTION" in
  status) "${COMPOSE[@]}" ps; exit 0 ;;
  logs) "${COMPOSE[@]}" logs -f --tail=100 api; exit 0 ;;
  stop) "${COMPOSE[@]}" stop api; echo '应用已停止；京东云数据库与上传卷保留。'; exit 0 ;;
esac
"${COMPOSE[@]}" build api
# 只检查配置，不连接数据库、不迁移、不发送微信请求。
"${COMPOSE[@]}" run --rm --no-deps -T api --check-config
if [[ "$ACTION" == check ]]; then
  echo '配置检查通过；尚未验证数据库连接、HTTPS 或微信平台能力。'
  exit 0
fi
echo '正在启动应用，连接外部 MySQL 并执行未应用的数据库迁移……'
if ! "${COMPOSE[@]}" up -d --wait --wait-timeout 120 api; then
  "${COMPOSE[@]}" logs --tail=80 api
  echo '启动或健康检查失败。请检查京东云地址、账号、VPC/白名单、SSL 和数据库权限。' >&2
  exit 1
fi
echo '应用已启动且数据库健康检查通过。只运行 API，未启动本地 MySQL。'
echo '下一步：按 docs/京东云MySQL部署.md 配置同机 Nginx/HTTPS 和微信合法域名。'
echo '查看状态：bash deploy.sh status；查看日志：bash deploy.sh logs'

#!/usr/bin/env bash
# 在任意工作目录执行，统一进入生产部署流程。
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec bash "$PROJECT_DIR/scripts/deploy.sh" "$@"

#!/usr/bin/env bash
set -euo pipefail
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$PROJECT_DIR"
node --test tests/*.test.js
node --check server/web/app.js
for file in miniprogram/app.js miniprogram/config.js miniprogram/pages/*/index.js miniprogram/components/*/index.js miniprogram/utils/*.js; do
  node --check "$file"
done
python3 scripts/check-mini.py
(
 cd server
 CGO_ENABLED=0 go test ./...
 CGO_ENABLED=0 go vet ./...
 CGO_ENABLED=0 go build -o bin/family-handover ./cmd/server
)

#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
npm run check --prefix frontend -- --fail-on-warnings
npm test --prefix frontend
npm run build --prefix frontend
touch static/dist/.gitkeep
go build ./...
go vet ./...
go test ./... -count 1
go test -race ./cmd/cloudflix -count 1
for script in installer/*.sh scripts/*.sh; do
 bash -n "$script"
done
bash scripts/test-updater-rollback.sh
bash scripts/test-prowlarr.sh

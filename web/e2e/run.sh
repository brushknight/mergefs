#!/bin/sh
# The UI check: builds the web app into the binary, then runs Playwright against it. Usage: web/e2e/run.sh
set -eu
cd "$(dirname "$0")/../.."
make build
cd web
npx playwright install chromium >/dev/null
npx playwright test

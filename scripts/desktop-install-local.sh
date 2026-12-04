#!/usr/bin/env bash
set -euo pipefail

MYGO_BIN="${MYGO_BIN:-$(go env GOPATH)/bin/mygo}"
if [[ ! -x "$MYGO_BIN" ]]; then
  echo "Installing mygo CLI..."
  go install github.com/egoist/mygo/cmd/mygo@v0.11.1
fi

(cd desktop && "$MYGO_BIN" build -skip-dmg -skip-notarize -platform darwin/arm64)
rm -rf /Applications/DayLoom.app
cp -R desktop/build/darwin-arm64/DayLoom.app /Applications/DayLoom.app
echo "Installed /Applications/DayLoom.app"

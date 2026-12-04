#!/usr/bin/env bash
set -euo pipefail

# Usage:
#   DAYLOOM_ASC_APP_ID=<app-store-connect-app-id> ./scripts/ios-release.sh [build-number]
#
# Prereqs:
#   1. Register bundle ID dev.yyang.dayloom and create the App Store Connect app record.
#   2. Authenticate `asc` CLI (`asc auth status`).

APP_ID="${DAYLOOM_ASC_APP_ID:-}"
BUILD_NUMBER="${1:-$(date +%Y%m%d%H%M)}"

echo "==> Generating Xcode project"
(cd ios && xcodegen generate)

ARCHIVE_PATH="ios/build/DayLoom.xcarchive"
EXPORT_PATH="ios/build/export"
rm -rf "$ARCHIVE_PATH" "$EXPORT_PATH"

echo "==> Archiving DayLoom (build ${BUILD_NUMBER})"
xcodebuild \
  -project ios/DayLoom.xcodeproj \
  -scheme DayLoom \
  -configuration Release \
  -destination 'generic/platform=iOS' \
  -archivePath "$ARCHIVE_PATH" \
  CURRENT_PROJECT_VERSION="$BUILD_NUMBER" \
  -allowProvisioningUpdates \
  archive

echo "==> Exporting IPA"
# Ensure Apple's /usr/bin/rsync is used instead of Homebrew rsync (avoids -E/--extended-attributes error).
PATH="/usr/bin:/bin:/usr/sbin:/sbin" xcodebuild \
  -exportArchive \
  -archivePath "$ARCHIVE_PATH" \
  -exportOptionsPlist ios/ExportOptions.plist \
  -exportPath "$EXPORT_PATH" \
  -allowProvisioningUpdates

IPA_PATH="${EXPORT_PATH}/DayLoom.ipa"
if [[ ! -f "$IPA_PATH" ]]; then
  echo "Expected IPA at $IPA_PATH" >&2
  exit 1
fi

if [[ -z "$APP_ID" ]]; then
  echo "IPA exported to $IPA_PATH. Set DAYLOOM_ASC_APP_ID to upload to TestFlight via asc."
  exit 0
fi

echo "==> Uploading to TestFlight (app ${APP_ID})"
asc builds upload --app "$APP_ID" --ipa "$IPA_PATH" --wait

# DayLoom Agent Rules

## Layout
- `pkg/protocol`: shared Go DTOs
- `pkg/client`: Go HTTP client SDK
- `server/`: Go backend (`dayloomd`, REST API + `/mcp` Streamable HTTP, embedded PostgreSQL migrations)
- `desktop/`: MyGo pure-Go desktop app (`mygo/ui` + `mygo/plugins/updater`)
- `ios/`: XcodeGen-managed SwiftUI iOS app (`dev.yyang.dayloom`)
- `deploy/`: Docker Compose + Caddy config for `ncDE` (`/srv/dayloom`)
- `scripts/`: release and deploy scripts

## Verification
- Go tests (with Postgres): `TEST_DATABASE_URL=... go test -v -race ./...`
- Desktop check: `~/go/bin/mygo vet ./desktop && (cd desktop && ~/go/bin/mygo build -skip-dmg -platform darwin/arm64)`
- iOS check: `(cd ios && xcodegen generate) && xcodebuild -project ios/DayLoom.xcodeproj -scheme DayLoom -sdk iphonesimulator -destination 'generic/platform=iOS Simulator' CODE_SIGNING_ALLOWED=NO build`

## Update Pipelines
- **Server**: push to `main` builds `ghcr.io/yy4382/dayloom-server:latest` via `.github/workflows/server-release.yml`, then run `./scripts/deploy-server.sh` to update `ncDE`.
- **Desktop**: push tag `desktop-vX.Y.Z` to trigger `.github/workflows/desktop-release.yml` (GitHub Release + DMG), or run `./scripts/desktop-install-local.sh` for local `/Applications` install.
- **iOS**: run `DAYLOOM_ASC_APP_ID=<id> ./scripts/ios-release.sh` to archive, export, and upload to TestFlight via `asc`.

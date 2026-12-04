# DayLoom Agent Rules

`yy4382/dayloom` is a **public** repository. Never commit `.env` files, server IPs, bearer tokens, private keys, or personal emails.

## Layout
- `pkg/protocol`: shared Go DTOs
- `pkg/client`: Go HTTP client SDK
- `server/`: Go backend (`dayloomd`, REST API + `/mcp` Streamable HTTP, embedded PostgreSQL migrations)
- `desktop/`: MyGo pure-Go desktop app (`mygo/ui` + `mygo/plugins/updater`)
- `ios/`: XcodeGen-managed SwiftUI iOS app (`dev.yyang.dayloom`, App Store Connect App ID `6842817120`)
- `deploy/`: Docker Compose + Caddy config for `ncDE` (`/srv/dayloom`)
- `scripts/`: release and deploy scripts

## Verification
- **Go unit + Postgres integration tests**:
  `TEST_DATABASE_URL="postgres://dayloom:dayloom@127.0.0.1:15432/dayloom?sslmode=disable" go test -v -race ./...`
  (OrbStack Docker binary is at `/Applications/OrbStack.app/Contents/MacOS/xbin/docker` if `docker` is not in `PATH`.)
- **Desktop check**:
  `~/go/bin/mygo vet ./desktop && (cd desktop && ~/go/bin/mygo build -skip-dmg -skip-notarize -platform darwin/arm64)`
- **iOS check**:
  `(cd ios && xcodegen generate) && xcodebuild -project ios/DayLoom.xcodeproj -scheme DayLoom -sdk iphonesimulator -destination 'generic/platform=iOS Simulator' CODE_SIGNING_ALLOWED=NO build`

## Release & Update Playbooks

### 1. Server (`https://dayloom.yyang.dev` on `ncDE`)
1. Push changes to `main` (any change under `pkg/`, `server/`, `Dockerfile`, `go.mod`, or `go.sum` triggers `.github/workflows/server-release.yml` to build and push `ghcr.io/yy4382/dayloom-server:latest` and `:sha-<short>`).
2. Wait for `Server Release` and `CI` to pass:
   ```bash
   gh run list --limit 5
   ```
3. Deploy to `ncDE` and verify:
   ```bash
   ./scripts/deploy-server.sh
   curl -fsS https://dayloom.yyang.dev/healthz
   ```
- Runtime config and secrets live only on `ncDE:/srv/dayloom/.env`. Reverse proxy config is `ncDE:/etc/caddy/dayloom.Caddyfile` (source: `deploy/dayloom.Caddyfile`).
- Cloudflare CLI on this machine is at `/Users/yy/Library/pnpm/bin/cf`.

### 2. Desktop (macOS MyGo App + Auto-Updater)
- **GitHub Release (triggers in-app updater for installed apps)**:
  1. Optionally update `"version"` in `desktop/mygo.json`.
  2. Tag and push `desktop-vX.Y.Z`:
     ```bash
     git tag desktop-vX.Y.Z && git push origin desktop-vX.Y.Z
     ```
  3. Wait for `.github/workflows/desktop-release.yml` (runs on `macos-15`, signs update manifest with GitHub Secret `MYGO_UPDATER_PRIVATE_KEY`; if `MACOS_CERT_P12` + `MACOS_CERT_PASSWORD` are set it signs with `Developer ID Application`, and if `APPLE_API_KEY_P8` + `APPLE_API_KEY_ID` + `APPLE_API_ISSUER_ID` are set it also notarizes and staples), then verify all three assets exist on the release:
     ```bash
     gh release view desktop-vX.Y.Z --json assets --jq '[.assets[].name]'
     # Expect: dayloom-X.Y.Z-arm64.dmg, dayloom-X.Y.Z-darwin-arm64.tar.gz, update-darwin-arm64.json
     ```
- **Local fast install (no CI wait)**:
  ```bash
  ./scripts/desktop-install-local.sh
  ```

### 3. iOS (TestFlight Internal Testing, no Apple review)
- App ID: `6842817120`, Bundle ID: `dev.yyang.dayloom`, Internal group: `Internal Testers` (`access-all-builds: true`).
- `ios/project.yml` sets `INFOPLIST_KEY_ITSAppUsesNonExemptEncryption: NO` so uploads skip the export compliance prompt.
- Run one command to generate Xcode project, archive, export IPA, and upload + wait for processing:
  ```bash
  ./scripts/ios-release.sh
  ```
  (Pass an explicit build number as `$1` if needed; defaults to `YYYYMMDDHHMM`. Note: `scripts/ios-release.sh` intentionally runs `xcodebuild -exportArchive` with `PATH="/usr/bin:/bin:/usr/sbin:/sbin"` so Apple's `/usr/bin/rsync` is used instead of Homebrew `rsync`, which rejects `-E`.)
- Verify the processed build is attached to `Internal Testers`:
  ```bash
  asc testflight groups list --build-id <BUILD_ID> --output table
  ```
